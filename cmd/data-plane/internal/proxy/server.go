package proxy

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"time"
)

type InputAudit struct {
	Method         string
	Path           string
	Query          string
	Headers        http.Header
	Body           []byte
	StatusCode     int
	RequestHeaders http.Header
}

type AuditorFn func(ctx context.Context, input InputAudit) error

type AuditProxy struct {
	proxy            *httputil.ReverseProxy
	target           *url.URL
	requestCallback  AuditorFn
	responseCallback AuditorFn
}

func NewAuditProxy(target *url.URL, requestCallback AuditorFn, responseCallback AuditorFn) *AuditProxy {
	proxy := httputil.NewSingleHostReverseProxy(target)

	ap := &AuditProxy{
		proxy:            proxy,
		target:           target,
		requestCallback:  requestCallback,
		responseCallback: responseCallback,
	}

	proxy.Director = ap.director
	proxy.ModifyResponse = ap.modifyResponse
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		http.Error(w, err.Error(), http.StatusBadGateway)
	}

	return ap
}

func (ap *AuditProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body []byte
	if r.Body != nil {
		body, _ = io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewBuffer(body))
	}

	if r.Header.Get("X-Request-ID") == "" {
		r.Header.Set("X-Request-ID", time.Now().Format("20060102150405.000000000"))
	}

	if err := ap.requestCallback(r.Context(), InputAudit{
		Headers: r.Header,
		Body:    body,
		Method:  r.Method,
		Path:    r.URL.Path,
		Query:   r.URL.RawQuery,
	}); err != nil {
		http.Error(w, "audit commit failed", http.StatusServiceUnavailable)
		return
	}

	ap.proxy.ServeHTTP(w, r)
}

func (ap *AuditProxy) director(r *http.Request) {
	r.URL.Scheme = ap.target.Scheme
	r.URL.Host = ap.target.Host
	r.Host = ap.target.Host
}

func (ap *AuditProxy) modifyResponse(resp *http.Response) error {
	var body []byte
	if resp.Body != nil {
		body, _ = io.ReadAll(resp.Body)
		resp.Body = io.NopCloser(bytes.NewBuffer(body))
	}

	if err := ap.responseCallback(resp.Request.Context(), InputAudit{
		Headers:        resp.Header,
		Body:           body,
		StatusCode:     resp.StatusCode,
		RequestHeaders: resp.Request.Header,
	}); err != nil {
		resp.StatusCode = http.StatusServiceUnavailable
		resp.Status = "503 Service Unavailable"
		msg := []byte("audit commit failed\n")
		resp.Body = io.NopCloser(bytes.NewBuffer(msg))
		resp.ContentLength = int64(len(msg))
		resp.Header.Set("Content-Type", "text/plain; charset=utf-8")
		resp.Header.Set("Content-Length", strconv.Itoa(len(msg)))
		resp.Header.Del("Content-Encoding")
		resp.Header.Del("Transfer-Encoding")
	}

	return nil
}
