package repository

import (
	"context"
	"encoding/json"

	"yingce/backend/internal/audit"
	"yingce/backend/internal/model"
)

// 在 AdminAuditEvent 新增 reason/request_id/trace_id 列之前，关联字段暂存进
// metadata 的保留键；schema owner 扩列后，这里的映射应改为直接写列并删除保留键。
const (
	auditMetadataReasonKey    = "audit_reason"
	auditMetadataRequestIDKey = "audit_request_id"
	auditMetadataTraceIDKey   = "audit_trace_id"
)

// WriteAudit 实现 audit.Writer：在调用方传入的 repository（可处于事务中）写一条审计事件。
func (r *Repository) WriteAudit(_ context.Context, record audit.Record) error {
	return r.db.Create(auditEventFromRecord(record)).Error
}

func auditEventFromRecord(record audit.Record) *model.AdminAuditEvent {
	return &model.AdminAuditEvent{
		ID:           record.ID,
		ActorUserID:  record.ActorUserID,
		Action:       record.Action,
		TargetType:   record.TargetType,
		TargetID:     record.TargetID,
		Summary:      record.Summary,
		MetadataJSON: mergeAuditCorrelation(record),
		CreatedAt:    record.CreatedAt,
	}
}

func mergeAuditCorrelation(record audit.Record) string {
	if record.Reason == "" && record.RequestID == "" && record.TraceID == "" {
		return record.MetadataJSON
	}
	values := map[string]any{}
	if record.MetadataJSON != "" {
		if err := json.Unmarshal([]byte(record.MetadataJSON), &values); err != nil {
			values = map[string]any{}
		}
	}
	if record.Reason != "" {
		values[auditMetadataReasonKey] = record.Reason
	}
	if record.RequestID != "" {
		values[auditMetadataRequestIDKey] = record.RequestID
	}
	if record.TraceID != "" {
		values[auditMetadataTraceIDKey] = record.TraceID
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return record.MetadataJSON
	}
	return string(encoded)
}
