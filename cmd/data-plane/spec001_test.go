package main_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/IsaacDSC/auditory/internal/cfg"
)

func Test001_22_ProxyCommitsRequestBeforeTarget(t *testing.T) {
	proxyURL, targetHit := startSpecProxy(t, "http://127.0.0.1:1")
	req, _ := http.NewRequest(http.MethodGet, proxyURL+"/orders", nil)
	req.Header.Set("X-Client-ID", "client-1")
	req.Header.Set("X-Request-ID", "req-p1")
	req.Header.Set("X-Correlation-ID", "corr-p1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("001-22: %v", err)
	}
	defer resp.Body.Close()
	if targetHit() {
		t.Fatal("001-22: o eco recebeu a chamada antes do commit de http_request")
	}
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("001-22: status %d", resp.StatusCode)
	}
}

func Test001_23_ProxyCommitsResponseBeforeClient(t *testing.T) {
	proxyURL, _ := startSpecProxy(t, echoURL(t))
	req, _ := http.NewRequest(http.MethodGet, proxyURL+"/orders", nil)
	req.Header.Set("X-Request-ID", "req-p2")
	req.Header.Set("X-Correlation-ID", "corr-p2")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("001-23: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusServiceUnavailable || !strings.Contains(string(body), "audit commit failed") {
		t.Fatalf("001-23: status %d, body %s", resp.StatusCode, body)
	}
}

func Test001_24_RequestCommitFailureReturns503(t *testing.T) {
	proxyURL, targetHit := startSpecProxy(t, echoURL(t))
	resp, err := http.Get(proxyURL + "/orders")
	if err != nil {
		t.Fatalf("001-24: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusServiceUnavailable || strings.TrimSpace(string(body)) != "audit commit failed" {
		t.Fatalf("001-24: status %d, body %s", resp.StatusCode, body)
	}
	if targetHit() {
		t.Fatal("001-24: o eco recebeu a chamada")
	}
}

func Test001_25_ResponseCommitFailureReturns503(t *testing.T) {
	proxyURL, _ := startSpecProxy(t, echoURL(t))
	resp, err := http.Get(proxyURL + "/orders")
	if err != nil {
		t.Fatalf("001-25: %v", err)
	}
	defer resp.Body.Close()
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
	proxyURL, _ := startSpecProxy(t, echoURL(t))
	req, _ := http.NewRequest(http.MethodGet, proxyURL+"/orders", nil)
	req.Header.Set("Authorization", "Bearer secret")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("001-26: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusOK && strings.Contains(string(body), "echo-ok") {
		t.Fatal("001-26: proxy devolveu a response sem commit de http_request mascarado")
	}
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("001-26: status %d, body %s", resp.StatusCode, body)
	}
}

func Test001_27_ProxyFillsMissingIDs(t *testing.T) {
	proxyURL, _ := startSpecProxy(t, echoURL(t))
	resp, err := http.Get(proxyURL + "/orders")
	if err != nil {
		t.Fatalf("001-27: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusOK && strings.Contains(string(body), "echo-ok") {
		t.Fatal("001-27: proxy devolveu a response sem commit de http_request com ids preenchidos")
	}
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("001-27: status %d, body %s", resp.StatusCode, body)
	}
}

func startSpecProxy(t *testing.T, target string) (string, func() bool) {
	t.Helper()
	hit := false
	if target == "" {
		t.Fatal("target vazio")
	}
	port := "19191"
	bin := filepath.Join(t.TempDir(), "data-plane")
	build := exec.Command("go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build data-plane: %v\n%s", err, out)
	}
	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(),
		"TARGET_URL="+target,
		"AUDIT_URL=http://127.0.0.1:1",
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
		resp, err := http.Get(proxyURL + "/ping-probe")
		if err == nil {
			resp.Body.Close()
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	return proxyURL, func() bool { return hit }
}

func echoURL(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("echo-ok"))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}
