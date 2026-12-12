// Package canvas 的 eventsync 只读适配器：把既有命令事件链通过
// eventsync.Log 门面表达出来。业务写核（canvas_command_projection.go /
// commands/action.go / UpsertCanvasProject）与公共读面路由完全不动；
// 本文件只新增“读面映射”，不造第二张事件表、不引入新的 ack 状态。
//
// 依赖方向：canvas(business_domain) -> repository + eventsync(capability)；
// eventsync 根包保持纯契约，绝不反向依赖本文件或 repository。
package canvas

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/eventbus/contract"
	"yingce/backend/internal/eventsync"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const (
	// canvasEventSyncScope 与 ScopeKeyForCanvas 一起把门面的 namespace/scope/subject
	// 约定固定为 ownerID/canvas/canvasID；Epoch 由调用方按需显式给出。
	canvasEventSyncScope = "canvas"
	// canvasEventSyncType 是门面不透明的事件分类标签，不参与业务判定。
	canvasEventSyncType = "canvas.command"
	// 与 commands 域公共读面一致：未指定页大小走 200，上限也是 200。
	canvasEventSyncDefaultLimit = 200
	canvasEventSyncMaxLimit     = 200
)

var (
	// ErrCanvasEventSnapshotUnsupported 明确告知调用方本读面没有 snapshot 能力：
	// 门面刻意不解释 payload，快照冷启动仍由 canvas 域自己的检查点/基线协议负责。
	ErrCanvasEventSnapshotUnsupported = errors.New("eventsync/canvas: snapshot is not exposed by the command event read face")
	// ErrCanvasEventDeleted 对齐公共读面的 entity_deleted：墓碑过渡态不自证水位。
	ErrCanvasEventDeleted = errors.New("eventsync/canvas: canvas is deleted")
	// ErrCanvasEventScope 表示 ScopeKey 不是本适配器约定的编码，拒绝跨画布误读。
	ErrCanvasEventScope = errors.New("eventsync/canvas: invalid scope key")
	// ErrCanvasEventEpochRequired 对齐公共读面的 canvas_events_epoch_required：
	// after>0 的续传必须能确定当前文档世代，不能跨世代比较游标。SeqKey 与
	// ReadQuery.Epoch 都为空时拒绝读取，绝不退化为"不校验世代"。
	ErrCanvasEventEpochRequired = errors.New("eventsync/canvas: epoch is required when resuming from a cursor")
)

// CanvasEventSyncLog 实现 eventsync.Log，绑定仓库实例但不绑定具体画布：
// 每次调用从 ScopeKey 解出 ownerID/canvasID，保证隔离边界与门面一致。
type CanvasEventSyncLog struct {
	repo *repository.Repository
}

var _ eventsync.Log = (*CanvasEventSyncLog)(nil)

// NewCanvasEventSyncLog 构造 canvas 事件链的只读门面适配器。
func NewCanvasEventSyncLog(repo *repository.Repository) *CanvasEventSyncLog {
	return &CanvasEventSyncLog{repo: repo}
}

// ScopeKeyForCanvas 生成适配器约定的隔离键。namespace=ownerID，scope=canvas，
// subject=canvasID；epoch 可为空（Head 不需要世代，ReadAfter 另有 Epoch 参数）。
func ScopeKeyForCanvas(ownerID, canvasID, epoch string) eventsync.ScopeKey {
	return eventsync.ScopeKeyFor(ownerID, canvasEventSyncScope, canvasID, epoch)
}

// decodeCanvasScope 解析 eventsync.ScopeKeyFor 的 length-prefixed 四段编码
// （contract.Scope.Key 的写法）。字段内可含分隔符也不碰撞；只有本域约定的
// scope=canvas 才被接受，避免任意 key 越界读别的业务域。
func decodeCanvasScope(key eventsync.ScopeKey) (ownerID, canvasID, epoch string, err error) {
	raw := string(key)
	fields := make([]string, 0, 4)
	for len(raw) > 0 && len(fields) < 4 {
		lengthText, rest, found := strings.Cut(raw, ":")
		if !found {
			return "", "", "", ErrCanvasEventScope
		}
		length, convErr := strconv.Atoi(lengthText)
		if convErr != nil || length < 0 || len(rest) < length+1 || rest[length] != '|' {
			return "", "", "", ErrCanvasEventScope
		}
		fields = append(fields, rest[:length])
		raw = rest[length+1:]
	}
	if len(fields) != 4 || raw != "" || fields[0] == "" || fields[1] != canvasEventSyncScope || fields[2] == "" {
		return "", "", "", ErrCanvasEventScope
	}
	return fields[0], fields[2], fields[3], nil
}

// canvasCursorSeq 取门面 cursor 的 seq 段；非法 cursor 归零，与 S1 的
// NormalizeCursor/HasGap 语义一致（seq 优先，revision 只做次级比较）。
func canvasCursorSeq(cursor eventsync.Cursor) int64 {
	raw := string(cursor)
	if raw == "" {
		return 0
	}
	seqText, _, _ := strings.Cut(raw, ":")
	seq, err := strconv.ParseInt(seqText, 10, 64)
	if err != nil || seq < 0 {
		return 0
	}
	return seq
}

func canvasEventSyncLimit(limit int) int {
	if limit <= 0 {
		return canvasEventSyncDefaultLimit
	}
	if limit > canvasEventSyncMaxLimit {
		return canvasEventSyncMaxLimit
	}
	return limit
}

// ReadAfter 在单一 CommandTransaction 内取权威水位 + 可追溯下界 + 事件页，
// 保证三者同一视图。gap/epochMismatch 时不返回半页投影，只给出 reset 信号。
//
// 世代硬规则：after>0 时世代必须可确定——取 ReadQuery.Epoch，缺省回退
// ScopeKey 的 epoch 段；两者都空则返回 ErrCanvasEventEpochRequired，
// 与公共读面 validateCanvasEventQuery 的判定逐条一致。
func (l *CanvasEventSyncLog) ReadAfter(ctx context.Context, q eventsync.ReadQuery) (eventsync.Page, error) {
	ownerID, canvasID, keyEpoch, err := decodeCanvasScope(q.Key)
	if err != nil {
		return eventsync.Page{}, err
	}
	after := canvasCursorSeq(q.After)
	epoch := q.Epoch
	if epoch == "" {
		epoch = keyEpoch
	}
	// 与公共读面同源：续传不得在世代未知时进行（after==0 的冷启动不要求世代）。
	if after > 0 && epoch == "" {
		return eventsync.Page{}, ErrCanvasEventEpochRequired
	}
	limit := canvasEventSyncLimit(q.Limit)

	out := eventsync.Page{Events: []eventsync.Envelope{}, NextCursor: ""}
	err = l.repo.CommandTransaction(ctx, func(tx *repository.Repository) error {
		watermark, err := tx.CanvasEventsWatermark(ownerID, canvasID)
		if err != nil {
			return err
		}
		if watermark.Deleted {
			return ErrCanvasEventDeleted
		}
		earliest, err := canvasEarliestSeq(tx, ownerID, canvasID)
		if err != nil {
			return err
		}
		// 四要素齐全：canvasId 由 ScopeKey 承载，Revision 取 canvas_projects
		// 权威行（与公共读面 events_public.go 同源）。
		authority := eventsync.Watermark{
			ScopeKey:    string(q.Key),
			HeadSeq:     watermark.EventSeq,
			Revision:    watermark.Canvas.Revision,
			EarliestSeq: earliest,
			ClaimedSeq:  after,
			Epoch:       watermark.Epoch,
		}
		out.Watermark = authority

		// epoch 只做等值比较；不一致时按公共读面语义不给事件、不给续传游标。
		if epoch != "" && epoch != watermark.Epoch {
			out.CatchUp = eventsync.CatchUpEpochMismatch
			return nil
		}

		rows, err := tx.CommandEvents(ownerID, canvasID, after, limit)
		if err != nil {
			return err
		}
		// missingOrStale 判定与 commands.canvasEventCatchUpState 共用同一份规则
		// （eventsync.PageHasGap）：零行但权威水位已越过游标，或本页首行与游标
		// 之间缺行，都必须 reset，绝不返回半页投影。
		firstRowSeq := int64(0)
		if len(rows) > 0 {
			firstRowSeq = rows[0].Sequence
		}
		if eventsync.PageHasGap(after, watermark.EventSeq, len(rows), firstRowSeq) {
			authority.Gap = true
			out.Watermark = authority
			out.CatchUp = eventsync.CatchUpMissingOrStale
			return nil
		}
		out.CatchUp = eventsync.CatchUpContiguous

		for i := range rows {
			envelope, err := canvasEventEnvelope(ownerID, canvasID, &rows[i])
			if err != nil {
				return err
			}
			out.Events = append(out.Events, envelope)
		}
		if len(rows) > 0 && rows[len(rows)-1].Sequence < watermark.EventSeq {
			out.HasMore = true
			out.NextCursor = eventsync.Cursor(strconv.FormatInt(rows[len(rows)-1].Sequence, 10))
		}
		return nil
	})
	return out, err
}

// Head 只返回权威水位，不读取事件页。Head 没有 cursor，Gap 只报告
// “有水位却无任何可追溯事件行”这种链不一致态，交消费端走 snapshot reset。
func (l *CanvasEventSyncLog) Head(ctx context.Context, key eventsync.ScopeKey) (eventsync.Watermark, error) {
	ownerID, canvasID, _, err := decodeCanvasScope(key)
	if err != nil {
		return eventsync.Watermark{}, err
	}
	var out eventsync.Watermark
	err = l.repo.CommandTransaction(ctx, func(tx *repository.Repository) error {
		watermark, err := tx.CanvasEventsWatermark(ownerID, canvasID)
		if err != nil {
			return err
		}
		if watermark.Deleted {
			return ErrCanvasEventDeleted
		}
		earliest, err := canvasEarliestSeq(tx, ownerID, canvasID)
		if err != nil {
			return err
		}
		out = eventsync.Watermark{
			ScopeKey:    string(key),
			HeadSeq:     watermark.EventSeq,
			Revision:    watermark.Canvas.Revision,
			EarliestSeq: earliest,
			ClaimedSeq:  0,
			Epoch:       watermark.Epoch,
			Gap:         watermark.EventSeq > 0 && earliest == 0,
		}
		return nil
	})
	return out, err
}

// Snapshot 本读面没有对应既有能力（快照冷启动由 canvas 域的检查点/基线
// 协议负责），按约定给出明确 not-supported 错误，不强行拼装。
func (l *CanvasEventSyncLog) Snapshot(_ context.Context, _ eventsync.SnapshotQuery) (eventsync.Snapshot, error) {
	return eventsync.Snapshot{}, ErrCanvasEventSnapshotUnsupported
}

// canvasEarliestSeq 读取当前可追溯下界（首行 sequence）。现状无事件清理，
// 首行即全链下界；零行时返回 0，S1 的 HasGap 会把它当作“无已知下界”，
// 不凭空制造 gap，真正的异常由权威水位与事件行的组合判定负责。
func canvasEarliestSeq(tx *repository.Repository, ownerID, canvasID string) (int64, error) {
	rows, err := tx.CommandEvents(ownerID, canvasID, 0, 1)
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}
	return rows[0].Sequence, nil
}

// canvasEventEnvelope 把存储事件行投影为门面的不透明 Envelope。Payload 使用
// commands.NewCanvasEvent 的公共白名单（排除 inverse/clientId/actorId/
// entityVersions 等写面字段），避免绕过公共读面的字段卫生合同。
func canvasEventEnvelope(ownerID, canvasID string, row *model.CanvasCommandEvent) (eventsync.Envelope, error) {
	var receipt commands.Receipt
	if err := json.Unmarshal([]byte(row.EventJSON), &receipt); err != nil {
		return eventsync.Envelope{}, err
	}
	event := commands.NewCanvasEvent(
		commands.NewEventWatermark(row.Epoch, receipt.Revision, row.Sequence),
		row.OperationID,
		receipt.ActorKind,
		receipt.Changes,
		row.CreatedAt,
	)
	payload, err := json.Marshal(event)
	if err != nil {
		return eventsync.Envelope{}, err
	}
	return eventsync.Envelope{
		ID:   row.OperationID,
		Type: canvasEventSyncType,
		Scope: contract.Scope{
			User:   ownerID,
			Domain: canvasEventSyncScope,
			ID:     canvasID,
			Epoch:  row.Epoch,
		},
		Seq:      row.Sequence,
		Revision: receipt.Revision,
		Payload:  payload,
	}, nil
}
