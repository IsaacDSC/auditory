package handle

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptrace"
	"time"

	"github.com/IsaacDSC/auditory/cmd/control-plane/internal/auth"
	"github.com/IsaacDSC/auditory/cmd/control-plane/internal/forward"
)

const nodeTimeout = 6 * time.Second

// Proxy autentica a chamada do projeto e encaminha as rotas do cluster.
type Proxy struct {
	catalog  auth.Catalog
	balancer *forward.Balancer
	client   *http.Client
}

// New monta o proxy. O cliente espera no maximo 6s pela resposta do no.
func New(catalog auth.Catalog, balancer *forward.Balancer) *Proxy {
	return &Proxy{
		catalog:  catalog,
		balancer: balancer,
		client:   &http.Client{Timeout: nodeTimeout},
	}
}

// Handler registra o ping proprio, as rotas encaminhadas e a recusa das demais.
func (p *Proxy) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ping", p.ping)
	mux.HandleFunc("POST /audit", p.forwardAuthed)
	mux.HandleFunc("POST /audit/bulk", p.forwardAuthed)
	mux.HandleFunc("/", p.unknown)
	return mux
}

func (p *Proxy) ping(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "" {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("pong"))
		return
	}
	if !p.authorized(r) {
		unauthorized(w)
		return
	}
	p.forward(w, r)
}

func (p *Proxy) forwardAuthed(w http.ResponseWriter, r *http.Request) {
	if !p.authorized(r) {
		unauthorized(w)
		return
	}
	p.forward(w, r)
}

func (p *Proxy) unknown(w http.ResponseWriter, r *http.Request) {
	if !p.authorized(r) {
		unauthorized(w)
		return
	}
	http.Error(w, "not found", http.StatusNotFound)
}

func (p *Proxy) authorized(r *http.Request) bool {
	user, pass, ok := r.BasicAuth()
	if !ok {
		return false
	}
	return p.catalog.Accept(user, pass)
}

func (p *Proxy) forward(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "cluster unavailable", http.StatusServiceUnavailable)
		return
	}
	start := p.balancer.Next()
	for attempt := 0; attempt < p.balancer.Len(); attempt++ {
		node := p.balancer.Node((start + attempt) % p.balancer.Len())
		resp, connected, err := p.call(r, node.String(), body)
		if err != nil {
			if connected {
				http.Error(w, "cluster unavailable", http.StatusServiceUnavailable)
				return
			}
			continue
		}
		copyResponse(w, resp)
		return
	}
	http.Error(w, "cluster unavailable", http.StatusServiceUnavailable)
}

func (p *Proxy) call(r *http.Request, base string, body []byte) (*http.Response, bool, error) {
	target := base + r.URL.RequestURI()
	req, err := http.NewRequestWithContext(r.Context(), r.Method, target, bytes.NewReader(body))
	if err != nil {
		return nil, false, err
	}
	for key, values := range r.Header {
		if http.CanonicalHeaderKey(key) == "Authorization" {
			continue
		}
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	connected := false
	trace := &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { connected = true },
	}
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, connected, err
	}
	return resp, true, nil
}

func copyResponse(w http.ResponseWriter, resp *http.Response) {
	defer func() { _ = resp.Body.Close() }()
	for key, values := range resp.Header {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Basic realm="auditory"`)
	http.Error(w, "unauthorized", http.StatusUnauthorized)
}
