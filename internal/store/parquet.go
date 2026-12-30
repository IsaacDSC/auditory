package store

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"

	"github.com/IsaacDSC/auditory/internal/audit"
	"github.com/parquet-go/parquet-go"
)

type AuditRow struct {
	Index         int64     `parquet:"index"`
	Key           string    `parquet:"key"`
	EventName     string    `parquet:"event_name"`
	RequestID     string    `parquet:"request_id"`
	CorrelationID string    `parquet:"correlation_id"`
	EventAt       time.Time `parquet:"event_at"`
	Data          string    `parquet:"data"`
}

type IndexedAudit struct {
	Index uint64
	Event audit.DataAudit
}

func EncodeParquet(events []IndexedAudit) ([]byte, error) {
	rows := make([]AuditRow, 0, len(events))
	for _, event := range events {
		payload, err := json.Marshal(event.Event.Data)
		if err != nil {
			return nil, fmt.Errorf("marshal parquet data: %w", err)
		}
		rows = append(rows, AuditRow{
			Index:         int64(event.Index),
			Key:           event.Event.Metadata.Key,
			EventName:     event.Event.Metadata.EventName,
			RequestID:     event.Event.Metadata.RequestID,
			CorrelationID: event.Event.Metadata.CorrelationID,
			EventAt:       event.Event.Metadata.EventAt.UTC(),
			Data:          string(payload),
		})
	}

	var buf bytes.Buffer
	if err := parquet.Write(&buf, rows); err != nil {
		return nil, fmt.Errorf("write parquet: %w", err)
	}
	return buf.Bytes(), nil
}

func ParquetKey(first, last uint64) string {
	return fmt.Sprintf("audits/%d-%d.parquet", first, last)
}
