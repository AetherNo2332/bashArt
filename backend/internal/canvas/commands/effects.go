package commands

// 冻结代码 · N7（2026-12-10）：本文件的 PersistPort / ChangeDispatchPort /
// ActionToCommand / AssertActionCAS / MergeEffects 属于“后端 git 式多粒度历史重放”
// 的未接线语义层，用户已裁决只记录、不重放。生产写路径只在 document_commit.go
// 把 ActionJSON / EventJSON append-only 落库，不调用 Apply / Project / MergeEffects
// 做任何重放；撤销与前进是前端有界 patch 栈（libtv 模式，默认 50 步、超窗固化），
// 不是后端无界重放。禁止把本文件的端口或函数接进生产写核（service.go /
// document_commit.go）或任何撤销 API；P5 历史快照抽屉的只读回看不在冻结范围。
// 裁决依据：docs/design/canvas-field-native-write-design-2026-12-09.md §7.2、§7.5、
// §8 N7、§11.4；docs/design/canvas-unified-action-behavior-module-design-2026-12-09.md §7 U5。

import (
	"context"
	"sort"
)

// PersistPort 是 P2 落库编排的窄端口。适配器在既有事务里捕获
// Service.persist（service.go 的写核）并转成 PlanResult 后调用本端口；
// 语义层只依赖接口，不 import GORM、repository 具体写句柄或 internal/app。
// P1 不接线、不提供实现，生产调用链保持一字不改。
type PersistPort interface {
	PersistAction(ctx context.Context, cmd Command, plan PlanResult) (Receipt, error)
}

// ChangeDispatchPort 对应 D1 的既有 canvasChangeNotifier；P2 适配器把
// EffectSet.Notification 映射为 repository.CanvasChange 后投递，不新增 route。
type ChangeDispatchPort interface {
	Dispatch(notification ChangeNotification)
}

// ActionToCommand 把 Action 无损转译为既有 Command 协议（wire 形态不变）。
// Ops 逐元素复制，保留所有 Operation 字段与原始类型，不新增操作枚举。
func ActionToCommand(a Action) Command {
	ops := make([]Operation, len(a.Ops))
	copy(ops, a.Ops)
	versions := make(map[string]int64, len(a.ExpectedEntityVersions))
	for key, value := range a.ExpectedEntityVersions {
		versions[key] = value
	}
	return Command{
		Protocol:               ProtocolVersion,
		CanvasID:               a.CanvasID,
		DocumentEpoch:          a.DocumentEpoch,
		OperationID:            a.ID,
		ClientID:               a.ClientID,
		BaseRevision:           a.BaseRevision,
		ExpectedEntityVersions: versions,
		Operations:             ops,
	}
}

// AssertActionCAS 是纯函数版本断言：文档 revision 与实体版本不一致时失败，
// 不访问数据库。零值表示调用方没有提供水位，不参与断言。
func AssertActionCAS(a Action, revision int64, entityVersions map[string]int64) error {
	if a.BaseRevision > 0 && revision > 0 && a.BaseRevision != revision {
		return failure("revision_conflict", "画布已变化，请读取最新版本后重试")
	}
	if len(a.ExpectedEntityVersions) == 0 {
		return nil
	}
	keys := make([]string, 0, len(a.ExpectedEntityVersions))
	for key := range a.ExpectedEntityVersions {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		expected := a.ExpectedEntityVersions[key]
		if expected <= 0 {
			continue
		}
		actual, exists := entityVersions[key]
		if !exists || actual != expected {
			return canvasFieldError(key, "entity_version_conflict", "实体已进入新的生命周期")
		}
	}
	return nil
}

// IsEmpty 判定是否没有任何持久副作用。交互态 Action 只有回执骨架，也算空集。
func (e EffectSet) IsEmpty() bool {
	if len(e.FieldRows) > 0 || len(e.VersionBump) > 0 || e.Event != nil ||
		e.SnapshotRef != nil || e.Notification != nil {
		return false
	}
	changes := e.Receipt.Changes
	return len(changes.Entities) == 0 && len(changes.Fields) == 0 &&
		changes.NodeOrder == nil && changes.ConnectionOrder == nil &&
		len(changes.RecreatedEntities) == 0
}

// MergeEffects 合并不变量一致的 EffectSet（同一幂等键），用于历史重放聚合。
// 输入不被修改；事件与通知只保留非空的一侧，冲突时报错由调用方降级。
func MergeEffects(left, right EffectSet) (EffectSet, error) {
	if left.InteractionOnly != right.InteractionOnly {
		return EffectSet{}, failure("effect_merge_conflict", "交互态与持久态副作用不可合并")
	}
	if left.Event != nil && right.Event != nil && left.Event.OperationID != right.Event.OperationID {
		return EffectSet{}, failure("effect_merge_conflict", "副作用幂等键冲突")
	}
	out := EffectSet{InteractionOnly: left.InteractionOnly}
	out.FieldRows = append(out.FieldRows, left.FieldRows...)
	out.FieldRows = append(out.FieldRows, right.FieldRows...)
	if len(out.FieldRows) == 0 {
		out.FieldRows = nil
	}
	out.VersionBump = make(map[string]int64, len(left.VersionBump)+len(right.VersionBump))
	for key, value := range left.VersionBump {
		out.VersionBump[key] = value
	}
	for key, value := range right.VersionBump {
		if prior, exists := out.VersionBump[key]; exists && prior != value {
			return EffectSet{}, failure("effect_merge_conflict", "实体版本断言冲突")
		}
		out.VersionBump[key] = value
	}
	if len(out.VersionBump) == 0 {
		out.VersionBump = nil
	}
	if left.Event != nil {
		out.Event = left.Event
	}
	if right.Event != nil {
		out.Event = right.Event
	}
	if left.Notification != nil {
		out.Notification = left.Notification
	}
	if right.Notification != nil {
		out.Notification = right.Notification
	}
	if left.SnapshotRef != nil {
		ref := *left.SnapshotRef
		out.SnapshotRef = &ref
	}
	if right.SnapshotRef != nil {
		ref := *right.SnapshotRef
		out.SnapshotRef = &ref
	}
	out.Receipt = left.Receipt
	if right.Receipt.OperationID != "" {
		out.Receipt = right.Receipt
	}
	return out, nil
}
