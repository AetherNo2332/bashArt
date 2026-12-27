// axis: canvas.writeback | root: Service

// Package writeback 是 canvas 运行态回写门面实现：把 task 终态折算成一条 program 面命令，
// 经唯一写入口 Write.Apply 落库（outputs 追加并带基线、currentOutputId 带 BaseVersion CAS
// 改指向、status / error / lastTaskId）。
//
// 它不 import task / generation：入参 api.TaskResult 是 canvas 自己的值类型，由装配层的
// task 结果 sink 做一次纯值映射后调用。业务语义（怎么追加、何时改指向、CAS 基线取哪）
// 全部留在 canvas 域内，装配层只做接线。
//
// 本包只把**任务终态折算成一批新产出**；追加语义（合并 + 去重 + 产出 ID 铸造）归写核
// （write/runtime.go 的 AppendOutputs / OutputID），本包不持有第二份实现。
package writeback

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/node"
	"bashart/backend/modules/canvas/write"
)

// Deps 是回写门面的外部能力清单：读快照（算追加后的 outputs）与唯一写入口。
type Deps struct {
	Store  api.Store
	Writer api.Write
}

// Service 是 api.Writeback 的实现。无跨请求状态。
type Service struct {
	store  api.Store
	writer api.Write
}

// New 是唯一构造入口（S5），缺端口即 fail-closed。
func New(d Deps) (*Service, error) {
	if d.Store == nil {
		return nil, errors.New("writeback: Deps.Store 未注入")
	}
	if d.Writer == nil {
		return nil, errors.New("writeback: Deps.Writer 未注入")
	}
	return &Service{store: d.Store, writer: d.Writer}, nil
}

// ApplyResult 把任务终态写成一条 program 面画布命令。
//
// 幂等：OpID = "task-result:<taskId>"，同任务重复投递读回原回执，不重复追加 outputs。
// 基线：outputs 写入携带合并所依据的既有 outputs[] 行版本（基线过期由写核按通用
// superseded 规则回报事后通知）；currentOutputId 的 BaseVersion 取提交时冻结的指针行版本
// （编码在 BusinessRef 里），期间指针被改过则写核只追加输出、不改指向并回报 pointer_cas。
// BusinessRef 无法解码 / 目标节点已删属于永久失败（返回分类错误，sink 可据此终止重试）。
func (s *Service) ApplyResult(ctx context.Context, p api.Principal, result api.TaskResult) (api.Receipt, error) {
	canvasID, nodeID, pointerVersion, err := api.DecodeBusinessRef(result.BusinessRef)
	if err != nil {
		return api.Receipt{}, err
	}
	taskID := strings.TrimSpace(result.TaskID)
	if taskID == "" {
		return api.Receipt{}, api.NewError(api.ReasonInvalidCommand, "回写缺少 taskId")
	}
	opID := "task-result:" + taskID

	// 幂等重放：同任务已落过回写，直接返回原回执（不重读 outputs、不重复追加）。
	if rec, found, err := s.store.Command(ctx, p.UserID, canvasID, opID); err != nil {
		if errors.Is(err, api.ErrNotFound) {
			return api.Receipt{}, api.ErrEntityDeleted.Wrap(err)
		}
		return api.Receipt{}, fmt.Errorf("canvas/writeback: 读命令日志失败: %w", err)
	} else if found {
		return rec.Receipt, nil
	}

	snap, err := s.store.Snapshot(ctx, p.UserID, canvasID)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			return api.Receipt{}, api.ErrEntityDeleted.Wrap(err)
		}
		return api.Receipt{}, fmt.Errorf("canvas/writeback: 读快照失败: %w", err)
	}
	nodeType, ok := activeNodeType(snap, nodeID)
	if !ok {
		return api.Receipt{}, api.NewError(api.ReasonEntityDeleted, "目标节点 %q 不存在或已删除", nodeID)
	}

	writes, err := buildWrites(snap, nodeID, nodeType, pointerVersion, taskID, result)
	if err != nil {
		return api.Receipt{}, err
	}
	if len(writes) == 0 {
		// 理论上不会发生（至少有 status / lastTaskId）；保底不提交空命令。
		return api.Receipt{}, api.NewError(api.ReasonInvalidCommand, "回写没有可写的字段")
	}
	cmd := api.Command{
		CanvasID:    canvasID,
		Surface:     api.SurfaceProgram,
		OpID:        opID,
		FieldWrites: writes,
	}
	return s.writer.Apply(ctx, p, cmd)
}

func activeNodeType(snap api.CanvasSnapshot, nodeID string) (string, bool) {
	for _, n := range snap.Nodes {
		if n.ID == nodeID {
			if n.Deleted {
				return "", false
			}
			return n.Type, true
		}
	}
	return "", false
}

// buildWrites 组装 program 面字段写入。纯函数（输入快照 + 终态 → 命令体）。
func buildWrites(snap api.CanvasSnapshot, nodeID, nodeType string, pointerVersion int64, taskID string, result api.TaskResult) ([]api.FieldWrite, error) {
	status := strings.TrimSpace(result.Status)
	var writes []api.FieldWrite
	raw := func(v any) json.RawMessage {
		b, err := json.Marshal(v)
		if err != nil {
			panic(err)
		}
		return b
	}

	switch status {
	case api.TaskStatusSucceeded:
		existingRaw, hasExisting := fieldRaw(snap, nodeID, nodeType, node.KeyOutputs)
		var existing []node.Output
		outputsBaseVersion := int64(0)
		if hasExisting {
			outputsBaseVersion = fieldVersion(snap, nodeID, nodeType, node.KeyOutputs)
			parsed, err := node.ParseOutputs(existingRaw)
			if err != nil {
				return nil, api.NewError(api.ReasonConflict, "节点 %q 的 outputs 合形校验失败: %v", nodeID, err).
					WithSubcode(api.SubcodeStaleBinding).Wrap(err)
			}
			existing = parsed
		}
		// 终态 → 一批新产出：本包只做折算（过滤空资产、给每条产出铸造 ID）。
		// 合并 + 去重 + 顺序归写核：write.AppendOutputs。
		added := make([]node.Output, 0, len(result.Resources))
		for i, res := range result.Resources {
			assetID := strings.TrimSpace(res.ID)
			if assetID == "" {
				continue
			}
			added = append(added, node.Output{
				ID:        write.OutputID(taskID, i+1),
				AssetID:   assetID,
				Version:   1, // 任务终态只回传 asset id；版本由 assets 登记（W-08）
				Kind:      res.Kind,
				TaskID:    taskID,
				CreatedAt: result.At,
			})
		}
		merged := write.AppendOutputs(existing, added)
		if len(merged) > len(existing) {
			// outputs 写入携带合并所依据的既有 outputs[] 行版本作为基线（与指针写入同一
			// BaseVersion 口径）：基线过期时写核按通用 superseded 规则回报事后通知，
			// 不再是无基线的静默整体覆盖。
			writes = append(writes, api.FieldWrite{
				NodeID: nodeID, Path: node.KeyOutputs, Op: api.FieldOpSet, Value: raw(merged),
				BaseVersion: outputsBaseVersion,
			})
		}
		writes = append(writes,
			api.FieldWrite{NodeID: nodeID, Path: node.KeyStatus, Op: api.FieldOpSet, Value: raw(api.TaskStatusSucceeded)},
			api.FieldWrite{NodeID: nodeID, Path: node.KeyLastTaskID, Op: api.FieldOpSet, Value: raw(taskID)},
			api.FieldWrite{NodeID: nodeID, Path: node.KeyError, Op: api.FieldOpUnset},
		)
		if len(merged) > len(existing) {
			// 指针指向本批**第一条新产出**（合并结果里既有产出的下一条）。
			writes = append(writes, api.FieldWrite{
				NodeID: nodeID, Path: node.KeyCurrentOutputID, Op: api.FieldOpSet,
				Value: raw(merged[len(existing)].ID), BaseVersion: pointerVersion,
			})
		}
	case api.TaskStatusFailed, api.TaskStatusCanceled:
		msg := strings.TrimSpace(result.Error)
		if msg == "" {
			msg = status
		}
		writes = append(writes,
			api.FieldWrite{NodeID: nodeID, Path: node.KeyStatus, Op: api.FieldOpSet, Value: raw(status)},
			api.FieldWrite{NodeID: nodeID, Path: node.KeyError, Op: api.FieldOpSet, Value: raw(msg)},
			api.FieldWrite{NodeID: nodeID, Path: node.KeyLastTaskID, Op: api.FieldOpSet, Value: raw(taskID)},
		)
	default:
		return nil, api.NewError(api.ReasonInvalidCommand, "未知任务终态 %q", result.Status)
	}
	return writes, nil
}

func fieldRaw(snap api.CanvasSnapshot, nodeID, nodeType, key string) (json.RawMessage, bool) {
	decl, ok := node.FieldOf(nodeType, key)
	if !ok {
		return nil, false
	}
	for _, f := range snap.Fields {
		if f.NodeID == nodeID && f.Path == decl.Path {
			return f.Value, true
		}
	}
	return nil, false
}

// fieldVersion 返回某字段行的行版本；字段行不存在时返回 0（未跟踪，不参与基线判定）。
func fieldVersion(snap api.CanvasSnapshot, nodeID, nodeType, key string) int64 {
	decl, ok := node.FieldOf(nodeType, key)
	if !ok {
		return 0
	}
	for _, f := range snap.Fields {
		if f.NodeID == nodeID && f.Path == decl.Path {
			return f.Version
		}
	}
	return 0
}
