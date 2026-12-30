package main_test

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/IsaacDSC/auditory/internal/audit"
	"github.com/IsaacDSC/auditory/internal/cfg"
)

func Test001_22_ProxyCommitsRequestBeforeTarget(t *testing.T) {
	audit := newAuditStub(t, http.StatusCreated, http.StatusCreated)
	proxyURL, targetHit, targetAt := startSpecProxy(t, "", audit.URL)
	audit.onRequest = func() {
		if targetHit() {
			t.Error("001-22: o eco recebeu a chamada antes do commit de http_request")
		}
	}
	req, _ := http.NewRequest(http.MethodGet, proxyURL+"/orders", nil)
	req.Header.Set("X-Client-ID", "client-1")
	req.Header.Set("X-Request-ID", "req-p1")
	req.Header.Set("X-Correlation-ID", "corr-p1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("001-22: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "echo-ok") {
		t.Fatalf("001-22: status %d, body %s", resp.StatusCode, body)
	}
	if !targetHit() {
		t.Fatal("001-22: o eco nao recebeu a chamada")
	}
	if audit.requestAt.IsZero() || targetAt().IsZero() || audit.requestAt.After(targetAt()) {
		t.Fatal("001-22: http_request nao foi confirmado antes do eco")
	}
}

func Test001_23_ProxyCommitsResponseBeforeClient(t *testing.T) {
	audit := newAuditStub(t, http.StatusCreated, http.StatusCreated)
	release := make(chan struct{})
	audit.blockResponse = release
	proxyURL, _, _ := startSpecProxy(t, "", audit.URL)
	req, _ := http.NewRequest(http.MethodGet, proxyURL+"/orders", nil)
	req.Header.Set("X-Request-ID", "req-p2")
	req.Header.Set("X-Correlation-ID", "corr-p2")

	done := make(chan *http.Response, 1)
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Errorf("001-23: %v", err)
			done <- nil
			return
		}
		done <- resp
	}()

	select {
	case <-audit.responseSeen:
	case <-time.After(3 * time.Second):
		t.Fatal("001-23: http_response nao chegou ao cluster")
	}
	select {
	case <-done:
		t.Fatal("001-23: a response voltou ao cliente antes do commit de http_response")
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	resp := <-done
	if resp == nil {
		t.Fatal("001-23: response ausente")
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "echo-ok") {
		t.Fatalf("001-23: status %d, body %s", resp.StatusCode, body)
	}
	if audit.response.Metadata.RequestID != "req-p2" || audit.response.Metadata.CorrelationID != "corr-p2" {
		t.Fatalf("001-23: ids %s %s", audit.response.Metadata.RequestID, audit.response.Metadata.CorrelationID)
	}
	if audit.response.Metadata.EventName != "http_response" {
		t.Fatalf("001-23: event %s", audit.response.Metadata.EventName)
	}
}

func Test001_24_RequestCommitFailureReturns503(t *testing.T) {
	audit := newAuditStub(t, http.StatusConflict, http.StatusCreated)
	proxyURL, targetHit, _ := startSpecProxy(t, "", audit.URL)
	resp, err := http.Get(proxyURL + "/orders")
	if err != nil {
		t.Fatalf("001-24: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusServiceUnavailable || strings.TrimSpace(string(body)) != "audit commit failed" {
		t.Fatalf("001-24: status %d, body %s", resp.StatusCode, body)
	}
	if targetHit() {
		t.Fatal("001-24: o eco recebeu a chamada")
	}
}

func Test001_25_ResponseCommitFailureReturns503(t *testing.T) {
	audit := newAuditStub(t, http.StatusCreated, http.StatusConflict)
	proxyURL, _, _ := startSpecProxy(t, "", audit.URL)
	resp, err := http.Get(proxyURL + "/orders")
	if err != nil {
		t.Fatalf("001-25: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusServiceUnavailable || strings.TrimSpace(string(body)) != "audit commit failed" {
		t.Fatalf("001-25: status %d, body %s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), "echo-ok") {
		t.Fatal("001-25: a response do eco voltou ao cliente")
	}
}

func Test001_26_ProxyMasksListedHeader(t *testing.T) {
	cfg.SetConfig(&cfg.GeneralConfig{AppConfig: cfg.AppConfig{ReplacedAudit: "authorization"}})
	audit := newAuditStub(t, http.StatusCreated, http.StatusCreated)
	proxyURL, _, _ := startSpecProxy(t, "", audit.URL)
	req, _ := http.NewRequest(http.MethodGet, proxyURL+"/orders", nil)
	req.Header.Set("Authorization", "Bearer secret")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("001-26: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("001-26: status %d", resp.StatusCode)
	}
	raw, _ := json.Marshal(audit.request.Data)
	if strings.Contains(string(raw), "Bearer secret") || !strings.Contains(string(raw), "*************") {
		t.Fatalf("001-26: header nao mascarado: %s", raw)
	}
}

func Test001_27_ProxyFillsMissingIDs(t *testing.T) {
	audit := newAuditStub(t, http.StatusCreated, http.StatusCreated)
	proxyURL, _, _ := startSpecProxy(t, "", audit.URL)
	resp, err := http.Get(proxyURL + "/orders")
	if err != nil {
		t.Fatalf("001-27: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("001-27: status %d", resp.StatusCode)
	}
	if audit.request.Metadata.Key != "unknown" || audit.request.Metadata.CorrelationID != "unknown" {
		t.Fatalf("001-27: key %s correlation %s", audit.request.Metadata.Key, audit.request.Metadata.CorrelationID)
	}
	if _, err := time.Parse("20060102150405.000000000", audit.request.Metadata.RequestID); err != nil {
		t.Fatalf("001-27: request_id %s", audit.request.Metadata.RequestID)
	}
}

type auditStub struct {
	URL            string
	request        audit.DataAudit
	response       audit.DataAudit
	requestAt      time.Time
	responseSeen   chan struct{}
	blockResponse  chan struct{}
	onRequest      func()
	requestStatus  int
	responseStatus int
	once           sync.Once
}

func newAuditStub(t *testing.T, requestStatus, responseStatus int) *auditStub {
	t.Helper()
	stub := &auditStub{
		responseSeen:   make(chan struct{}),
		requestStatus:  requestStatus,
		responseStatus: responseStatus,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var event audit.DataAudit
		_ = json.NewDecoder(r.Body).Decode(&event)
		switch event.Metadata.EventName {
		case "http_request":
			stub.request = event
			stub.requestAt = time.Now()
			if stub.onRequest != nil {
				stub.onRequest()
			}
			w.WriteHeader(stub.requestStatus)
		case "http_response":
			stub.response = event
			stub.once.Do(func() { close(stub.responseSeen) })
			if stub.blockResponse != nil {
				<-stub.blockResponse
			}
			w.WriteHeader(stub.responseStatus)
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
		_, _ = w.Write([]byte(`{"index":1}`))
	}))
	stub.URL = srv.URL
	t.Cleanup(srv.Close)
	return stub
}

func startSpecProxy(t *testing.T, target, auditURL string) (string, func() bool, func() time.Time) {
	t.Helper()
	var mu sync.Mutex
	hit := false
	var hitAt time.Time
	if target == "" {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			hit = true
			hitAt = time.Now()
			mu.Unlock()
			_, _ = w.Write([]byte("echo-ok"))
		}))
		t.Cleanup(srv.Close)
		target = srv.URL
	}
	port := freePort(t)
	bin := filepath.Join(t.TempDir(), "data-plane")
	build := exec.Command("go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build data-plane: %v\n%s", err, out)
	}
	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(),
		"TARGET_URL="+target,
		"AUDIT_URL="+auditURL,
		"PORT="+port,
		"APP_REPLACED_AUDIT=authorization",
	)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })

	proxyURL := "http://127.0.0.1:" + port
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", "127.0.0.1:"+port, 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	return proxyURL, func() bool {
			mu.Lock()
			defer mu.Unlock()
			return hit
		}, func() time.Time {
			mu.Lock()
			defer mu.Unlock()
			return hitAt
		}
}

func freePort(t *testing.T) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, err := net.SplitHostPort(lis.Addr().String())
	_ = lis.Close()
	if err != nil {
		t.Fatal(err)
	}
	return port
}
