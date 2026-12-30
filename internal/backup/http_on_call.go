package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/IsaacDSC/auditory/internal/audit"
	"github.com/IsaacDSC/auditory/internal/cfg"
	"github.com/IsaacDSC/auditory/pkg/clock"
	"github.com/IsaacDSC/auditory/pkg/ctxkey"
	"github.com/IsaacDSC/auditory/pkg/mu"
)

const (
	XRequestID     = "X-Request-ID"
	XCorrelationID = "X-Correlation-ID"
	XClientID      = "X-Client-ID"
)

type HttpAuditStore interface {
	Upsert(ctx context.Context, input audit.DataAudit) error
}

type HttpOnCallService struct {
	store         HttpAuditStore
	auditURL      string
	client        *http.Client
	memEventStore map[string]audit.RequestAudit
	mu            mu.MutexByKey
}

func NewHttpOnCallService(store HttpAuditStore) *HttpOnCallService {
	return &HttpOnCallService{
		store:         store,
		memEventStore: make(map[string]audit.RequestAudit),
		mu:            make(mu.MutexByKey),
	}
}

func NewClusterOnCallService(auditURL string) *HttpOnCallService {
	return &HttpOnCallService{
		auditURL:      strings.TrimRight(auditURL, "/"),
		client:        &http.Client{Timeout: 6 * time.Second},
		memEventStore: make(map[string]audit.RequestAudit),
		mu:            make(mu.MutexByKey),
	}
}

func (h *HttpOnCallService) EnqueueRequest(ctx context.Context, input audit.RequestAudit) error {
	clientID, err := getValue(input.Headers, XClientID)
	if err != nil {
		clientID = "unknown"
	}

	ctx = ctxkey.SetClientID(ctx, clientID)

	mu := h.mu.GetOrCreate(clientID)
	mu.Lock()
	defer mu.Unlock()

	requestID, _ := getValue(input.Headers, XRequestID)
	ctx = ctxkey.SetRequestID(ctx, requestID)

	correlationID, err := getValue(input.Headers, XCorrelationID)
	if err != nil {
		correlationID = "unknown"
	}

	ctx = ctxkey.SetCorrelationID(ctx, correlationID)

	input.Headers = sanitizeHeaders(input.Headers)
	input.Query = sanitizeQueryParams(input.Query)
	h.memEventStore[requestID] = input

	if h.auditURL == "" {
		return nil
	}

	return h.postAudit(ctx, audit.DataAudit{
		Metadata: audit.MetadataAudit{
			Key:           clientID,
			EventName:     "http_request",
			RequestID:     requestID,
			CorrelationID: correlationID,
			EventAt:       clock.Now(),
		},
		Data: map[string]any{
			"method":  input.Method,
			"path":    input.Path,
			"query":   input.Query,
			"headers": input.Headers,
			"body":    input.Body,
		},
	})
}

func (h *HttpOnCallService) EnqueueResponse(ctx context.Context, input audit.ResponseAudit) error {
	clientID, err := getValue(input.RequestHeaders, XClientID)
	if err != nil {
		clientID = "unknown"
	}

	mu := h.mu.GetOrCreate(clientID)
	mu.Lock()
	defer mu.Unlock()

	requestID, _ := getValue(input.RequestHeaders, XRequestID)
	request, ok := h.memEventStore[requestID]
	if !ok {
		return fmt.Errorf("request not found for requestID: %s", requestID)
	}

	correlationID, err := getValue(input.RequestHeaders, XCorrelationID)
	if err != nil {
		correlationID = "unknown"
	}

	event := audit.DataAudit{
		Metadata: audit.MetadataAudit{
			Key:           clientID,
			EventName:     "http_response",
			RequestID:     requestID,
			CorrelationID: correlationID,
			EventAt:       clock.Now(),
		},
		Data: map[string]any{
			"status_code": input.StatusCode,
			"headers":     input.Headers,
			"body":        input.Body,
		},
	}

	if h.auditURL == "" {
		if err := h.store.Upsert(ctx, audit.DataAudit{
			Metadata: audit.MetadataAudit{
				Key:           clientID,
				EventName:     "http_audit",
				RequestID:     requestID,
				CorrelationID: correlationID,
			},
			Data: audit.HttpAudit{
				Request:  request,
				Response: input,
			},
		}); err != nil {
			return fmt.Errorf("failed to save data: %w", err)
		}
		delete(h.memEventStore, requestID)
		return nil
	}

	if err := h.postAudit(ctx, event); err != nil {
		return err
	}
	delete(h.memEventStore, requestID)
	return nil
}

func (h *HttpOnCallService) postAudit(ctx context.Context, event audit.DataAudit) error {
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.auditURL+"/audit", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(XRequestID, event.Metadata.RequestID)
	req.Header.Set(XCorrelationID, event.Metadata.CorrelationID)

	resp, err := h.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated {
		return fmt.Errorf("audit commit failed")
	}
	return nil
}

func getValue(headers map[string][]string, headerKey string) (string, error) {
	for key, values := range headers {
		if strings.EqualFold(key, headerKey) {
			if len(values) > 0 {
				return values[0], nil
			}
		}
	}
	return "", fmt.Errorf("%s header is required", headerKey)
}

func sanitizeHeaders(headers map[string][]string) map[string][]string {
	conf := cfg.GetConfig()
	if conf == nil {
		return headers
	}
	listReplacements := strings.Split(strings.ToLower(conf.AppConfig.ReplacedAudit), ",")

	for key, value := range headers {
		if slices.Contains(listReplacements, strings.ToLower(key)) {
			headers[key] = []string{strings.Repeat("*", len(value[0]))}
		}
	}
	return headers
}

func sanitizeQueryParams(queryParams string) string {
	conf := cfg.GetConfig()
	if conf == nil {
		return queryParams
	}
	listReplacements := strings.Split(strings.ToLower(conf.AppConfig.ReplacedAudit), ",")

	values, err := url.ParseQuery(queryParams)
	if err != nil {
		log.Printf("failed to parse query params: %v", err)
		return ""
	}

	for key, value := range values {
		if slices.Contains(listReplacements, strings.ToLower(key)) && len(value) > 0 {
			values.Set(key, strings.Repeat("*", len(value[0])))
		}
	}
	return values.Encode()
}
