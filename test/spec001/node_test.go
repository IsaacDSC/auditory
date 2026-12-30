package spec001_test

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
)

func Test001_01_LeaderAuditReturnsIndex(t *testing.T) {
	base := startLeader(t)
	status, body := postAudit(t, base, validAudit("req-123", "corr-456"))
	if status != http.StatusCreated {
		t.Fatalf("001-01: status %d, body %s", status, body)
	}
	if strings.TrimSpace(body) != `{"index":1}` {
		t.Fatalf("001-01: body %s", body)
	}
}

func Test001_02_FollowerAuditReturnsIndex(t *testing.T) {
	follower := startFollower(t)
	status, body := postAudit(t, follower, validAudit("req-200", "corr-200"))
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
	base := startLeader(t)
	status, _ := postRaw(t, base+"/audit", "invalid-json")
	if status != http.StatusBadRequest {
		t.Fatalf("001-03: status %d", status)
	}
}

func Test001_04_MissingKeyReturns400(t *testing.T) {
	base := startLeader(t)
	payload := validAudit("req-123", "corr-456")
	payload["metadata"].(map[string]any)["key"] = ""
	status, _ := postAudit(t, base, payload)
	if status != http.StatusBadRequest {
		t.Fatalf("001-04: status %d", status)
	}
}

func Test001_05_NoMajorityReturns409(t *testing.T) {
	base := startWithoutMajority(t)
	status, body := postAudit(t, base, validAudit("req-409", "corr-409"))
	if status != http.StatusConflict || strings.TrimSpace(body) != "commit unavailable" {
		t.Fatalf("001-05: status %d, body %s", status, body)
	}
}

func Test001_06_CommitTimeoutReturns409(t *testing.T) {
	base := startCommitTimeout(t)
	status, body := postAudit(t, base, validAudit("req-timeout", "corr-timeout"))
	if status != http.StatusConflict || strings.TrimSpace(body) != "commit unavailable" {
		t.Fatalf("001-06: status %d, body %s", status, body)
	}
}

func Test001_07_FollowerWithoutLeaderReturns503(t *testing.T) {
	follower := startFollowerWithoutLeader(t)
	status, body := postAudit(t, follower, validAudit("req-503", "corr-503"))
	if status != http.StatusServiceUnavailable || strings.TrimSpace(body) != "leader unavailable" {
		t.Fatalf("001-07: status %d, body %s", status, body)
	}
}

func Test001_08_MissingEventAtIsFilled(t *testing.T) {
	base := startLeader(t)
	payload := validAudit("req-at", "corr-at")
	delete(payload["metadata"].(map[string]any), "event_at")
	status, body := postAudit(t, base, payload)
	if status != http.StatusCreated {
		t.Fatalf("001-08: status %d, body %s", status, body)
	}
	if !committedEventAt(t, "2026-12-30T12:00:00Z") {
		t.Fatal("001-08: event_at commitado diferente de 2026-12-30T12:00:00Z")
	}
}

func Test001_09_ReplayWritesAnotherIndex(t *testing.T) {
	base := startLeader(t)
	payload := validAudit("req-dup", "corr-dup")
	status, body := postAudit(t, base, payload)
	if status != http.StatusCreated || strings.TrimSpace(body) != `{"index":1}` {
		t.Fatalf("001-09: primeira escrita status %d, body %s", status, body)
	}
	status, body = postAudit(t, base, payload)
	if status != http.StatusCreated || strings.TrimSpace(body) != `{"index":2}` {
		t.Fatalf("001-09: reenvio status %d, body %s", status, body)
	}
}

func Test001_10_BulkReturnsIndexRange(t *testing.T) {
	base := startLeader(t)
	status, body := postBulk(t, base, 3, true)
	if status != http.StatusCreated || strings.TrimSpace(body) != `{"first_index":1,"last_index":3}` {
		t.Fatalf("001-10: status %d, body %s", status, body)
	}
}

func Test001_11_BulkInvalidItemReturns400(t *testing.T) {
	base := startLeader(t)
	status, _ := postBulk(t, base, 3, false)
	if status != http.StatusBadRequest {
		t.Fatalf("001-11: status %d", status)
	}
	if committedCount(t) != 0 {
		t.Fatal("001-11: lote invalido entrou no log")
	}
}

func Test001_12_EmptyBulkReturns400(t *testing.T) {
	base := startLeader(t)
	status, _ := postRaw(t, base+"/audit/bulk", `{"events":[]}`)
	if status != http.StatusBadRequest {
		t.Fatalf("001-12: status %d", status)
	}
}

func Test001_13_BulkOver100Returns400(t *testing.T) {
	base := startLeader(t)
	status, _ := postBulk(t, base, 101, true)
	if status != http.StatusBadRequest {
		t.Fatalf("001-13: status %d", status)
	}
}

func Test001_14_PingReturnsPong(t *testing.T) {
	base := startLeader(t)
	resp, err := http.Get(base + "/ping")
	if err != nil {
		t.Fatalf("001-14: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(body) != "pong" {
		t.Fatalf("001-14: status %d, body %s", resp.StatusCode, body)
	}
}

func Test001_15_MergeByTimePublishesParquet(t *testing.T) {
	base := startLeader(t)
	postAudit(t, base, validAudit("req-merge", "corr-merge"))
	time.Sleep(31 * time.Second)
	if !bucketHas(t, "audits/1-1.parquet") {
		t.Fatal("001-15: audits/1-1.parquet ausente")
	}
}

func Test001_16_MergeBySizePublishesParquet(t *testing.T) {
	startLeaderWithPendingBytes(t, 8388608)
	if !bucketHasAnyParquet(t) {
		t.Fatal("001-16: Parquet do intervalo ausente")
	}
}

func Test001_17_WALRemainsUntilPublishedIndex(t *testing.T) {
	base := startLeader(t)
	postAudit(t, base, validAudit("req-wal", "corr-wal"))
	if !walHasIndex(t, "data/node2", 1) {
		t.Fatal("001-17: index 1 ausente no WAL do no 2")
	}
}

func Test001_18_ManualBackupPublishesParquet(t *testing.T) {
	base := startLeader(t)
	postAudit(t, base, validAudit("req-man", "corr-man"))
	status, body := postRaw(t, base+"/manual-backup", "")
	if status != http.StatusOK || !strings.Contains(body, `"published":true`) || !strings.Contains(body, "audits/1-1.parquet") {
		t.Fatalf("001-18: status %d, body %s", status, body)
	}
	if !bucketHas(t, "audits/1-1.parquet") {
		t.Fatal("001-18: objeto ausente")
	}
}

func Test001_19_ManualStoreOnFollowerForwards(t *testing.T) {
	leader := startLeader(t)
	postAudit(t, leader, validAudit("req-fwd", "corr-fwd"))
	follower := followerURL(t)
	status, _ := postRaw(t, follower+"/manual-store", "")
	if status != http.StatusOK || !bucketHasAnyParquet(t) {
		t.Fatalf("001-19: status %d", status)
	}
}

func Test001_20_ManualWithoutNewEntry(t *testing.T) {
	base := startLeader(t)
	status, body := postRaw(t, base+"/manual-backup", "")
	if status != http.StatusOK || strings.TrimSpace(body) != `{"published":false}` {
		t.Fatalf("001-20: status %d, body %s", status, body)
	}
}

func Test001_21_UploadFailureDoesNotTruncate(t *testing.T) {
	base := startLeaderWithBucketFailure(t)
	postAudit(t, base, validAudit("req-up", "corr-up"))
	status, _ := postRaw(t, base+"/manual-backup", "")
	if status != http.StatusInternalServerError {
		t.Fatalf("001-21: status %d", status)
	}
	if !walHasIndex(t, "data/node1", 1) {
		t.Fatal("001-21: WAL truncado depois da falha de upload")
	}
}

func Test001_28_RestartKeepsLog(t *testing.T) {
	base := startLeader(t)
	postAudit(t, base, validAudit("req-rst", "corr-rst"))
	restartLeader(t)
	if bootstrapWasRedone(t) {
		t.Fatal("001-28: bootstrap refeito")
	}
	if !walHasIndex(t, "data/node1", 1) {
		t.Fatal("001-28: index 1 sumiu depois do reinicio")
	}
}

func Test001_29_LoadRecordsCommittedRate(t *testing.T) {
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
	report := readReport(t)
	for _, want := range []string{"CPU", "memoria", "disco", "MinIO", "total"} {
		if !strings.Contains(report, want) {
			t.Fatalf("001-30: relatorio sem %s", want)
		}
	}
}

func startLeader(t *testing.T) string {
	t.Helper()
	buildNode(t)
	t.Fatal("001: cluster de nos ainda nao sobe para este cenario")
	return ""
}

func startFollower(t *testing.T) string {
	t.Helper()
	return startLeader(t)
}

func startWithoutMajority(t *testing.T) string {
	t.Helper()
	return startLeader(t)
}

func startCommitTimeout(t *testing.T) string {
	t.Helper()
	return startLeader(t)
}

func startFollowerWithoutLeader(t *testing.T) string {
	t.Helper()
	return startLeader(t)
}

func startLeaderWithPendingBytes(t *testing.T, _ int) {
	t.Helper()
	startLeader(t)
}

func startLeaderWithBucketFailure(t *testing.T) string {
	t.Helper()
	return startLeader(t)
}

func followerURL(t *testing.T) string {
	t.Helper()
	return startLeader(t)
}

func restartLeader(t *testing.T) {
	t.Helper()
	startLeader(t)
}

func buildNode(t *testing.T) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "node")
	cmd := exec.Command("go", "build", "-o", bin, "github.com/IsaacDSC/auditory/cmd/node")
	cmd.Dir = repoRoot(t)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cmd/node ainda nao implementa a spec 001: %v\n%s", err, out)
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
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-ID", "req-123")
	req.Header.Set("X-Correlation-ID", "corr-456")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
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

func committedEventAt(t *testing.T, _ string) bool {
	t.Helper()
	t.Fatal("001-08: leitura do event_at commitado ainda nao existe")
	return false
}

func committedCount(t *testing.T) int {
	t.Helper()
	t.Fatal("001-11: contagem do log ainda nao existe")
	return 0
}

func bucketHas(t *testing.T, _ string) bool {
	t.Helper()
	return false
}

func bucketHasAnyParquet(t *testing.T) bool {
	t.Helper()
	return false
}

func walHasIndex(t *testing.T, _ string, _ int) bool {
	t.Helper()
	return false
}

func bootstrapWasRedone(t *testing.T) bool {
	t.Helper()
	return true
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
