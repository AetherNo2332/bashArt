// axis: canvas.submission | root: Service

// Package submission 是 canvas 的只读提交视图门面实现：把某个可生成节点装配成
// 泛化提交快照（内容 + 有序设定 + ref1..N + fingerprint）与画布本地的提交投影。
//
// 它是只读的：不改画布、不落库、不调用 task / generation；提交由 HTTP 面（或
// POST /tasks）取这份快照交给 task 控制面。出域形状只有 foundation/submission 的
// Submission，画布语义不出域。
//
// 不缓存跨请求状态；字段只持有外部端口。
package submission

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"bashart/backend/foundation/identity"
	fsubmission "bashart/backend/foundation/submission"
	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/node"
	"bashart/backend/modules/canvas/refs"
)

// Deps 是提交视图门面的外部能力清单：一条能力轴一个端口。
type Deps struct {
	Store      api.Store
	Authorizer api.Authorizer
}

// Service 是 api.Submission 的实现。
type Service struct {
	store      api.Store
	authorizer api.Authorizer
}

// New 是唯一构造入口（S5），缺端口即 fail-closed。
func New(d Deps) (*Service, error) {
	if d.Store == nil {
		return nil, errors.New("submission: Deps.Store 未注入")
	}
	if d.Authorizer == nil {
		return nil, errors.New("submission: Deps.Authorizer 未注入（授权必须 fail-closed）")
	}
	return &Service{store: d.Store, authorizer: d.Authorizer}, nil
}

// View 装配目标节点的提交视图。越权 / 不存在统一 entity_deleted（免存在性侧信道）。
func (s *Service) View(ctx context.Context, p api.Principal, canvasID, nodeID string) (api.SubmissionView, error) {
	if err := s.authorizeRead(ctx, p, canvasID); err != nil {
		return api.SubmissionView{}, err
	}
	nodeID = strings.TrimSpace(nodeID)
	if nodeID == "" {
		return api.SubmissionView{}, api.NewError(api.ReasonInvalidCommand, "缺少目标节点 id")
	}
	snap, err := s.store.Snapshot(ctx, p.UserID, canvasID)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			return api.SubmissionView{}, api.ErrEntityDeleted.Wrap(err)
		}
		return api.SubmissionView{}, err
	}
	return Assemble(snap, nodeID)
}

// Assemble 从一致快照装配提交视图（纯函数，便于窄测）。画布行必须属于快照自身作用域。
func Assemble(snap api.CanvasSnapshot, nodeID string) (api.SubmissionView, error) {
	var target *api.NodeRecord
	for i := range snap.Nodes {
		if snap.Nodes[i].ID == nodeID {
			if snap.Nodes[i].Deleted {
				return api.SubmissionView{}, api.NewError(api.ReasonEntityDeleted, "目标节点 %q 已删除", nodeID)
			}
			target = &snap.Nodes[i]
			break
		}
	}
	if target == nil {
		return api.SubmissionView{}, api.NewError(api.ReasonEntityDeleted, "目标节点 %q 不存在", nodeID)
	}
	if len(snap.Nodes) == 0 || snap.Canvas.ID == "" || strings.TrimSpace(snap.Canvas.OwnerScope) == "" {
		return api.SubmissionView{}, api.NewError(api.ReasonEntityDeleted, "画布快照缺少归属")
	}

	// 承载生成提交的判据来自节点声明面（node.CapabilityOf：该类型声明了模型选择字段）：
	// 不承载生成的 kind（例如 draw——它是 media.image 引用源，却不承载生成）在这里
	// 就被拒（not_submittable），不拖到模型为空才以 model_missing 挡下——后者答非所问
	// （DEBT-CANVAS-AX-04）。
	capability, ok := node.CapabilityOf(target.Type)
	if !ok {
		return api.SubmissionView{}, api.NewError(api.ReasonInvalidCommand,
			"节点类型 %q 不承载生成提交", target.Type).WithSubcode(api.SubcodeNotSubmittable)
	}

	// 引用归一 + 提示词展开走唯一模块 refs（@ 展开只在这里发生）。
	resolved, err := refs.Resolve(snap, nodeID)
	if err != nil {
		return api.SubmissionView{}, err
	}

	fields := fieldRows(snap, nodeID)
	settings, model, options, err := collectSettings(target.Type, fields)
	if err != nil {
		return api.SubmissionView{}, err
	}
	if strings.TrimSpace(model) == "" {
		return api.SubmissionView{}, api.NewError(api.ReasonInvalidCommand,
			"节点 %q 没有选出模型（model 设定为空）", nodeID).WithSubcode(api.SubcodeModelMissing)
	}

	pointerVersion := int64(0)
	if decl, ok := node.FieldOf(target.Type, node.KeyCurrentOutputID); ok {
		if row, ok := fields[decl.Path]; ok {
			pointerVersion = row.Version
		}
	}

	snapshot := fsubmission.Submission{
		Kind:       capability + ".generate",
		OwnerScope: snap.Canvas.OwnerScope,
		Content:    fsubmission.Content{Text: resolved.Text, Parts: resolved.Parts},
		Settings:   settings,
		Refs:       resolved.Refs,
	}
	snapshot, err = fsubmission.Freeze(snapshot)
	if err != nil {
		return api.SubmissionView{}, api.NewError(api.ReasonInvalidCommand, "提交快照冻结失败: %v", err).
			WithSubcode(api.SubcodeInvalidReference).Wrap(err)
	}

	return api.SubmissionView{
		CanvasID:       snap.Canvas.ID,
		NodeID:         nodeID,
		NodeType:       target.Type,
		Capability:     capability,
		Model:          model,
		Prompt:         resolved.Text,
		Options:        options,
		PointerVersion: pointerVersion,
		BusinessRef:    api.EncodeBusinessRef(snap.Canvas.ID, nodeID, pointerVersion),
		Snapshot:       snapshot,
	}, nil
}

func (s *Service) authorizeRead(ctx context.Context, p api.Principal, canvasID string) error {
	req := identity.AccessRequest{
		Kind:       api.TargetCanvas,
		Capability: identity.CapRead,
		Owners:     []string{p.UserID},
		TargetID:   canvasID,
	}
	if err := s.authorizer.Authorize(ctx, p, req); err != nil {
		return api.ErrEntityDeleted.Wrap(err)
	}
	return nil
}

func fieldRows(snap api.CanvasSnapshot, nodeID string) map[string]api.FieldRecord {
	out := make(map[string]api.FieldRecord)
	for _, f := range snap.Fields {
		if f.NodeID == nodeID {
			out[f.Path] = f
		}
	}
	return out
}

// collectSettings 按字段声明顺序收集冻结设定（DomainSetting 字段 + 生成数量 count），
// 并投影出模型与 task 预检用的 options。默认值按声明表静态默认合并（缺失即跳过）。
//
// 设定表是快照指纹的一部分：只收影响生成结果的标量字段，顺序来自声明表。
func collectSettings(nodeType string, rows map[string]api.FieldRecord) (fsubmission.Settings, string, map[string]any, error) {
	decls, ok := node.Fields(nodeType)
	if !ok {
		return fsubmission.Settings{}, "", nil, api.NewError(api.ReasonInvalidCommand, "未知节点类型 %q", nodeType)
	}
	settings := fsubmission.Settings{}
	var model string
	options := map[string]any{}
	for _, f := range decls {
		if f.Domain != node.DomainSetting && f.Key != node.KeyCount {
			continue
		}
		setting, present, err := settingOf(f, rows)
		if err != nil {
			return fsubmission.Settings{}, "", nil, api.NewError(api.ReasonInvalidCommand,
				"字段 %q 的值不合声明: %v", f.Key, err).WithSubcode(api.SubcodeInvalidReference).Wrap(err)
		}
		if !present {
			continue
		}
		settings.Values = append(settings.Values, setting)
		if f.Key == node.KeyModel {
			model = setting.String
			continue
		}
		options[f.Key] = setting.Value()
	}
	if len(options) == 0 {
		options = nil
	}
	return settings, model, options, nil
}

// settingOf 把一条已声明设定字段折算成 Setting；缺失且无静态默认时 present=false。
func settingOf(f node.Field, rows map[string]api.FieldRecord) (fsubmission.Setting, bool, error) {
	row, has := rows[f.Path]
	if !has {
		if f.Default == "" {
			return fsubmission.Setting{}, false, nil
		}
		// 静态默认值在声明表里是字面文本（如 "1:1" / "1"），按字段 Kind 解析。
		switch f.Kind {
		case node.KindString:
			return fsubmission.Setting{Key: f.Key, Kind: fsubmission.SettingString, String: f.Default}, true, nil
		case node.KindNumber:
			var n float64
			if err := json.Unmarshal([]byte(f.Default), &n); err != nil {
				return fsubmission.Setting{}, false, fmt.Errorf("默认值 %q 不是数字", f.Default)
			}
			return fsubmission.Setting{Key: f.Key, Kind: fsubmission.SettingNumber, Number: n}, true, nil
		case node.KindEnum:
			return fsubmission.Setting{Key: f.Key, Kind: fsubmission.SettingEnum, Enum: f.Default}, true, nil
		default:
			return fsubmission.Setting{}, false, nil
		}
	}
	switch f.Kind {
	case node.KindString:
		var v string
		if err := json.Unmarshal(row.Value, &v); err != nil {
			return fsubmission.Setting{}, false, err
		}
		return fsubmission.Setting{Key: f.Key, Kind: fsubmission.SettingString, String: v}, true, nil
	case node.KindNumber:
		var v float64
		if err := json.Unmarshal(row.Value, &v); err != nil {
			return fsubmission.Setting{}, false, err
		}
		return fsubmission.Setting{Key: f.Key, Kind: fsubmission.SettingNumber, Number: v}, true, nil
	case node.KindBool:
		var v bool
		if err := json.Unmarshal(row.Value, &v); err != nil {
			return fsubmission.Setting{}, false, err
		}
		return fsubmission.Setting{Key: f.Key, Kind: fsubmission.SettingBool, Bool: v}, true, nil
	case node.KindEnum:
		var v string
		if err := json.Unmarshal(row.Value, &v); err != nil {
			return fsubmission.Setting{}, false, err
		}
		return fsubmission.Setting{Key: f.Key, Kind: fsubmission.SettingEnum, Enum: v}, true, nil
	default:
		return fsubmission.Setting{}, false, fmt.Errorf("设定字段的 kind %q 不可冻结", f.Kind)
	}
}
