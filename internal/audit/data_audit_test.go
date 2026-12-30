package audit

import "testing"

func TestMetadataAuditValidate(t *testing.T) {
	valid := MetadataAudit{
		Key:           "user:123",
		EventName:     "user.created",
		RequestID:     "req-123",
		CorrelationID: "corr-456",
	}

	tests := []struct {
		name    string
		mutate  func(*MetadataAudit)
		wantErr string
	}{
		{name: "valid metadata", mutate: func(*MetadataAudit) {}},
		{name: "missing key", mutate: func(m *MetadataAudit) { m.Key = "" }, wantErr: "field key is required"},
		{name: "missing event_name", mutate: func(m *MetadataAudit) { m.EventName = "" }, wantErr: "field event_name is required"},
		{name: "missing request_id", mutate: func(m *MetadataAudit) { m.RequestID = "" }, wantErr: "field request_id is required"},
		{name: "missing correlation_id", mutate: func(m *MetadataAudit) { m.CorrelationID = "" }, wantErr: "field correlation_id is required"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := valid
			tt.mutate(&got)
			err := got.Validate()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			if err == nil || err.Error() != tt.wantErr {
				t.Fatalf("Validate() = %v, want %q", err, tt.wantErr)
			}
		})
	}
}
