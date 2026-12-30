package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/IsaacDSC/auditory/cmd/node/internal/handle"
	"github.com/IsaacDSC/auditory/internal/cfg"
	"github.com/IsaacDSC/auditory/internal/cluster"
	"github.com/IsaacDSC/auditory/internal/store"
)

func main() {
	cfg.InitConfig()
	conf := cfg.GetConfig()

	nodeID := conf.NodeConfig.ID
	peersRaw := conf.NodeConfig.Peers
	if nodeID == "" || peersRaw == "" {
		log.Fatal("NODE_ID and NODE_PEERS are required")
	}
	peers, err := cluster.ParsePeers(peersRaw)
	if err != nil {
		log.Fatal(err)
	}

	httpAddr := conf.NodeConfig.HTTPAddr
	raftAddr := conf.NodeConfig.RaftAddr
	grpcAddr := conf.NodeConfig.GRPCAddr
	dataDir := conf.NodeConfig.DataDir
	bootstrap := conf.NodeConfig.Bootstrap

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	bucket, err := store.NewS3BucketStore(ctx, store.S3Config{
		Bucket:          conf.BucketConfig.Name,
		Endpoint:        conf.BucketConfig.Endpoint,
		AccessKeyID:     conf.BucketConfig.AccessKeyID,
		SecretAccessKey: conf.BucketConfig.SecretAccessKey,
		Region:          conf.BucketConfig.Region,
		UsePathStyle:    conf.BucketConfig.UsePathStyle,
	})
	if err != nil {
		log.Fatal(err)
	}

	node, err := cluster.Start(cluster.Config{
		ID:          nodeID,
		HTTPAddr:    httpAddr,
		RaftAddr:    raftAddr,
		GRPCAddr:    grpcAddr,
		DataDir:     dataDir,
		Peers:       peers,
		Bootstrap:   bootstrap,
		MergePeriod: conf.TasksConfig.MergePeriod,
		MergeBytes:  conf.TasksConfig.MergeBytes,
		Objects:     bucket,
	})
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = node.Shutdown() }()

	mux := http.NewServeMux()
	mux.HandleFunc(handle.Health())
	mux.HandleFunc(handle.AuditStore(node))
	mux.HandleFunc(handle.AuditBulk(node))
	mux.HandleFunc(handle.ManualBackup(node))
	mux.HandleFunc(handle.ManualStore(node))

	server := &http.Server{Addr: httpAddr, Handler: mux}
	go func() {
		log.Printf("node %s http %s", nodeID, httpAddr)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()
	go func() {
		if err := node.WaitForLeader(15 * time.Second); err != nil {
			log.Printf("leader not elected: %v", err)
			return
		}
		if node.IsLeader() {
			log.Printf("node %s is leader", nodeID)
			return
		}
		log.Printf("node %s sees leader %s", nodeID, node.LeaderID())
	}()

	<-ctx.Done()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	_ = server.Shutdown(shutdownCtx)
}
