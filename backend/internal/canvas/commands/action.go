package commands

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"yingce/backend/internal/canvas/fieldsource"
)

// ActionKind 是提交意图的分类。操作本身仍由 Operation.Type 承载，这里只描述
// 一次提交的整体动作，不另造操作枚举。
type ActionKind string

const (
	ActionKindCreate   ActionKind = "create"
	ActionKindPatch    ActionKind = "patch"
	ActionKindSetField ActionKind = "set_field"
	ActionKindRemove   ActionKind = "remove"
	ActionKindOrder    ActionKind = "order"
	ActionKindUndo     ActionKind = "undo"
	ActionKindAgent    ActionKind = "agent"
	ActionKindEvent    ActionKind = "event"
)

func (k ActionKind) valid() bool {
	switch k {
	case ActionKindCreate, ActionKindPatch, ActionKindSetField, ActionKindRemove,
		ActionKindOrder, ActionKindUndo, ActionKindAgent, ActionKindEvent:
		return true
	default:
		return false
	}
}

// Action 是统一动作语义层的一等公民。ID 是幂等键（MutationID/OperationID），
// 重试不得换键；Ops 直接复用 commands.Operation，避免第二套操作协议。
// CanvasID/DocumentEpoch/ClientID 是 CAS 与事件投递所需的最小上下文字段。
type Action struct {
	ID                     string           `json:"id"`
	Kind                   ActionKind       `json:"kind"`
	Actor                  string           `json:"actor,omitempty"`
	CanvasID               string           `json:"canvasId,omitempty"`
	DocumentEpoch          string           `json:"documentEpoch,omitempty"`
	ClientID               string           `json:"clientId,omitempty"`
	BaseRevision           int64            `json:"baseRevision,omitempty"`
	ExpectedEntityVersions map[string]int64 `json:"expectedEntityVersions,omitempty"`
	Ops                    []Operation      `json:"ops,omitempty"`
	InteractionOnly        bool             `json:"interactionOnly,omitempty"`
}

// FieldRowMutation 描述一条字段行级写入意图。P1 不建新真相表：这些行只是内存
// 副作用描述，真实 S1 行仍由唯一写核 Service.persist 经 PlanResult 产生。
// Source 保留原 Operation，便于 P2 对账，确保转译不丢操作字段。
type FieldRowMutation struct {
	EntityKey      string    `json:"entityKey"`
	Path           string    `json:"path,omitempty"`
	ValueJSON      string    `json:"valueJson,omitempty"`
	Deleted        bool      `json:"deleted,omitempty"`
	CommitRevision int64     `json:"commitRevision,omitempty"`
	OperationID    string    `json:"operationId,omitempty"`
	Source         Operation `json:"source,omitempty"`
}

// ActionEvent 是 append-only action 日志的语义 DTO。P2 落 CanvasCommandEvent
// 时 ActionJSON 与 ReceiptJSON（EventJSON）同行同事务；P1 不碰 schema。
type ActionEvent struct {
	CanvasID    string    `json:"canvasId,omitempty"`
	Sequence    int64     `json:"sequence,omitempty"`
	OwnerID     string    `json:"ownerId,omitempty"`
	Epoch       string    `json:"epoch,omitempty"`
	OperationID string    `json:"operationId,omitempty"`
	EventJSON   string    `json:"eventJson,omitempty"`
	ActionJSON  string    `json:"actionJson,omitempty"`
	ReceiptJSON string    `json:"receiptJson,omitempty"`
	CreatedAt   time.Time `json:"createdAt,omitempty"`
}

// ChangeNotification 与 repository.CanvasChange 同形，但刻意不 import
// repository：P2 适配器把它映射回既有 canvasChangeNotifier 投递，D1 不新增 route。
type ChangeNotification struct {
	UserID        string `json:"userId,omitempty"`
	CanvasID      string `json:"canvasId,omitempty"`
	Revision      int64  `json:"revision,omitempty"`
	Actor         string `json:"actor,omitempty"`
	Surface       string `json:"surface,omitempty"`
	OperationID   string `json:"operationId,omitempty"`
	DocumentEpoch string `json:"documentEpoch,omitempty"`
	EventSeq      int64  `json:"eventSeq,omitempty"`
	ChangesJSON   string `json:"changesJson,omitempty"`
}

// EffectSet 是 Apply 的全部副作用集合。Project 只消费它，不访问数据库。
type EffectSet struct {
	FieldRows       []FieldRowMutation  `json:"fieldRows,omitempty"`
	VersionBump     map[string]int64    `json:"versionBump,omitempty"`
	Event           *ActionEvent        `json:"event,omitempty"`
	Receipt         Receipt             `json:"receipt,omitempty"`
	SnapshotRef     *int64              `json:"snapshotRef,omitempty"`
	Notification    *ChangeNotification `json:"notification,omitempty"`
	InteractionOnly bool                `json:"interactionOnly,omitempty"`
}

// Apply 只产 effect：校验动作、做纯函数 CAS 断言、把带 Patch 的操作转成字段行
// 意图，并生成携带 ActionJSON 的事件与回执骨架。它不写库、不改 baseline、不建
// 新真相表；实体级差异仍交给 Plan/Service.persist。
func Apply(a Action, baseline Document) (EffectSet, error) {
	if err := validateAction(a); err != nil {
		return EffectSet{}, err
	}
	receipt := Receipt{
		Protocol: ProtocolVersion, CanvasWatermark: NewCanvasWatermark(a.CanvasID, a.DocumentEpoch, 0, 0),
		OperationID: a.ID, ClientID: a.ClientID, ActorID: a.Actor,
	}
	if a.InteractionOnly {
		return EffectSet{Receipt: receipt, InteractionOnly: true}, nil
	}
	revision, versions := baselineCAS(baseline)
	if err := AssertActionCAS(a, revision, versions); err != nil {
		return EffectSet{}, err
	}
	rows, err := translateActionOps(a)
	if err != nil {
		return EffectSet{}, err
	}
	actionJSON, err := canonical(a)
	if err != nil {
		return EffectSet{}, err
	}
	receipt.CanvasWatermark = NewCanvasWatermark(receipt.CanvasID, receipt.DocumentEpoch, a.BaseRevision+1, receipt.EventSeq)
	receiptJSON, err := canonical(receipt)
	if err != nil {
		return EffectSet{}, err
	}
	versionBump := make(map[string]int64, len(rows))
	for _, row := range rows {
		versionBump[row.EntityKey] = receipt.Revision
	}
	event := &ActionEvent{
		CanvasID: a.CanvasID, Epoch: a.DocumentEpoch, OperationID: a.ID,
		EventJSON: receiptJSON, ReceiptJSON: receiptJSON, ActionJSON: actionJSON,
	}
	notification := &ChangeNotification{
		CanvasID: a.CanvasID, Revision: receipt.Revision, Actor: a.Actor,
		OperationID: a.ID, DocumentEpoch: a.DocumentEpoch,
	}
	return EffectSet{
		FieldRows: rows, VersionBump: versionBump, Event: event,
		Receipt: receipt, Notification: notification,
	}, nil
}

func validateAction(a Action) error {
	if a.ID == "" || len(a.ID) > 128 {
		return BadAuthRequest("动作幂等键长度无效")
	}
	if !a.Kind.valid() {
		return BadAuthRequest("动作类型无效")
	}
	if a.InteractionOnly {
		return nil
	}
	if len(a.Ops) < 1 || len(a.Ops) > 100 {
		return BadAuthRequest("每条动作需要 1 至 100 项操作")
	}
	if a.BaseRevision < 0 {
		return BadAuthRequest("动作基线版本无效")
	}
	return nil
}

// translateActionOps 只转译 Patch 型字段写入：带 Patch 的操作按字段展开为
// 字段行意图，其余操作（增删、连线、重排等）留给 Plan 计算真实 ChangeSet。
// 后缀为 map 迭代提供稳定顺序，保证相同 Action 产出相同 EffectSet。
func translateActionOps(a Action) ([]FieldRowMutation, error) {
	rows := make([]FieldRowMutation, 0)
	for _, op := range a.Ops {
		if len(op.Patch) == 0 {
			continue
		}
		keys := make([]string, 0, len(op.Patch))
		for key := range op.Patch {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		entityKey := actionEntityKey(op)
		for _, key := range keys {
			encoded, err := json.Marshal(op.Patch[key])
			if err != nil {
				return nil, err
			}
			rows = append(rows, FieldRowMutation{
				EntityKey: entityKey, Path: fieldsource.EncodePathSegment(key),
				ValueJSON: string(encoded), CommitRevision: a.BaseRevision + 1,
				OperationID: a.ID, Source: op,
			})
		}
	}
	return rows, nil
}

func actionEntityKey(op Operation) string {
	switch op.Type {
	case "rename_canvas", "delete_canvas", "edit_canvas_settings", "migrate_references":
		return "project:"
	case "reorder_nodes":
		return fieldsource.NodeOrderEntityKey
	case "reorder_connections":
		return fieldsource.ConnectionOrderEntityKey
	case "connect_nodes", "delete_connection", "update_connection":
		if op.ID != "" {
			return fieldsource.ConnectionEntityPrefix + op.ID
		}
	}
	if op.ID != "" {
		return fieldsource.NodeEntityPrefix + op.ID
	}
	return "project:"
}

// baselineCAS 只在 baseline 显式携带控制字段时做断言。AssembleDocument 的普通
// 文档没有这些键；P2 适配器注入 revision/entityVersions 后即可启用纯 CAS。
func baselineCAS(baseline Document) (int64, map[string]int64) {
	revision := controlRevision(baseline["revision"])
	versions := make(map[string]int64)
	switch raw := baseline["entityVersions"].(type) {
	case map[string]int64:
		for key, value := range raw {
			versions[key] = value
		}
	case map[string]any:
		for key, value := range raw {
			versions[key] = controlRevision(value)
		}
	}
	return revision, versions
}

func controlRevision(value any) int64 {
	switch typed := value.(type) {
	case int64:
		return typed
	case int:
		return int64(typed)
	case float64:
		return int64(typed)
	case json.Number:
		n, _ := typed.Int64()
		return n
	default:
		return 0
	}
}

// Project 是纯投影：相同输入产出相同输出，且不修改 baseline。失败时返回原
// baseline（只读引用），由 ProjectStrict 暴露错误供历史重放使用。
func Project(b Document, e EffectSet) Document {
	next, err := ProjectStrict(b, e)
	if err != nil {
		return b
	}
	return next
}

// effectEntityID 从 entityKey 提取实体 ID，供 ProjectStrict 的字段行落点使用。
func effectEntityID(entityKey string) (string, string, error) {
	switch {
	case entityKey == "project:":
		return "project", "", nil
	case entityKey == fieldsource.NodeOrderEntityKey:
		return "order", "nodes", nil
	case entityKey == fieldsource.ConnectionOrderEntityKey:
		return "order", "connections", nil
	case strings.HasPrefix(entityKey, fieldsource.NodeEntityPrefix):
		return "node", strings.TrimPrefix(entityKey, fieldsource.NodeEntityPrefix), nil
	case strings.HasPrefix(entityKey, fieldsource.ConnectionEntityPrefix):
		return "connection", strings.TrimPrefix(entityKey, fieldsource.ConnectionEntityPrefix), nil
	default:
		return "", "", fmt.Errorf("unsupported effect entity key %q", entityKey)
	}
}
