package cluster

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/IsaacDSC/auditory/internal/audit"
	"github.com/IsaacDSC/auditory/internal/cluster/forwardpb"
	"github.com/IsaacDSC/auditory/internal/store"
	"github.com/IsaacDSC/auditory/pkg/clock"
	"github.com/hashicorp/raft"
	raftboltdb "github.com/hashicorp/raft-boltdb/v2"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

const commitTimeout = 5 * time.Second

type Peer struct {
	ID       string
	RaftAddr string
	GRPCAddr string
}

type Config struct {
	ID          string
	HTTPAddr    string
	RaftAddr    string
	GRPCAddr    string
	DataDir     string
	Peers       []Peer
	Bootstrap   bool
	MergePeriod time.Duration
	MergeBytes  int
	Objects     store.ObjectStore
}

type Node struct {
	cfg       Config
	raft      *raft.Raft
	fsm       *fsm
	store     *raftboltdb.BoltStore
	transport *raft.NetworkTransport
	grpcSrv   *grpc.Server
	grpcLis   net.Listener
	objects   store.ObjectStore
	publishMu sync.Mutex
	stopMerge chan struct{}
	stopped   sync.Once
}

func ParsePeers(raw string) ([]Peer, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, fmt.Errorf("NODE_PEERS is required")
	}
	parts := strings.Split(raw, ",")
	peers := make([]Peer, 0, len(parts))
	for _, part := range parts {
		fields := strings.Split(strings.TrimSpace(part), "=")
		if len(fields) != 3 {
			return nil, fmt.Errorf("invalid peer %q", part)
		}
		peers = append(peers, Peer{ID: fields[0], RaftAddr: fields[1], GRPCAddr: fields[2]})
	}
	return peers, nil
}

func Start(cfg Config) (*Node, error) {
	if cfg.ID == "" {
		return nil, fmt.Errorf("NODE_ID is required")
	}
	if len(cfg.Peers) == 0 {
		return nil, fmt.Errorf("NODE_PEERS is required")
	}
	if cfg.DataDir == "" {
		cfg.DataDir = "data"
	}
	if cfg.MergePeriod == 0 {
		cfg.MergePeriod = 30 * time.Second
	}
	if cfg.MergeBytes == 0 {
		cfg.MergeBytes = 8388608
	}

	dir := filepath.Join(cfg.DataDir, cfg.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}

	boltStore, err := raftboltdb.NewBoltStore(filepath.Join(dir, "raft.db"))
	if err != nil {
		return nil, err
	}
	snapshots, err := raft.NewFileSnapshotStore(dir, 2, io.Discard)
	if err != nil {
		return nil, err
	}

	advertise := cfg.RaftAddr
	for _, peer := range cfg.Peers {
		if peer.ID == cfg.ID {
			advertise = peer.RaftAddr
			break
		}
	}
	addr, err := net.ResolveTCPAddr("tcp", advertise)
	if err != nil {
		return nil, err
	}
	transport, err := raft.NewTCPTransport(cfg.RaftAddr, addr, 3, 10*time.Second, io.Discard)
	if err != nil {
		return nil, err
	}

	fsm := newFSM()
	raftCfg := raft.DefaultConfig()
	raftCfg.LocalID = raft.ServerID(cfg.ID)
	raftCfg.LogOutput = io.Discard
	raftCfg.HeartbeatTimeout = 2 * time.Second
	raftCfg.ElectionTimeout = 10 * time.Second
	raftCfg.LeaderLeaseTimeout = 2 * time.Second
	raftCfg.SnapshotThreshold = 1 << 20
	raftCfg.TrailingLogs = 8

	r, err := raft.NewRaft(raftCfg, fsm, boltStore, boltStore, snapshots, transport)
	if err != nil {
		return nil, err
	}

	hasState, err := raft.HasExistingState(boltStore, boltStore, snapshots)
	if err != nil {
		return nil, err
	}
	if cfg.Bootstrap && !hasState {
		servers := make([]raft.Server, 0, len(cfg.Peers))
		for _, peer := range cfg.Peers {
			servers = append(servers, raft.Server{
				ID:      raft.ServerID(peer.ID),
				Address: raft.ServerAddress(peer.RaftAddr),
			})
		}
		if err := r.BootstrapCluster(raft.Configuration{Servers: servers}).Error(); err != nil {
			return nil, err
		}
	}

	node := &Node{
		cfg:       cfg,
		raft:      r,
		fsm:       fsm,
		store:     boltStore,
		transport: transport,
		objects:   cfg.Objects,
		stopMerge: make(chan struct{}),
	}

	if err := node.serveGRPC(); err != nil {
		_ = node.Shutdown()
		return nil, err
	}
	go node.mergeLoop()
	go node.watchLeadership()
	go node.truncateAfterPublish()
	return node, nil
}

func (n *Node) watchLeadership() {
	obsCh := make(chan raft.Observation, 16)
	observer := raft.NewObserver(obsCh, false, func(o *raft.Observation) bool {
		_, ok := o.Data.(raft.LeaderObservation)
		return ok
	})
	n.raft.RegisterObserver(observer)
	for {
		select {
		case <-n.stopMerge:
			n.raft.DeregisterObserver(observer)
			return
		case observed := <-obsCh:
			leader, ok := observed.Data.(raft.LeaderObservation)
			if !ok {
				continue
			}
			if leader.LeaderID == raft.ServerID(n.cfg.ID) {
				log.Printf("node %s is leader", n.cfg.ID)
				n.transferToNode1()
				continue
			}
			log.Printf("node %s sees leader %s", n.cfg.ID, leader.LeaderID)
		}
	}
}

func (n *Node) transferToNode1() {
	if n.cfg.ID == "node1" {
		return
	}
	for _, peer := range n.cfg.Peers {
		if peer.ID != "node1" {
			continue
		}
		if err := n.raft.LeadershipTransferToServer("node1", raft.ServerAddress(peer.RaftAddr)).Error(); err != nil {
			log.Printf("leadership transfer to node1 failed: %v", err)
		}
		return
	}
}

func (n *Node) truncateAfterPublish() {
	for {
		select {
		case <-n.stopMerge:
			return
		case <-n.fsm.published:
			n.snapshot()
		}
	}
}

func (n *Node) serveGRPC() error {
	lis, err := net.Listen("tcp", n.cfg.GRPCAddr)
	if err != nil {
		return err
	}
	srv := grpc.NewServer()
	forwardpb.RegisterForwardServer(srv, &forwardServer{node: n})
	n.grpcLis = lis
	n.grpcSrv = srv
	go func() {
		if err := srv.Serve(lis); err != nil {
			log.Printf("grpc server stopped: %v", err)
		}
	}()
	return nil
}

func (n *Node) Append(ctx context.Context, entries []audit.DataAudit) (uint64, uint64, error) {
	if len(entries) == 0 {
		return 0, 0, fmt.Errorf("empty append")
	}
	if n.raft.State() != raft.Leader {
		if n.LeaderID() == "" {
			return 0, 0, ErrLeaderUnavailable
		}
		return n.forwardAppend(ctx, entries)
	}
	return n.appendLocal(entries)
}

func (n *Node) appendLocal(entries []audit.DataAudit) (uint64, uint64, error) {
	now := clock.Now()
	for i := range entries {
		if entries[i].Metadata.EventAt.IsZero() {
			entries[i].Metadata.EventAt = now
		}
	}
	payload, err := json.Marshal(command{Type: commandEvents, Events: entries})
	if err != nil {
		return 0, 0, err
	}
	future := n.raft.Apply(payload, commitTimeout)
	if err := future.Error(); err != nil {
		log.Printf("commit failed: %v", err)
		return 0, 0, fmt.Errorf("%w: %v", ErrCommitUnavailable, err)
	}
	result, ok := future.Response().(applyResult)
	if !ok {
		if err, ok := future.Response().(error); ok {
			return 0, 0, err
		}
		return 0, 0, ErrCommitUnavailable
	}
	n.maybeMergeBySize()
	return result.First, result.Last, nil
}

func (n *Node) forwardAppend(ctx context.Context, entries []audit.DataAudit) (uint64, uint64, error) {
	client, conn, err := n.leaderClient()
	if err != nil {
		log.Printf("forward failed: %v", err)
		return 0, 0, err
	}
	defer func() { _ = conn.Close() }()

	payload, err := json.Marshal(entries)
	if err != nil {
		return 0, 0, err
	}
	resp, err := client.Append(ctx, &forwardpb.AppendRequest{Payload: payload})
	if err != nil {
		return 0, 0, fmt.Errorf("%w: %v", ErrLeaderUnavailable, err)
	}
	if resp.GetStatus() == 409 {
		return 0, 0, ErrCommitUnavailable
	}
	if resp.GetStatus() == 503 || resp.GetError() != "" && resp.GetStatus() != 201 {
		if resp.GetStatus() == 503 {
			return 0, 0, ErrLeaderUnavailable
		}
		return 0, 0, fmt.Errorf("%s", resp.GetError())
	}
	return resp.GetFirstIndex(), resp.GetLastIndex(), nil
}

func (n *Node) Publish(ctx context.Context) (PublishResult, error) {
	if n.raft.State() != raft.Leader {
		return n.forwardPublish(ctx)
	}
	return n.publishLocal(ctx)
}

func (n *Node) publishLocal(ctx context.Context) (PublishResult, error) {
	n.publishMu.Lock()
	defer n.publishMu.Unlock()

	pending := n.fsm.pending()
	if len(pending) == 0 {
		return PublishResult{Published: false}, nil
	}
	body, err := store.EncodeParquet(pending)
	if err != nil {
		return PublishResult{}, err
	}
	first, last := pending[0].Index, pending[len(pending)-1].Index
	key := store.ParquetKey(first, last)
	if n.objects == nil {
		return PublishResult{}, fmt.Errorf("object store is required")
	}
	if err := n.objects.PutParquet(ctx, key, body); err != nil {
		log.Printf("upload failed: %v", err)
		return PublishResult{}, err
	}

	payload, err := json.Marshal(command{Type: commandPublished, Published: last})
	if err != nil {
		return PublishResult{}, err
	}
	future := n.raft.Apply(payload, commitTimeout)
	if err := future.Error(); err != nil {
		log.Printf("commit failed: %v", err)
		return PublishResult{}, fmt.Errorf("%w: %v", ErrCommitUnavailable, err)
	}
	return PublishResult{Published: true, FirstIndex: first, LastIndex: last, Object: key}, nil
}

func (n *Node) forwardPublish(ctx context.Context) (PublishResult, error) {
	client, conn, err := n.leaderClient()
	if err != nil {
		return PublishResult{}, err
	}
	defer func() { _ = conn.Close() }()
	resp, err := client.Publish(ctx, &forwardpb.PublishRequest{})
	if err != nil {
		return PublishResult{}, fmt.Errorf("%w: %v", ErrLeaderUnavailable, err)
	}
	if resp.GetStatus() == 503 {
		return PublishResult{}, ErrLeaderUnavailable
	}
	if resp.GetStatus() >= 400 {
		return PublishResult{}, fmt.Errorf("%s", resp.GetError())
	}
	return PublishResult{
		Published:  resp.GetPublished(),
		FirstIndex: resp.GetFirstIndex(),
		LastIndex:  resp.GetLastIndex(),
		Object:     resp.GetObject(),
	}, nil
}

func (n *Node) leaderClient() (forwardpb.ForwardClient, *grpc.ClientConn, error) {
	_, leaderID := n.raft.LeaderWithID()
	if leaderID == "" {
		return nil, nil, ErrLeaderUnavailable
	}
	var grpcAddr string
	for _, peer := range n.cfg.Peers {
		if peer.ID == string(leaderID) {
			grpcAddr = peer.GRPCAddr
			break
		}
	}
	if grpcAddr == "" {
		return nil, nil, ErrLeaderUnavailable
	}
	conn, err := grpc.NewClient(grpcAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrLeaderUnavailable, err)
	}
	return forwardpb.NewForwardClient(conn), conn, nil
}

type forwardServer struct {
	forwardpb.UnimplementedForwardServer
	node *Node
}

func (s *forwardServer) Append(ctx context.Context, req *forwardpb.AppendRequest) (*forwardpb.AppendResponse, error) {
	var entries []audit.DataAudit
	if err := json.Unmarshal(req.GetPayload(), &entries); err != nil {
		return &forwardpb.AppendResponse{Status: 400, Error: err.Error()}, nil
	}
	if s.node.raft.State() != raft.Leader {
		return &forwardpb.AppendResponse{Status: 503, Error: ErrLeaderUnavailable.Error()}, nil
	}
	first, last, err := s.node.appendLocal(entries)
	if err != nil {
		status := int32(500)
		if errors.Is(err, ErrCommitUnavailable) {
			status = 409
		}
		return &forwardpb.AppendResponse{Status: status, Error: err.Error()}, nil
	}
	return &forwardpb.AppendResponse{FirstIndex: first, LastIndex: last, Status: 201}, nil
}

func (s *forwardServer) Publish(ctx context.Context, _ *forwardpb.PublishRequest) (*forwardpb.PublishResponse, error) {
	if s.node.raft.State() != raft.Leader {
		return &forwardpb.PublishResponse{Status: 503, Error: ErrLeaderUnavailable.Error()}, nil
	}
	result, err := s.node.publishLocal(ctx)
	if err != nil {
		return &forwardpb.PublishResponse{Status: 500, Error: err.Error()}, nil
	}
	return &forwardpb.PublishResponse{
		Published:  result.Published,
		FirstIndex: result.FirstIndex,
		LastIndex:  result.LastIndex,
		Object:     result.Object,
		Status:     200,
	}, nil
}

func (n *Node) mergeLoop() {
	ticker := time.NewTicker(n.cfg.MergePeriod)
	defer ticker.Stop()
	for {
		select {
		case <-n.stopMerge:
			return
		case <-ticker.C:
			if n.raft.State() == raft.Leader && len(n.fsm.pending()) > 0 {
				if _, err := n.publishLocal(context.Background()); err != nil {
					log.Printf("merge failed: %v", err)
				}
			}
		}
	}
}

func (n *Node) maybeMergeBySize() {
	if n.raft.State() != raft.Leader {
		return
	}
	if n.fsm.pendingSize() < n.cfg.MergeBytes {
		return
	}
	go func() {
		if _, err := n.publishLocal(context.Background()); err != nil {
			log.Printf("size merge failed: %v", err)
		}
	}()
}

func (n *Node) snapshot() {
	future := n.raft.Snapshot()
	if err := future.Error(); err != nil && err != raft.ErrNothingNewToSnapshot {
		log.Printf("snapshot failed: %v", err)
	}
}

func (n *Node) IsLeader() bool {
	return n.raft.State() == raft.Leader
}

func (n *Node) LeaderID() string {
	_, id := n.raft.LeaderWithID()
	return string(id)
}

func (n *Node) HasIndex(index uint64) bool {
	return n.fsm.hasIndex(index)
}

func (n *Node) Event(index uint64) (audit.DataAudit, bool) {
	event, ok := n.fsm.eventAt(index)
	return event.Event, ok
}

func (n *Node) DataPath() string {
	return filepath.Join(n.cfg.DataDir, n.cfg.ID)
}

func (n *Node) WaitForLeader(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if n.LeaderID() != "" {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("leader not elected")
}

func (n *Node) Shutdown() error {
	var err error
	n.stopped.Do(func() {
		close(n.stopMerge)
		if n.grpcSrv != nil {
			n.grpcSrv.Stop()
		}
		if n.raft != nil {
			err = n.raft.Shutdown().Error()
		}
		if n.transport != nil {
			_ = n.transport.Close()
		}
		if n.store != nil {
			_ = n.store.Close()
		}
	})
	return err
}
