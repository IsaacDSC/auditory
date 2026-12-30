package main_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/IsaacDSC/auditory/cmd/node/internal/handle"
	"github.com/IsaacDSC/auditory/internal/cluster"
)

type memBucket struct {
	mu      sync.Mutex
	objects map[string][]byte
	fail    bool
}

func (m *memBucket) PutParquet(_ context.Context, key string, body []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail {
		return fmt.Errorf("put failed")
	}
	cp := append([]byte(nil), body...)
	m.objects[key] = cp
	return nil
}

func (m *memBucket) has(key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.objects[key]
	return ok
}

func (m *memBucket) any() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.objects) > 0
}

type testCluster struct {
	nodes   []*cluster.Node
	servers []*http.Server
	urls    []string
	bucket  *memBucket
	dir     string
	peers   []cluster.Peer
	addrs   []string
}

func freeAddr(t *testing.T) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := lis.Addr().String()
	_ = lis.Close()
	return addr
}

func startCluster(t *testing.T, bucket *memBucket, mergePeriod time.Duration, mergeBytes int) *testCluster {
	t.Helper()
	if bucket == nil {
		bucket = &memBucket{objects: map[string][]byte{}}
	}
	dir := t.TempDir()
	peers := make([]cluster.Peer, 5)
	httpAddrs := make([]string, 5)
	for i := 0; i < 5; i++ {
		peers[i] = cluster.Peer{
			ID:       fmt.Sprintf("node%d", i+1),
			RaftAddr: freeAddr(t),
			GRPCAddr: freeAddr(t),
		}
		httpAddrs[i] = freeAddr(t)
	}

	c := &testCluster{bucket: bucket, dir: dir, peers: peers, addrs: httpAddrs}
	for i := 0; i < 5; i++ {
		node, err := cluster.Start(cluster.Config{
			ID:          peers[i].ID,
			HTTPAddr:    httpAddrs[i],
			RaftAddr:    peers[i].RaftAddr,
			GRPCAddr:    peers[i].GRPCAddr,
			DataDir:     dir,
			Peers:       peers,
			Bootstrap:   i == 0,
			MergePeriod: mergePeriod,
			MergeBytes:  mergeBytes,
			Objects:     bucket,
		})
		if err != nil {
			t.Fatalf("start %s: %v", peers[i].ID, err)
		}
		mux := http.NewServeMux()
		mux.HandleFunc(handle.Health())
		mux.HandleFunc(handle.AuditStore(node))
		mux.HandleFunc(handle.AuditBulk(node))
		mux.HandleFunc(handle.ManualBackup(node))
		mux.HandleFunc(handle.ManualStore(node))
		srv := &http.Server{Addr: httpAddrs[i], Handler: mux}
		go func() { _ = srv.ListenAndServe() }()
		c.nodes = append(c.nodes, node)
		c.servers = append(c.servers, srv)
		c.urls = append(c.urls, "http://"+httpAddrs[i])
	}
	t.Cleanup(c.close)

	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if c.leaderIndex() >= 0 {
			return c
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("leader not elected")
	return c
}

func (c *testCluster) leaderIndex() int {
	for i, node := range c.nodes {
		if node.IsLeader() {
			return i
		}
	}
	return -1
}

func (c *testCluster) close() {
	for _, srv := range c.servers {
		_ = srv.Close()
	}
	for _, node := range c.nodes {
		if node != nil {
			_ = node.Shutdown()
		}
	}
}

func (c *testCluster) stop(i int) {
	_ = c.servers[i].Close()
	_ = c.nodes[i].Shutdown()
	c.nodes[i] = nil
}

func (c *testCluster) restart(t *testing.T, i int) {
	t.Helper()
	addr := c.addrs[i]
	_ = c.servers[i].Close()
	_ = c.nodes[i].Shutdown()
	node, err := cluster.Start(cluster.Config{
		ID:          c.peers[i].ID,
		HTTPAddr:    addr,
		RaftAddr:    c.peers[i].RaftAddr,
		GRPCAddr:    c.peers[i].GRPCAddr,
		DataDir:     c.dir,
		Peers:       c.peers,
		Bootstrap:   true,
		MergePeriod: time.Hour,
		MergeBytes:  8388608,
		Objects:     c.bucket,
	})
	if err != nil {
		t.Fatalf("restart %s: %v", c.peers[i].ID, err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc(handle.Health())
	mux.HandleFunc(handle.AuditStore(node))
	mux.HandleFunc(handle.AuditBulk(node))
	mux.HandleFunc(handle.ManualBackup(node))
	mux.HandleFunc(handle.ManualStore(node))
	srv := &http.Server{Addr: addr, Handler: mux}
	go func() { _ = srv.ListenAndServe() }()
	c.nodes[i] = node
	c.servers[i] = srv
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if node.HasIndex(1) || c.leaderIndex() >= 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}
