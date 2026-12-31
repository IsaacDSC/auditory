package main_test

import (
	"bytes"
	"encoding/base64"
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
)

const (
	projectsJSON = `{"local":[{"user":"local","pass":"local"},{"user":"local-2","pass":"local-2"}]}`
	auditJSON    = `{"metadata":{"key":"user:123","event_name":"user.created","request_id":"req-1","correlation_id":"corr-1"},"data":{"name":"Ada"}}`
)

func Test002_01_LocalPingWithoutAuth(t *testing.T) {
	nodes := newNodePair(t, http.StatusOK, "pong")
	base := startControlPlane(t, projectsJSON, nodes.urls())
	status, body, _ := call(t, http.MethodGet, base+"/ping", "", "", "")
	if status != http.StatusOK || strings.TrimSpace(body) != "pong" {
		t.Fatalf("002-01: status %d, body %s", status, body)
	}
	if nodes.hits() != 0 {
		t.Fatal("002-01: o ping proprio chamou o no")
	}
}

func Test002_02_FirstCredentialForwardsAudit(t *testing.T) {
	nodes := newNodePair(t, http.StatusCreated, `{"index":1}`)
	base := startControlPlane(t, projectsJSON, nodes.urls())
	status, body, _ := call(t, http.MethodPost, base+"/audit", "local", "local", auditJSON)
	if status != http.StatusCreated || strings.TrimSpace(body) != `{"index":1}` {
		t.Fatalf("002-02: status %d, body %s", status, body)
	}
}

func Test002_03_SecondCredentialForwardsAudit(t *testing.T) {
	nodes := newNodePair(t, http.StatusCreated, `{"index":2}`)
	base := startControlPlane(t, projectsJSON, nodes.urls())
	status, body, _ := call(t, http.MethodPost, base+"/audit", "local-2", "local-2", auditJSON)
	if status != http.StatusCreated || strings.TrimSpace(body) != `{"index":2}` {
		t.Fatalf("002-03: status %d, body %s", status, body)
	}
}

func Test002_04_MissingAuthorizationReturns401(t *testing.T) {
	nodes := newNodePair(t, http.StatusCreated, `{"index":1}`)
	base := startControlPlane(t, projectsJSON, nodes.urls())
	status, body, header := call(t, http.MethodPost, base+"/audit", "", "", auditJSON)
	if status != http.StatusUnauthorized || strings.TrimSpace(body) != "unauthorized" {
		t.Fatalf("002-04: status %d, body %s", status, body)
	}
	if header.Get("WWW-Authenticate") != `Basic realm="auditory"` {
		t.Fatalf("002-04: WWW-Authenticate %q", header.Get("WWW-Authenticate"))
	}
	if nodes.hits() != 0 {
		t.Fatal("002-04: o no recebeu a chamada")
	}
}

func Test002_05_WrongPasswordReturns401(t *testing.T) {
	nodes := newNodePair(t, http.StatusCreated, `{"index":1}`)
	base := startControlPlane(t, projectsJSON, nodes.urls())
	status, body, _ := call(t, http.MethodPost, base+"/audit", "local", "errada", auditJSON)
	if status != http.StatusUnauthorized || strings.TrimSpace(body) != "unauthorized" {
		t.Fatalf("002-05: status %d, body %s", status, body)
	}
	if nodes.hits() != 0 {
		t.Fatal("002-05: o no recebeu a chamada")
	}
}

func Test002_06_UnknownUserReturns401(t *testing.T) {
	nodes := newNodePair(t, http.StatusCreated, `{"index":1}`)
	base := startControlPlane(t, projectsJSON, nodes.urls())
	status, body, _ := call(t, http.MethodPost, base+"/audit", "outro", "local", auditJSON)
	if status != http.StatusUnauthorized || strings.TrimSpace(body) != "unauthorized" {
		t.Fatalf("002-06: status %d, body %s", status, body)
	}
	if nodes.hits() != 0 {
		t.Fatal("002-06: o no recebeu a chamada")
	}
}

func Test002_07_AuthenticatedBulkForwardsNodeResponse(t *testing.T) {
	nodes := newNodePair(t, http.StatusCreated, `{"first_index":1,"last_index":2}`)
	base := startControlPlane(t, projectsJSON, nodes.urls())
	status, body, _ := call(t, http.MethodPost, base+"/audit/bulk", "local", "local", `{"events":[]}`)
	if status != http.StatusCreated || strings.TrimSpace(body) != `{"first_index":1,"last_index":2}` {
		t.Fatalf("002-07: status %d, body %s", status, body)
	}
}

func Test002_08_AuthenticatedPingIsForwarded(t *testing.T) {
	nodes := newNodePair(t, http.StatusOK, "pong")
	base := startControlPlane(t, projectsJSON, nodes.urls())
	status, body, _ := call(t, http.MethodGet, base+"/ping", "local", "local", "")
	if status != http.StatusOK || strings.TrimSpace(body) != "pong" {
		t.Fatalf("002-08: status %d, body %s", status, body)
	}
	if nodes.hits() != 1 || nodes.lastPath() != "/ping" {
		t.Fatalf("002-08: hits %d path %s", nodes.hits(), nodes.lastPath())
	}
}

func Test002_09_InvalidPingAuthorizationReturns401(t *testing.T) {
	nodes := newNodePair(t, http.StatusOK, "pong")
	base := startControlPlane(t, projectsJSON, nodes.urls())
	status, body, _ := call(t, http.MethodGet, base+"/ping", "local", "errada", "")
	if status != http.StatusUnauthorized || strings.TrimSpace(body) != "unauthorized" {
		t.Fatalf("002-09: status %d, body %s", status, body)
	}
	if nodes.hits() != 0 {
		t.Fatal("002-09: o no recebeu a chamada")
	}
}

func Test002_10_ManualRouteWithoutAuthReturns401(t *testing.T) {
	nodes := newNodePair(t, http.StatusOK, `{"published":false}`)
	base := startControlPlane(t, projectsJSON, nodes.urls())
	status, body, _ := call(t, http.MethodPost, base+"/manual-backup", "", "", "")
	if status != http.StatusUnauthorized || strings.TrimSpace(body) != "unauthorized" {
		t.Fatalf("002-10: status %d, body %s", status, body)
	}
	if nodes.hits() != 0 {
		t.Fatal("002-10: o no recebeu a chamada")
	}
}

func Test002_11_ManualRouteWithAuthReturns404(t *testing.T) {
	nodes := newNodePair(t, http.StatusOK, `{"published":false}`)
	base := startControlPlane(t, projectsJSON, nodes.urls())
	status, body, _ := call(t, http.MethodPost, base+"/manual-backup", "local", "local", "")
	if status != http.StatusNotFound || strings.TrimSpace(body) != "not found" {
		t.Fatalf("002-11: status %d, body %s", status, body)
	}
	if nodes.hits() != 0 {
		t.Fatal("002-11: o no recebeu a chamada")
	}
}

func Test002_12_NodeDoesNotReceiveAuthorization(t *testing.T) {
	nodes := newNodePair(t, http.StatusCreated, `{"index":1}`)
	base := startControlPlane(t, projectsJSON, nodes.urls())
	status, _, _ := call(t, http.MethodPost, base+"/audit", "local", "local", auditJSON)
	if status != http.StatusCreated {
		t.Fatalf("002-12: status %d", status)
	}
	if nodes.lastAuth() != "" {
		t.Fatalf("002-12: Authorization chegou ao no: %s", nodes.lastAuth())
	}
}

func Test002_13_AuditJSONIsNotRewritten(t *testing.T) {
	nodes := newNodePair(t, http.StatusCreated, `{"index":1}`)
	base := startControlPlane(t, projectsJSON, nodes.urls())
	status, _, _ := call(t, http.MethodPost, base+"/audit", "local", "local", auditJSON)
	if status != http.StatusCreated {
		t.Fatalf("002-13: status %d", status)
	}
	if nodes.lastBody() != auditJSON {
		t.Fatalf("002-13: body %s", nodes.lastBody())
	}
	if !strings.Contains(nodes.lastBody(), `"key":"user:123"`) {
		t.Fatal("002-13: key deixou de ser user:123")
	}
}

func Test002_14_NextCallGoesToNextNode(t *testing.T) {
	nodes := newNodePair(t, http.StatusCreated, `{"index":1}`)
	base := startControlPlane(t, projectsJSON, nodes.urls())
	if status, _, _ := call(t, http.MethodPost, base+"/audit", "local", "local", auditJSON); status != http.StatusCreated {
		t.Fatalf("002-14: primeira status %d", status)
	}
	if status, _, _ := call(t, http.MethodPost, base+"/audit", "local", "local", auditJSON); status != http.StatusCreated {
		t.Fatalf("002-14: segunda status %d", status)
	}
	if nodes.hitA() != 1 || nodes.hitB() != 1 {
		t.Fatalf("002-14: node-a %d node-b %d", nodes.hitA(), nodes.hitB())
	}
}

func Test002_15_ConnectionFailureTriesNextNode(t *testing.T) {
	dead := closedURL(t)
	alive := newNode(t, "node-b", http.StatusCreated, `{"index":3}`)
	base := startControlPlane(t, projectsJSON, dead+","+alive.URL)
	status, body, _ := call(t, http.MethodPost, base+"/audit", "local", "local", auditJSON)
	if status != http.StatusCreated || strings.TrimSpace(body) != `{"index":3}` {
		t.Fatalf("002-15: status %d, body %s", status, body)
	}
	if alive.hits() != 1 {
		t.Fatal("002-15: node-b nao recebeu a chamada")
	}
}

func Test002_16_TimeoutDoesNotTryNextNode(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(8 * time.Second)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"index":1}`))
	}))
	t.Cleanup(slow.Close)
	next := newNode(t, "node-b", http.StatusCreated, `{"index":9}`)
	base := startControlPlane(t, projectsJSON, slow.URL+","+next.URL)
	client := &http.Client{Timeout: 10 * time.Second}
	req, err := http.NewRequest(http.MethodPost, base+"/audit", strings.NewReader(auditJSON))
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth("local", "local")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("002-16: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusServiceUnavailable || strings.TrimSpace(string(body)) != "cluster unavailable" {
		t.Fatalf("002-16: status %d, body %s", resp.StatusCode, body)
	}
	if next.hits() != 0 {
		t.Fatal("002-16: node-b recebeu a chamada")
	}
}

func Test002_17_NoNodeAcceptsConnection(t *testing.T) {
	base := startControlPlane(t, projectsJSON, closedURL(t)+","+closedURL(t))
	status, body, _ := call(t, http.MethodPost, base+"/audit", "local", "local", auditJSON)
	if status != http.StatusServiceUnavailable || strings.TrimSpace(body) != "cluster unavailable" {
		t.Fatalf("002-17: status %d, body %s", status, body)
	}
}

func Test002_18_NodeConflictIsReturnedWithoutRetry(t *testing.T) {
	first := newNode(t, "node-a", http.StatusConflict, "commit unavailable")
	second := newNode(t, "node-b", http.StatusCreated, `{"index":1}`)
	base := startControlPlane(t, projectsJSON, first.URL+","+second.URL)
	status, body, _ := call(t, http.MethodPost, base+"/audit", "local", "local", auditJSON)
	if status != http.StatusConflict || strings.TrimSpace(body) != "commit unavailable" {
		t.Fatalf("002-18: status %d, body %s", status, body)
	}
	if second.hits() != 0 {
		t.Fatal("002-18: node-b recebeu a chamada")
	}
}

func Test002_19_NodeBadRequestIsReturned(t *testing.T) {
	nodes := newNodePair(t, http.StatusBadRequest, "invalid character")
	base := startControlPlane(t, projectsJSON, nodes.urls())
	status, _, _ := call(t, http.MethodPost, base+"/audit", "local", "local", "invalid-json")
	if status != http.StatusBadRequest {
		t.Fatalf("002-19: status %d", status)
	}
	if nodes.lastBody() != "invalid-json" {
		t.Fatalf("002-19: body %s", nodes.lastBody())
	}
}

func Test002_20_MissingProjectsPreventsStart(t *testing.T) {
	assertStartFails(t, "002-20", "", "http://127.0.0.1:9")
}

func Test002_21_InvalidProjectsJSONPreventsStart(t *testing.T) {
	assertStartFails(t, "002-21", "invalid-json", "http://127.0.0.1:9")
}

func Test002_22_RepeatedUserPreventsStart(t *testing.T) {
	assertStartFails(t, "002-22", `{"local":[{"user":"local","pass":"a"}],"outro":[{"user":"local","pass":"b"}]}`, "http://127.0.0.1:9")
}

func Test002_23_EmptyPassPreventsStart(t *testing.T) {
	assertStartFails(t, "002-23", `{"local":[{"user":"local","pass":""}]}`, "http://127.0.0.1:9")
}

func Test002_24_MissingNodesPreventsStart(t *testing.T) {
	assertStartFails(t, "002-24", projectsJSON, "")
}

func Test002_27_ProjectWithoutCredentialPreventsStart(t *testing.T) {
	assertStartFails(t, "002-27", `{"local":[]}`, "http://127.0.0.1:9")
}

func Test002_26_LoadRequiresBasicAuth(t *testing.T) {
	if testing.Short() {
		t.Skip("002-26: carga fora da suite curta")
	}
	cmd := exec.Command("go", "run", "./cmd/load")
	cmd.Dir = repoRoot(t)
	cmd.Env = append(os.Environ(), "LOAD_USER=", "LOAD_PASS=")
	if err := cmd.Run(); err == nil {
		t.Fatal("002-26: a carga subiu sem LOAD_USER e LOAD_PASS")
	}
}

type nodeRecorder struct {
	URL  string
	mu   sync.Mutex
	n    int
	path string
	auth string
	body string
}

func newNode(t *testing.T, name string, status int, body string) *nodeRecorder {
	t.Helper()
	rec := &nodeRecorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		rec.mu.Lock()
		rec.n++
		rec.path = r.URL.Path
		rec.auth = r.Header.Get("Authorization")
		rec.body = string(raw)
		rec.mu.Unlock()
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	rec.URL = srv.URL
	_ = name
	return rec
}

func (n *nodeRecorder) hits() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.n
}

type nodePair struct {
	a *nodeRecorder
	b *nodeRecorder
}

func newNodePair(t *testing.T, status int, body string) *nodePair {
	t.Helper()
	return &nodePair{a: newNode(t, "node-a", status, body), b: newNode(t, "node-b", status, body)}
}

func (p *nodePair) urls() string { return p.a.URL + "," + p.b.URL }

func (p *nodePair) hits() int { return p.a.hits() + p.b.hits() }

func (p *nodePair) hitA() int { return p.a.hits() }

func (p *nodePair) hitB() int { return p.b.hits() }

func (p *nodePair) lastPath() string {
	if p.b.hits() > 0 {
		return p.b.pathValue()
	}
	return p.a.pathValue()
}

func (p *nodePair) lastAuth() string {
	if p.b.hits() > 0 {
		return p.b.authValue()
	}
	return p.a.authValue()
}

func (p *nodePair) lastBody() string {
	if p.b.hits() > 0 {
		return p.b.bodyValue()
	}
	return p.a.bodyValue()
}

func (n *nodeRecorder) pathValue() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.path
}

func (n *nodeRecorder) authValue() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.auth
}

func (n *nodeRecorder) bodyValue() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.body
}

func startControlPlane(t *testing.T, projects, nodes string) string {
	t.Helper()
	bin := buildControlPlane(t)
	port := freePort(t)
	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(),
		"CONTROL_PROJECTS="+projects,
		"CONTROL_NODES="+nodes,
		"PORT="+port,
	)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", "127.0.0.1:"+port, 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return "http://127.0.0.1:" + port
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("control plane nao abriu a porta")
	return ""
}

func assertStartFails(t *testing.T, tag, projects, nodes string) {
	t.Helper()
	bin := buildControlPlane(t)
	port := freePort(t)
	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(), "PORT="+port)
	if projects != "" {
		cmd.Env = append(cmd.Env, "CONTROL_PROJECTS="+projects)
	}
	if nodes != "" {
		cmd.Env = append(cmd.Env, "CONTROL_NODES="+nodes)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("%s: %v", tag, err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatalf("%s: o processo encerrou com sucesso", tag)
		}
	case <-time.After(3 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("%s: o processo continuou de pe", tag)
	}
	conn, err := net.DialTimeout("tcp", "127.0.0.1:"+port, 200*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		t.Fatalf("%s: a porta HTTP abriu", tag)
	}
}

func buildControlPlane(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "control-plane")
	build := exec.Command("go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build control-plane: %v\n%s", err, out)
	}
	return bin
}

func call(t *testing.T, method, url, user, pass, body string) (int, string, http.Header) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = bytes.NewBufferString(body)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if user != "" || pass != "" {
		req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(user+":"+pass)))
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw), resp.Header
}

func closedURL(t *testing.T) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := lis.Addr().String()
	_ = lis.Close()
	return "http://" + addr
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

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod nao encontrado")
		}
		dir = parent
	}
}
