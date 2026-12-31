package main_test

import (
	"net/http"
	"testing"
)

func Test002_25_DataPlaneStillPostsToNode(t *testing.T) {
	audit := newAuditStub(t, http.StatusCreated, http.StatusCreated)
	proxyURL, _, _ := startSpecProxy(t, "", audit.URL)
	req, err := http.NewRequest(http.MethodGet, proxyURL+"/orders", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Request-ID", "req-002-25")
	req.Header.Set("X-Correlation-ID", "corr-002-25")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("002-25: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("002-25: status %d", resp.StatusCode)
	}
	if audit.request.Metadata.EventName != "http_request" {
		t.Fatalf("002-25: o no nao recebeu http_request, veio %q", audit.request.Metadata.EventName)
	}
}
