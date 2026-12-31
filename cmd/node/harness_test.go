package main_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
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

func reserveAddrs(t *testing.T, n int) []string {
	t.Helper()
	held := make([]net.Listener, 0, n)
	addrs := make([]string, 0, n)
	for i := 0; i < n; i++ {
		lis, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			for _, open := range held {
				_ = open.Close()
			}
			t.Fatal(err)
		}
		held = append(held, lis)
		addrs = append(addrs, lis.Addr().String())
	}
	for _, lis := range held {
		_ = lis.Close()
	}
	return addrs
}

func addrInUse(err error) bool {
	return err != nil && strings.Contains(err.Error(), "address already in use")
}

func nodeMux(node *cluster.Node) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc(handle.Health())
	mux.HandleFunc(handle.AuditStore(node))
	mux.HandleFunc(handle.AuditBulk(node))
	mux.HandleFunc(handle.ManualBackup(node))
	mux.HandleFunc(handle.ManualStore(node))
	return mux
}

func serveHTTP(addr string, handler http.Handler) (*http.Server, error) {
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	srv := &http.Server{Handler: handler}
	go func() { _ = srv.Serve(lis) }()
	return srv, nil
}

func startCluster(t *testing.T, bucket *memBucket, mergePeriod time.Duration, mergeBytes int) *testCluster {
	t.Helper()
	if bucket == nil {
		bucket = &memBucket{objects: map[string][]byte{}}
	}
	var last error
	for attempt := 0; attempt < 8; attempt++ {
		c, err := bootCluster(t, bucket, mergePeriod, mergeBytes)
		if err == nil {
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
		if c != nil {
			c.close()
		}
		last = err
		if !addrInUse(err) {
			t.Fatal(err)
		}
	}
	t.Fatalf("start cluster: %v", last)
	return nil
}

func bootCluster(t *testing.T, bucket *memBucket, mergePeriod time.Duration, mergeBytes int) (*testCluster, error) {
	t.Helper()
	dir := t.TempDir()
	addrs := reserveAddrs(t, 15)
	peers := make([]cluster.Peer, 5)
	httpAddrs := make([]string, 5)
	for i := 0; i < 5; i++ {
		peers[i] = cluster.Peer{
			ID:       fmt.Sprintf("node%d", i+1),
			RaftAddr: addrs[i*3],
			GRPCAddr: addrs[i*3+1],
		}
		httpAddrs[i] = addrs[i*3+2]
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
			return c, fmt.Errorf("start %s: %w", peers[i].ID, err)
		}
		srv, err := serveHTTP(httpAddrs[i], nodeMux(node))
		if err != nil {
			c.nodes = append(c.nodes, node)
			return c, fmt.Errorf("listen %s: %w", peers[i].ID, err)
		}
		c.nodes = append(c.nodes, node)
		c.servers = append(c.servers, srv)
		c.urls = append(c.urls, "http://"+httpAddrs[i])
	}
	return c, nil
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
	var node *cluster.Node
	var srv *http.Server
	var last error
	for attempt := 0; attempt < 20; attempt++ {
		started, err := cluster.Start(cluster.Config{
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
			last = err
			if addrInUse(err) {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			t.Fatalf("restart %s: %v", c.peers[i].ID, err)
		}
		srv, err = serveHTTP(addr, nodeMux(started))
		if err != nil {
			_ = started.Shutdown()
			last = err
			if addrInUse(err) {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			t.Fatalf("restart %s: %v", c.peers[i].ID, err)
		}
		node = started
		break
	}
	if node == nil {
		t.Fatalf("restart %s: %v", c.peers[i].ID, last)
	}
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

func TestReserveAddrsAreUnique(t *testing.T) {
	for i := 0; i < 500; i++ {
		addrs := reserveAddrs(t, 15)
		seen := make(map[string]struct{}, len(addrs))
		for _, addr := range addrs {
			if _, ok := seen[addr]; ok {
				t.Fatalf("porta repetida %s", addr)
			}
			seen[addr] = struct{}{}
		}
	}
}
