// Package writeback 是 canvas 运行态回写门面实现：把 task 终态折算成一条 program 面命令，
// 经唯一写入口 Write.Apply 落库（outputs 追加、currentOutputId 带 BaseVersion CAS 改指向、
// status / error / lastTaskId）。
//
// 它不 import task / generation：入参 api.TaskResult 是 canvas 自己的值类型，由装配层的
// task 结果 sink 做一次纯值映射后调用。业务语义（怎么追加、何时改指向、CAS 基线取哪）
// 全部留在 canvas 域内，装配层只做接线。
package writeback

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/node"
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
// 指针 CAS：currentOutputId 的 BaseVersion 取提交时冻结的 currentOutputId 字段行版本
// （编码在 BusinessRef 里）；期间指针被改过则写核只追加输出、不改指向并回报 pointer_cas。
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

func activeNodeType(snap api.Snapshot, nodeID string) (string, bool) {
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
func buildWrites(snap api.Snapshot, nodeID, nodeType string, pointerVersion int64, taskID string, result api.TaskResult) ([]api.FieldWrite, error) {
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
		if hasExisting {
			parsed, err := node.ParseOutputs(existingRaw)
			if err != nil {
				return nil, api.NewError(api.ReasonConflict, "节点 %q 的 outputs 合形校验失败: %v", nodeID, err).
					WithSubcode(api.SubcodeStaleBinding).Wrap(err)
			}
			existing = parsed
		}
		added := make([]node.Output, 0, len(result.Resources))
		seenExisting := map[string]struct{}{}
		for _, o := range existing {
			seenExisting[o.TaskID+"\x00"+o.AssetID] = struct{}{}
		}
		for i, res := range result.Resources {
			assetID := strings.TrimSpace(res.ID)
			if assetID == "" {
				continue
			}
			key := taskID + "\x00" + assetID
			if _, dup := seenExisting[key]; dup {
				continue
			}
			seenExisting[key] = struct{}{}
			added = append(added, node.Output{
				ID:        "out_" + taskID + "_" + strconv.Itoa(i+1),
				AssetID:   assetID,
				Version:   1, // 任务终态只回传 asset id；版本由 assets 登记（W-08）
				Kind:      res.Kind,
				TaskID:    taskID,
				CreatedAt: result.At,
			})
		}
		if len(added) > 0 {
			merged := append(append([]node.Output{}, existing...), added...)
			writes = append(writes, api.FieldWrite{
				NodeID: nodeID, Path: node.KeyOutputs, Op: api.FieldOpSet, Value: raw(merged),
			})
		}
		writes = append(writes,
			api.FieldWrite{NodeID: nodeID, Path: "status", Op: api.FieldOpSet, Value: raw(api.TaskStatusSucceeded)},
			api.FieldWrite{NodeID: nodeID, Path: "lastTaskId", Op: api.FieldOpSet, Value: raw(taskID)},
			api.FieldWrite{NodeID: nodeID, Path: "error", Op: api.FieldOpUnset},
		)
		if len(added) > 0 {
			writes = append(writes, api.FieldWrite{
				NodeID: nodeID, Path: node.KeyCurrentOutputID, Op: api.FieldOpSet,
				Value: raw(added[0].ID), BaseVersion: pointerVersion,
			})
		}
	case api.TaskStatusFailed, api.TaskStatusCanceled:
		msg := strings.TrimSpace(result.Error)
		if msg == "" {
			msg = status
		}
		writes = append(writes,
			api.FieldWrite{NodeID: nodeID, Path: "status", Op: api.FieldOpSet, Value: raw(status)},
			api.FieldWrite{NodeID: nodeID, Path: "error", Op: api.FieldOpSet, Value: raw(msg)},
			api.FieldWrite{NodeID: nodeID, Path: "lastTaskId", Op: api.FieldOpSet, Value: raw(taskID)},
		)
	default:
		return nil, api.NewError(api.ReasonInvalidCommand, "未知任务终态 %q", result.Status)
	}
	return writes, nil
}

func fieldRaw(snap api.Snapshot, nodeID, nodeType, key string) (json.RawMessage, bool) {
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
