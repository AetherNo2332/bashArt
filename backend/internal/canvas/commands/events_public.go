package commands

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// 画布命令事件公共读面（PR189 D1）。合同与端点语义见
// docs/design/canvas-command-events-public-read.md §3/§5：单事务一致读
// （authorize("canvas.read") + CommandTransaction，沿用 ReadEvents/ReadSnapshot
// 的加锁模式，不做性能优化——那是 D5），权威水位+事件页+追赶分类+reset
// 合并在一个响应里；公共 DTO 是独立白名单投影，内部 Receipt/Snapshot 不出域包。

const (
	canvasEventsDefaultLimit = 200
	canvasEventsMaxLimit     = 200
)

// CanvasEventCatchUpState 是追赶分类（设计 §3.5 裁决 D1-5，话术固定勿合并）。
type CanvasEventCatchUpState string

const (
	// CanvasEventCatchUpContiguous 表示本页自请求游标无缝延续。
	CanvasEventCatchUpContiguous CanvasEventCatchUpState = "contiguous"
	// CanvasEventCatchUpEpochMismatch 表示确认世代与权威世代不一致，不续传。
	CanvasEventCatchUpEpochMismatch CanvasEventCatchUpState = "epochMismatch"
	// CanvasEventCatchUpMissingOrStale 表示记录缺失或超窗，只能 reset。
	// 现状零清理下恒不可达；判定路径按设计 D1-4 保留。
	CanvasEventCatchUpMissingOrStale CanvasEventCatchUpState = "missingOrStale"
	// CanvasEventCatchUpResetRequired 表示需快照重置。「变更过大」阈值未量化，
	// D1 只保留枚举位、不实现触发（设计 §3.5）。
	CanvasEventCatchUpResetRequired CanvasEventCatchUpState = "resetRequired"
)

// CanvasEventQuery 是公共读面的查询参数（已经 HTTP 层解析为原子类型）。
type CanvasEventQuery struct {
	// After 是 eventSeq 游标；0 表示自序列起点全量投影。
	After int64
	// Epoch 是客户端确认水位的文档世代；after>0 时必须携带。
	Epoch string
	// Limit 是页大小；0 表示未指定（按默认 200），有效域 1..200。
	Limit int
}

// CanvasEventReset 是公共 reset 参照 DTO（裁决 D1-6 修订）。document 与既有
// GET /canvas-projects/:id 返回的原始文档 JSON 一致；内部 Snapshot 的
// entityVersions/entityGenerations/protocolVersion 等写面字段一律不出现。
type CanvasEventReset struct {
	CanvasID      string          `json:"canvasId"`
	DocumentEpoch string          `json:"documentEpoch"`
	Revision      int64           `json:"revision"`
	EventSeq      int64           `json:"eventSeq"`
	Document      json.RawMessage `json:"document"`
}

// CanvasEvent 是一条命令事件的可见投影（白名单，裁决 D1-7）。
// 明确排除：inverse、clientId、actorId、entityVersions、entityGenerations、
// expectedVersions、protocolVersion（合同 §4-6/§6-9）；actorKind 沿用二值
// 语义（"agent"=Agent 写、空=浏览器/程序投影写，裁决 D1-12）。
type CanvasEvent struct {
	EventSeq      int64             `json:"eventSeq"`
	DocumentEpoch string            `json:"documentEpoch"`
	Revision      int64             `json:"revision"`
	OperationID   string            `json:"operationId"`
	ActorKind     string            `json:"actorKind,omitempty"`
	Changes       ChangeSet         `json:"changes"`
	Reset         *CanvasEventReset `json:"reset,omitempty"`
	OccurredAt    time.Time         `json:"occurredAt"`
}

// CanvasEventPage 是公共读面响应 data：权威水位四要素（★合同 §4-1）+
// 事件页 + 追赶分类 + 可选 reset。nextCursor 不透明（当前编码=十进制 seq
// 字符串，形态允许未来内嵌 epoch）；null=已到权威 eventSeq 水位。
// 零行≠同步完成：客户端必须核对权威 eventSeq 水位。
type CanvasEventPage struct {
	CanvasID      string                  `json:"canvasId"`
	DocumentEpoch string                  `json:"documentEpoch"`
	Revision      int64                   `json:"revision"`
	EventSeq      int64                   `json:"eventSeq"`
	Events        []CanvasEvent           `json:"events"`
	NextCursor    *string                 `json:"nextCursor"`
	CatchUpState  CanvasEventCatchUpState `json:"catchUpState"`
	Reset         *CanvasEventReset       `json:"reset,omitempty"`
}

// ReadCanvasEventPage 提供画布命令事件的公共读面：同一事务内取权威水位、
// 事件页与（需要时）reset 参照，保证分页一致性（合同 §6-3）。参数规则见
// 设计 §3.2：after≥0；limit 1..200 默认 200；after>0 必须携带 epoch。
func (s *Service) ReadCanvasEventPage(ctx context.Context, p identity.Principal, canvasID string, query CanvasEventQuery) (CanvasEventPage, error) {
	limit := query.Limit
	if limit == 0 {
		// 未指定页大小（含显式 0，域层无法也无需区分）→ 默认 200。
		limit = canvasEventsDefaultLimit
	}
	epoch := strings.TrimSpace(query.Epoch)
	if err := validateCanvasEventQuery(query.After, limit, epoch); err != nil {
		return CanvasEventPage{}, err
	}
	out := CanvasEventPage{CanvasID: canvasID, Events: []CanvasEvent{}}
	err := s.repo.CommandTransaction(ctx, func(tx *repository.Repository) error {
		if err := s.authorize(ctx, tx, p, canvasID, "canvas.read"); err != nil {
			return err
		}
		page, err := s.readCanvasEventPage(tx, p, canvasID, query.After, epoch, limit)
		if err != nil {
			return err
		}
		out = page
		return nil
	})
	return out, err
}

func validateCanvasEventQuery(after int64, limit int, epoch string) error {
	if after < 0 {
		return failure("invalid_argument", "事件游标不能为负数")
	}
	if limit < 1 || limit > canvasEventsMaxLimit {
		return failure("invalid_argument", "事件页大小必须在 1 到 200 之间")
	}
	if after > 0 && epoch == "" {
		// 合同 §4-4：不能跨 epoch 比较游标后续传；续传必须确认世代。
		return failure("canvas_events_epoch_required", "游标续传必须携带当前文档世代")
	}
	return nil
}

// readCanvasEventPage 在已授权且持锁的事务内组装一页公共读面响应。
func (s *Service) readCanvasEventPage(tx *repository.Repository, p identity.Principal, canvasID string, after int64, epoch string, limit int) (CanvasEventPage, error) {
	watermark, err := tx.CanvasEventsWatermark(p.OwnerID, canvasID)
	if err != nil {
		if tx.IsMissing(err) {
			return CanvasEventPage{}, failure("entity_deleted", "画布不存在")
		}
		return CanvasEventPage{}, err
	}
	if watermark.Deleted {
		return CanvasEventPage{}, failure("entity_deleted", "画布已删除")
	}
	page := CanvasEventPage{
		CanvasID:      canvasID,
		DocumentEpoch: watermark.Epoch,
		Revision:      watermark.Canvas.Revision,
		EventSeq:      watermark.EventSeq,
		Events:        []CanvasEvent{},
		CatchUpState:  CanvasEventCatchUpContiguous,
	}
	if epoch != "" && epoch != watermark.Epoch {
		// 世代不一致：不续传，直接给权威 reset 参照（设计 §3.5）。
		reset, err := authoritativeCanvasEventReset(tx, watermark)
		if err != nil {
			return CanvasEventPage{}, err
		}
		page.CatchUpState = CanvasEventCatchUpEpochMismatch
		page.Reset = reset
		return page, nil
	}
	rows, err := tx.CommandEvents(p.OwnerID, canvasID, after, limit)
	if err != nil {
		return CanvasEventPage{}, err
	}
	if state := canvasEventCatchUpState(rows, watermark, after); state == CanvasEventCatchUpMissingOrStale {
		// 缺失/超窗：不给半页投影，返回权威 reset 参照（设计 §3.5）。
		reset, err := authoritativeCanvasEventReset(tx, watermark)
		if err != nil {
			return CanvasEventPage{}, err
		}
		page.CatchUpState = state
		page.Reset = reset
		return page, nil
	}
	for i := range rows {
		event, err := publicCanvasEvent(&rows[i])
		if err != nil {
			return CanvasEventPage{}, err
		}
		page.Events = append(page.Events, event)
	}
	if len(rows) > 0 && rows[len(rows)-1].Sequence < watermark.EventSeq {
		// 未达权威水位：nextCursor=本页最后 sequence 的十进制字符串（不透明游标）。
		cursor := strconv.FormatInt(rows[len(rows)-1].Sequence, 10)
		page.NextCursor = &cursor
	}
	return page, nil
}

// canvasEventCatchUpState 对一页事件做追赶分类（设计 §3.5 映射）。
// missingOrStale 判定路径保留但现状恒不可达：命令事件没有任何清理/保留期
// （设计 D1-4），rows[0].Sequence 即当前可追溯下界，水位之前不会缺行。
func canvasEventCatchUpState(rows []model.CanvasCommandEvent, watermark repository.CanvasEventsWatermark, after int64) CanvasEventCatchUpState {
	switch {
	case len(rows) == 0 && watermark.EventSeq > after:
		return CanvasEventCatchUpMissingOrStale
	case len(rows) > 0 && rows[0].Sequence > after+1:
		return CanvasEventCatchUpMissingOrStale
	default:
		return CanvasEventCatchUpContiguous
	}
}

// authoritativeCanvasEventReset 用权威画布状态构建公共 reset 参照；
// document 与 GET /canvas-projects/:id 的原始文档 JSON 同源
// （CanvasDocumentJSON，裁决 D1-6 修订）。
func authoritativeCanvasEventReset(tx *repository.Repository, watermark repository.CanvasEventsWatermark) (*CanvasEventReset, error) {
	document, err := tx.CanvasDocumentJSON(watermark.Canvas)
	if err != nil {
		return nil, err
	}
	return &CanvasEventReset{
		CanvasID:      watermark.Canvas.ID,
		DocumentEpoch: watermark.Epoch,
		Revision:      watermark.Canvas.Revision,
		EventSeq:      watermark.EventSeq,
		Document:      document,
	}, nil
}

// publicCanvasEvent 把一条存储的事件行投影为公共白名单元素（裁决 D1-7）。
// 内部 Receipt 只作中间载体：EventJSON（含 legacy 投影内嵌的
// clientId/actorId/entityVersions/entityGenerations 与内嵌 reset 快照）
// 逐字段重建 DTO，被排除字段与快照写面字段一律剥离、不透传。
func publicCanvasEvent(row *model.CanvasCommandEvent) (CanvasEvent, error) {
	var receipt Receipt
	if err := json.Unmarshal([]byte(row.EventJSON), &receipt); err != nil {
		return CanvasEvent{}, err
	}
	event := CanvasEvent{
		EventSeq:      row.Sequence,
		DocumentEpoch: row.Epoch,
		Revision:      receipt.Revision,
		OperationID:   row.OperationID,
		ActorKind:     receipt.ActorKind,
		Changes:       receipt.Changes,
		OccurredAt:    row.CreatedAt,
	}
	if receipt.Reset != nil {
		document, err := json.Marshal(receipt.Reset.Document)
		if err != nil {
			return CanvasEvent{}, err
		}
		event.Reset = &CanvasEventReset{
			CanvasID:      receipt.Reset.CanvasID,
			DocumentEpoch: receipt.Reset.DocumentEpoch,
			Revision:      receipt.Reset.Revision,
			EventSeq:      receipt.Reset.EventSeq,
			Document:      document,
		}
	}
	return event, nil
}
