package commands

import (
	"sort"
	"strings"
)

// commitAction 只在 P1 的 Action DTO 上补一个 Surface：Action 本身没有 surface
// 字段，而 U3 要求 append-only 日志能区分 browser/agent 写入面。字段仍由同一个
// canonical 序列化，不引入第二套动作 schema。
type commitAction struct {
	Action
	Surface string `json:"surface,omitempty"`
}

// commitActionIntent 把一次 Browser document commit 的意图收敛为 Action DTO。
// 记录点是聚合去重后的提交时刻：ops 摘要来自 Receipt.Changes，CAS 基线来自
// 提交前文档与 revision；前端交互态（undo 栈/draft/viewport）不入日志。
func commitActionIntent(req DocumentCommitRequest, beforeDoc Document, opID string, baseRevision int64, receipt Receipt) (string, error) {
	surface, actor := normalizeCommitAttribution(req)
	intent := commitAction{
		Action: Action{
			ID:                     opID,
			Kind:                   commitActionKind(beforeDoc, receipt.Changes),
			Actor:                  actor,
			CanvasID:               receipt.CanvasID,
			DocumentEpoch:          receipt.DocumentEpoch,
			ClientID:               req.ClientID,
			BaseRevision:           baseRevision,
			ExpectedEntityVersions: commitExpectedVersions(beforeDoc, baseRevision),
			Ops:                    commitActionOps(beforeDoc, receipt.Changes),
		},
		Surface: surface,
	}
	return canonical(intent)
}

// commitActionKind 只描述一次提交的整体动作；具体操作仍由 Operation.Type 承载。
func commitActionKind(beforeDoc Document, changes ChangeSet) ActionKind {
	if len(changes.Entities) > 0 && len(commitEntityKeys(beforeDoc)) == 0 {
		return ActionKindCreate
	}
	for _, entity := range changes.Entities {
		if entity.Delete {
			return ActionKindRemove
		}
	}
	if changes.NodeOrder != nil || changes.ConnectionOrder != nil {
		return ActionKindOrder
	}
	if len(changes.Fields) > 0 {
		return ActionKindSetField
	}
	return ActionKindPatch
}

// commitActionOps 把 ChangeSet 转成 P1 Operation 摘要，只带类型/实体 ID/字段名，
// 不把整份节点正文再拷进日志。
func commitActionOps(beforeDoc Document, changes ChangeSet) []Operation {
	existing := commitEntityKeys(beforeDoc)
	ops := make([]Operation, 0, len(changes.Entities)+len(changes.Fields)+2)
	for _, entity := range changes.Entities {
		group, id, ok := strings.Cut(entity.Key, ":")
		if !ok || id == "" {
			continue
		}
		if group != "node" && group != "connection" {
			continue
		}
		op := Operation{ID: id}
		switch {
		case entity.Delete:
			op.Type = "delete_node"
			if group == "connection" {
				op.Type = "delete_connection"
			}
		case !existing[entity.Key]:
			op.Type = "create_node"
			if group == "connection" {
				op.Type = "connect_nodes"
			}
		default:
			op.Type = "update_node"
			if group == "connection" {
				op.Type = "update_connection"
			}
		}
		ops = append(ops, op)
	}
	fields := make([]string, 0, len(changes.Fields))
	for key := range changes.Fields {
		fields = append(fields, key)
	}
	sort.Strings(fields)
	for _, key := range fields {
		op := Operation{Type: "set_field", ID: "project", Patch: map[string]any{key: changes.Fields[key].Value}}
		if changes.Fields[key].Delete {
			op.Action = "delete"
			op.Patch[key] = nil
		}
		ops = append(ops, op)
	}
	if changes.NodeOrder != nil {
		ops = append(ops, Operation{Type: "reorder_nodes", NodeIDs: changes.NodeOrder})
	}
	if changes.ConnectionOrder != nil {
		ops = append(ops, Operation{Type: "reorder_connections", NodeIDs: changes.ConnectionOrder})
	}
	return ops
}

// commitEntityKeys 收集提交前文档里的实体键，用于区分 create/update 与推导 CAS 基线。
func commitEntityKeys(doc Document) map[string]bool {
	keys := make(map[string]bool)
	for _, group := range []struct{ field, prefix string }{{"nodes", "node:"}, {"connections", "connection:"}} {
		for _, item := range maps(doc[group.field]) {
			if id := text(item["id"]); id != "" {
				keys[group.prefix+id] = true
			}
		}
	}
	return keys
}

// commitExpectedVersions 用字段真相源的既有版本分配口径（写入前实体版本等于
// 提交前 revision）推导实体级 CAS 基线；Browser 协议本身不接受 wire 传入水位。
func commitExpectedVersions(beforeDoc Document, baseRevision int64) map[string]int64 {
	versions := make(map[string]int64)
	if baseRevision <= 0 {
		return versions
	}
	for key := range commitEntityKeys(beforeDoc) {
		versions[key] = baseRevision
	}
	return versions
}
