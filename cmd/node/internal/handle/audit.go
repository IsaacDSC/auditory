package handle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/IsaacDSC/auditory/internal/audit"
	"github.com/IsaacDSC/auditory/internal/cluster"
)

const maxBulk = 100

//go:generate mockgen -source=audit.go -destination=mocks/mock_audit.go -package=mocks

type Appender interface {
	Append(ctx context.Context, entries []audit.DataAudit) (uint64, uint64, error)
	Publish(ctx context.Context) (cluster.PublishResult, error)
}

func AuditStore(appender Appender) (string, func(http.ResponseWriter, *http.Request)) {
	return "POST /audit", func(w http.ResponseWriter, r *http.Request) {
		var input audit.DataAudit
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		fillHeaders(&input, r)
		if err := input.Metadata.Validate(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		first, _, err := appender.Append(r.Context(), []audit.DataAudit{input})
		if err != nil {
			writeAppendError(w, err)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, "{\"index\":%d}\n", first)
	}
}

func AuditBulk(appender Appender) (string, func(http.ResponseWriter, *http.Request)) {
	return "POST /audit/bulk", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Events []audit.DataAudit `json:"events"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if len(input.Events) == 0 {
			http.Error(w, "events is required", http.StatusBadRequest)
			return
		}
		if len(input.Events) > maxBulk {
			http.Error(w, "events exceeds 100", http.StatusBadRequest)
			return
		}
		for i := range input.Events {
			fillMissingHeaders(&input.Events[i], r)
			if err := input.Events[i].Metadata.Validate(); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
		}
		first, last, err := appender.Append(r.Context(), input.Events)
		if err != nil {
			writeAppendError(w, err)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, "{\"first_index\":%d,\"last_index\":%d}\n", first, last)
	}
}

func Health() (string, func(http.ResponseWriter, *http.Request)) {
	return "GET /ping", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("pong"))
	}
}

func ManualPublish(appender Appender) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		result, err := appender.Publish(r.Context())
		if err != nil {
			if errors.Is(err, cluster.ErrLeaderUnavailable) {
				http.Error(w, "leader unavailable", http.StatusServiceUnavailable)
				return
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if !result.Published {
			_, _ = w.Write([]byte("{\"published\":false}\n"))
			return
		}
		_, _ = fmt.Fprintf(w, "{\"published\":true,\"first_index\":%d,\"last_index\":%d,\"object\":%q}\n", result.FirstIndex, result.LastIndex, result.Object)
	}
}

func ManualBackup(appender Appender) (string, func(http.ResponseWriter, *http.Request)) {
	return "POST /manual-backup", ManualPublish(appender)
}

func ManualStore(appender Appender) (string, func(http.ResponseWriter, *http.Request)) {
	return "POST /manual-store", ManualPublish(appender)
}

func fillHeaders(input *audit.DataAudit, r *http.Request) {
	if requestID := r.Header.Get("X-Request-ID"); requestID != "" {
		input.Metadata.RequestID = requestID
	}
	if correlationID := r.Header.Get("X-Correlation-ID"); correlationID != "" {
		input.Metadata.CorrelationID = correlationID
	}
}

func fillMissingHeaders(input *audit.DataAudit, r *http.Request) {
	if input.Metadata.RequestID == "" {
		input.Metadata.RequestID = r.Header.Get("X-Request-ID")
	}
	if input.Metadata.CorrelationID == "" {
		input.Metadata.CorrelationID = r.Header.Get("X-Correlation-ID")
	}
}

func writeAppendError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, cluster.ErrCommitUnavailable):
		http.Error(w, "commit unavailable", http.StatusConflict)
	case errors.Is(err, cluster.ErrLeaderUnavailable):
		http.Error(w, "leader unavailable", http.StatusServiceUnavailable)
	default:
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
