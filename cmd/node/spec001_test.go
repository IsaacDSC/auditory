package main_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/IsaacDSC/auditory/pkg/clock"
)

func Test001_01_LeaderAuditReturnsIndex(t *testing.T) {
	c := startCluster(t, nil, time.Hour, 8388608)
	status, body := postAudit(t, c.urls[0], validAudit("req-123", "corr-456"))
	if status != http.StatusCreated || strings.TrimSpace(body) != `{"index":1}` {
		t.Fatalf("001-01: status %d, body %s", status, body)
	}
}

func Test001_02_FollowerAuditReturnsIndex(t *testing.T) {
	c := startCluster(t, nil, time.Hour, 8388608)
	follower := 1
	if c.leaderIndex() == 1 {
		follower = 2
	}
	status, body := postAudit(t, c.urls[follower], validAudit("req-200", "corr-200"))
	if status != http.StatusCreated {
		t.Fatalf("001-02: status %d, body %s", status, body)
	}
	var got struct {
		Index uint64 `json:"index"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil || got.Index == 0 {
		t.Fatalf("001-02: body %s", body)
	}
}

func Test001_03_InvalidJSONReturns400(t *testing.T) {
	c := startCluster(t, nil, time.Hour, 8388608)
	status, _ := postRaw(t, c.urls[0]+"/audit", "invalid-json")
	if status != http.StatusBadRequest {
		t.Fatalf("001-03: status %d", status)
	}
}

func Test001_04_MissingKeyReturns400(t *testing.T) {
	c := startCluster(t, nil, time.Hour, 8388608)
	payload := validAudit("req-123", "corr-456")
	payload["metadata"].(map[string]any)["key"] = ""
	status, _ := postAudit(t, c.urls[0], payload)
	if status != http.StatusBadRequest {
		t.Fatalf("001-04: status %d", status)
	}
}

func Test001_05_NoMajorityReturns409(t *testing.T) {
	c := startCluster(t, nil, time.Hour, 8388608)
	leader := c.leaderIndex()
	stopped := 0
	for i := range c.nodes {
		if i == leader {
			continue
		}
		c.stop(i)
		stopped++
		if stopped == 3 {
			break
		}
	}
	status, body := postAudit(t, c.urls[leader], validAudit("req-409", "corr-409"))
	if status != http.StatusConflict || strings.TrimSpace(body) != "commit unavailable" {
		t.Fatalf("001-05: status %d, body %s", status, body)
	}
}

func Test001_06_CommitTimeoutReturns409(t *testing.T) {
	c := startCluster(t, nil, time.Hour, 8388608)
	leader := c.leaderIndex()
	for i := range c.nodes {
		if i != leader {
			c.stop(i)
		}
	}
	start := time.Now()
	status, body := postAudit(t, c.urls[leader], validAudit("req-timeout", "corr-timeout"))
	if status != http.StatusConflict || strings.TrimSpace(body) != "commit unavailable" {
		t.Fatalf("001-06: status %d, body %s", status, body)
	}
	if time.Since(start) > 8*time.Second {
		t.Fatalf("001-06: commit wait exceeded timeout window")
	}
}

func Test001_07_FollowerWithoutLeaderReturns503(t *testing.T) {
	c := startCluster(t, nil, time.Hour, 8388608)
	leader := c.leaderIndex()
	follower := 0
	if follower == leader {
		follower = 1
	}
	for i := range c.nodes {
		if i != follower {
			c.stop(i)
		}
	}
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		if c.nodes[follower].LeaderID() == "" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	status, body := postAudit(t, c.urls[follower], validAudit("req-503", "corr-503"))
	if status != http.StatusServiceUnavailable || strings.TrimSpace(body) != "leader unavailable" {
		t.Fatalf("001-07: status %d, body %s leader %q", status, body, c.nodes[follower].LeaderID())
	}
}

func Test001_08_MissingEventAtIsFilled(t *testing.T) {
	fixed := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	clock.SetNow(fixed)
	t.Cleanup(func() { clock.SetNow(time.Now().UTC()) })
	c := startCluster(t, nil, time.Hour, 8388608)
	payload := validAudit("req-at", "corr-at")
	delete(payload["metadata"].(map[string]any), "event_at")
	status, body := postAudit(t, c.urls[0], payload)
	if status != http.StatusCreated {
		t.Fatalf("001-08: status %d, body %s", status, body)
	}
	var got struct {
		Index uint64 `json:"index"`
	}
	_ = json.Unmarshal([]byte(body), &got)
	event, ok := c.nodes[c.leaderIndex()].Event(got.Index)
	if !ok || !event.Metadata.EventAt.Equal(fixed) {
		t.Fatalf("001-08: event_at %v", event.Metadata.EventAt)
	}
}

func Test001_09_ReplayWritesAnotherIndex(t *testing.T) {
	c := startCluster(t, nil, time.Hour, 8388608)
	payload := validAudit("req-dup", "corr-dup")
	status, body := postAudit(t, c.urls[0], payload)
	if status != http.StatusCreated || strings.TrimSpace(body) != `{"index":1}` {
		t.Fatalf("001-09: primeira escrita status %d, body %s", status, body)
	}
	status, body = postAudit(t, c.urls[0], payload)
	if status != http.StatusCreated || strings.TrimSpace(body) != `{"index":2}` {
		t.Fatalf("001-09: reenvio status %d, body %s", status, body)
	}
}

func Test001_10_BulkReturnsIndexRange(t *testing.T) {
	c := startCluster(t, nil, time.Hour, 8388608)
	status, body := postBulk(t, c.urls[0], 3, true)
	if status != http.StatusCreated || strings.TrimSpace(body) != `{"first_index":1,"last_index":3}` {
		t.Fatalf("001-10: status %d, body %s", status, body)
	}
}

func Test001_11_BulkInvalidItemReturns400(t *testing.T) {
	c := startCluster(t, nil, time.Hour, 8388608)
	status, _ := postBulk(t, c.urls[0], 3, false)
	if status != http.StatusBadRequest {
		t.Fatalf("001-11: status %d", status)
	}
	if c.nodes[c.leaderIndex()].HasIndex(1) {
		t.Fatal("001-11: lote invalido entrou no log")
	}
}

func Test001_12_EmptyBulkReturns400(t *testing.T) {
	c := startCluster(t, nil, time.Hour, 8388608)
	status, _ := postRaw(t, c.urls[0]+"/audit/bulk", `{"events":[]}`)
	if status != http.StatusBadRequest {
		t.Fatalf("001-12: status %d", status)
	}
}

func Test001_13_BulkOver100Returns400(t *testing.T) {
	c := startCluster(t, nil, time.Hour, 8388608)
	status, _ := postBulk(t, c.urls[0], 101, true)
	if status != http.StatusBadRequest {
		t.Fatalf("001-13: status %d", status)
	}
}

func Test001_14_PingReturnsPong(t *testing.T) {
	c := startCluster(t, nil, time.Hour, 8388608)
	resp, err := http.Get(c.urls[0] + "/ping")
	if err != nil {
		t.Fatalf("001-14: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(body) != "pong" {
		t.Fatalf("001-14: status %d, body %s", resp.StatusCode, body)
	}
}

func Test001_15_MergeByTimePublishesParquet(t *testing.T) {
	bucket := &memBucket{objects: map[string][]byte{}}
	c := startCluster(t, bucket, time.Second, 8388608)
	postAudit(t, c.urls[0], validAudit("req-merge", "corr-merge"))
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if bucket.has("audits/1-1.parquet") {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("001-15: audits/1-1.parquet ausente")
}

func Test001_16_MergeBySizePublishesParquet(t *testing.T) {
	bucket := &memBucket{objects: map[string][]byte{}}
	c := startCluster(t, bucket, time.Hour, 1)
	postAudit(t, c.urls[0], validAudit("req-size", "corr-size"))
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if bucket.any() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("001-16: Parquet do intervalo ausente")
}

func Test001_17_WALRemainsUntilPublishedIndex(t *testing.T) {
	c := startCluster(t, nil, time.Hour, 8388608)
	postAudit(t, c.urls[0], validAudit("req-wal", "corr-wal"))
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && !c.nodes[1].HasIndex(1) {
		time.Sleep(50 * time.Millisecond)
	}
	if !c.nodes[1].HasIndex(1) {
		t.Fatal("001-17: index 1 ausente no WAL do no 2")
	}
	if _, err := os.Stat(filepath.Join(c.dir, "node2")); err != nil {
		t.Fatalf("001-17: %v", err)
	}
}

func Test001_18_ManualBackupPublishesParquet(t *testing.T) {
	bucket := &memBucket{objects: map[string][]byte{}}
	c := startCluster(t, bucket, time.Hour, 8388608)
	postAudit(t, c.urls[0], validAudit("req-man", "corr-man"))
	leader := c.leaderIndex()
	status, body := postRaw(t, c.urls[leader]+"/manual-backup", "")
	if status != http.StatusOK || !strings.Contains(body, `"published":true`) || !strings.Contains(body, "audits/1-1.parquet") {
		t.Fatalf("001-18: status %d, body %s", status, body)
	}
	if !bucket.has("audits/1-1.parquet") {
		t.Fatal("001-18: objeto ausente")
	}
}

func Test001_19_ManualStoreOnFollowerForwards(t *testing.T) {
	bucket := &memBucket{objects: map[string][]byte{}}
	c := startCluster(t, bucket, time.Hour, 8388608)
	postAudit(t, c.urls[0], validAudit("req-fwd", "corr-fwd"))
	follower := 0
	if c.leaderIndex() == 0 {
		follower = 1
	}
	status, body := postRaw(t, c.urls[follower]+"/manual-store", "")
	if status != http.StatusOK || !bucket.any() {
		t.Fatalf("001-19: status %d, body %s", status, body)
	}
}

func Test001_20_ManualWithoutNewEntry(t *testing.T) {
	c := startCluster(t, nil, time.Hour, 8388608)
	status, body := postRaw(t, c.urls[c.leaderIndex()]+"/manual-backup", "")
	if status != http.StatusOK || strings.TrimSpace(body) != `{"published":false}` {
		t.Fatalf("001-20: status %d, body %s", status, body)
	}
}

func Test001_21_UploadFailureDoesNotTruncate(t *testing.T) {
	bucket := &memBucket{objects: map[string][]byte{}, fail: true}
	c := startCluster(t, bucket, time.Hour, 8388608)
	postAudit(t, c.urls[0], validAudit("req-up", "corr-up"))
	status, _ := postRaw(t, c.urls[c.leaderIndex()]+"/manual-backup", "")
	if status != http.StatusInternalServerError {
		t.Fatalf("001-21: status %d", status)
	}
	if !c.nodes[0].HasIndex(1) {
		t.Fatal("001-21: WAL truncado depois da falha de upload")
	}
}

func Test001_28_RestartKeepsLog(t *testing.T) {
	c := startCluster(t, nil, time.Hour, 8388608)
	postAudit(t, c.urls[0], validAudit("req-rst", "corr-rst"))
	if _, err := os.Stat(filepath.Join(c.dir, "node1", "raft.db")); err != nil {
		t.Fatalf("001-28: log ausente antes do reinicio: %v", err)
	}
	c.restart(t, 0)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !c.nodes[0].HasIndex(1) {
		time.Sleep(50 * time.Millisecond)
	}
	if !c.nodes[0].HasIndex(1) {
		t.Fatal("001-28: index 1 sumiu depois do reinicio")
	}
}

func Test001_29_LoadRecordsCommittedRate(t *testing.T) {
	if testing.Short() {
		t.Skip("001-29: carga fora da suite curta")
	}
	cmd := exec.Command("make", "load")
	cmd.Dir = repoRoot(t)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("001-29: make load: %v\n%s", err, out)
	}
	report := readReport(t)
	if !strings.Contains(report, "limite") {
		t.Fatal("001-29: relatorio sem o limite medido")
	}
}

func Test001_30_ReportSumsObservedResources(t *testing.T) {
	if testing.Short() {
		t.Skip("001-30: carga fora da suite curta")
	}
	report := readReport(t)
	for _, want := range []string{"CPU", "memoria", "disco", "MinIO", "total"} {
		if !strings.Contains(report, want) {
			t.Fatalf("001-30: relatorio sem %s", want)
		}
	}
}

func postAudit(t *testing.T, base string, payload map[string]any) (int, string) {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return postRaw(t, base+"/audit", string(raw))
}

func postBulk(t *testing.T, base string, n int, valid bool) (int, string) {
	t.Helper()
	events := make([]map[string]any, 0, n)
	for i := 0; i < n; i++ {
		item := validAudit(fmt.Sprintf("req-b-%d", i), fmt.Sprintf("corr-b-%d", i))
		if !valid && i == n-1 {
			item["metadata"].(map[string]any)["key"] = ""
		}
		events = append(events, item)
	}
	raw, err := json.Marshal(map[string]any{"events": events})
	if err != nil {
		t.Fatal(err)
	}
	return postRaw(t, base+"/audit/bulk", string(raw))
}

func postRaw(t *testing.T, url, body string) (int, string) {
	t.Helper()
	client := &http.Client{Timeout: 8 * time.Second}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-ID", "req-123")
	req.Header.Set("X-Correlation-ID", "corr-456")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func validAudit(requestID, correlationID string) map[string]any {
	return map[string]any{
		"metadata": map[string]any{
			"key":            "user:123",
			"event_name":     "user.created",
			"request_id":     requestID,
			"correlation_id": correlationID,
			"event_at":       "2026-12-30T12:00:00Z",
		},
		"data": map[string]any{"name": "Ada"},
	}
}

func readReport(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "docs/perf/001-carga-e-custo.md"))
	if err != nil {
		t.Fatalf("relatorio ausente: %v", err)
	}
	return string(raw)
}

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Clean(filepath.Join(dir, "../.."))
}
