// Package audit 定义管理员写操作的 typed 审计事件、动作目录和同事务写入合同。
//
// 审计事件只允许追加，不承载可编辑业务状态。Action/TargetType 用类型化常量
// 约束新代码；迁移期仍允许 Action(raw) 转换，避免一次性重写全部存量调用点。
package audit

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/redact"
)

// Action 是稳定审计动作名；命名沿用 `<domain>.<verb>`。
type Action string

// TargetType 是被操作对象的稳定分类。
type TargetType string

// Reason 是操作结果/原因分类，与 apierr 的 HTTP reason 属于不同命名空间。
type Reason string

const (
	ActionChannelCreate    Action = "channel.create"
	ActionChannelDuplicate Action = "channel.duplicate"
	ActionChannelUpdate    Action = "channel.update"
	ActionChannelDelete    Action = "channel.delete"
	ActionChannelImport    Action = "channel.import"

	ActionProviderTaskQuery Action = "api_log.query_provider_task"
	ActionRecoverVideoURL   Action = "api_log.recover_video_url"
	ActionRecoverTaskMedia  Action = "api_log.recover_task_media"
)

const (
	TargetModelChannel TargetType = "model_channel"
	TargetAPICallLog   TargetType = "api_call_log"
)

const (
	ReasonNone         Reason = ""
	ReasonSucceeded    Reason = "succeeded"
	ReasonFailed       Reason = "failed"
	ReasonSkipped      Reason = "skipped"
	ReasonRequeued     Reason = "requeued"
	ReasonProviderBusy Reason = "provider_processing"
)

// Metadata 是审计元数据的 typed 容器；只允许可公开、可脱敏的标量/切片。
type Metadata map[string]any

// Event 是一次待写入的审计事件。
type Event struct {
	ActorUserID string
	Action      Action
	TargetType  TargetType
	TargetID    string
	Summary     string
	Reason      Reason
	RequestID   string
	TraceID     string
	Metadata    Metadata
	CreatedAt   time.Time
}

// ErrActorRequired 表示缺少真实管理员身份；审计绝不写默认用户。
var ErrActorRequired = errors.New("audit: actor is required")

// ErrActionRequired 表示动作名为空。
var ErrActionRequired = errors.New("audit: action is required")

// NewEvent 构造事件并做最小校验；metadata 通过链式方法补充。
func NewEvent(actorID string, action Action, targetType TargetType, targetID string) Event {
	return Event{
		ActorUserID: strings.TrimSpace(actorID),
		Action:      action,
		TargetType:  targetType,
		TargetID:    strings.TrimSpace(targetID),
		Metadata:    Metadata{},
	}
}

// WithSummary 设置人类可读摘要。
func (e Event) WithSummary(summary string) Event {
	e.Summary = summary
	return e
}

// WithReason 设置结果/原因分类。
func (e Event) WithReason(reason Reason) Event {
	e.Reason = reason
	return e
}

// WithCorrelation 写入请求关联 ID。
func (e Event) WithCorrelation(requestID, traceID string) Event {
	e.RequestID = strings.TrimSpace(requestID)
	e.TraceID = strings.TrimSpace(traceID)
	return e
}

// WithMetadata 合并 typed 元数据；nil 安全。
func (e Event) WithMetadata(values Metadata) Event {
	if e.Metadata == nil {
		e.Metadata = Metadata{}
	}
	for key, value := range values {
		e.Metadata[key] = value
	}
	return e
}

// Validate 校验必填字段；空 actor 或空 action 直接拒绝。
func (e Event) Validate() error {
	if strings.TrimSpace(e.ActorUserID) == "" {
		return ErrActorRequired
	}
	if strings.TrimSpace(string(e.Action)) == "" {
		return ErrActionRequired
	}
	return nil
}

// SafeSummary 返回脱敏并截断后的摘要。
func (e Event) SafeSummary() string {
	return truncateRunes(redact.Text(strings.TrimSpace(e.Summary)), 500)
}

// SafeMetadataJSON 序列化脱敏后的 metadata；空 metadata 返回空串。
func (e Event) SafeMetadataJSON() (string, error) {
	if len(e.Metadata) == 0 {
		return "", nil
	}
	raw, err := json.Marshal(map[string]any(e.Metadata))
	if err != nil {
		return "", err
	}
	redacted := redact.Body("application/json", raw)
	if !json.Valid(redacted) {
		return "", errors.New("audit: metadata is not valid JSON after redaction")
	}
	return string(redacted), nil
}

// Record 是落库形态；repository 只需按字段映射到 model.AdminAuditEvent。
type Record struct {
	ID           string
	ActorUserID  string
	Action       string
	TargetType   string
	TargetID     string
	Summary      string
	Reason       string
	RequestID    string
	TraceID      string
	MetadataJSON string
	CreatedAt    time.Time
}

// Writer 是同事务审计写入端口；实现方必须使用调用方传入的事务。
type Writer interface {
	WriteAudit(ctx context.Context, record Record) error
}

// WithAudit 校验事件并写入调用方事务；校验失败或写入失败都返回错误。
func WithAudit(ctx context.Context, writer Writer, event Event) error {
	if writer == nil {
		return errors.New("audit: writer is required")
	}
	if err := event.Validate(); err != nil {
		return err
	}
	metadata, err := event.SafeMetadataJSON()
	if err != nil {
		return err
	}
	createdAt := event.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now()
	}
	return writer.WriteAudit(ctx, Record{
		ID:           kernel.NewID(),
		ActorUserID:  event.ActorUserID,
		Action:       string(event.Action),
		TargetType:   string(event.TargetType),
		TargetID:     event.TargetID,
		Summary:      event.SafeSummary(),
		Reason:       string(event.Reason),
		RequestID:    event.RequestID,
		TraceID:      event.TraceID,
		MetadataJSON: metadata,
		CreatedAt:    createdAt,
	})
}

// String 便于日志输出，不暴露 metadata。
func (a Action) String() string { return string(a) }

func truncateRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}
