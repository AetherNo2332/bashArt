// axis: canvas.resourceref | root: T

// Package resourceref 是删除仲裁用的只读引用投影：回答"某个存储资源是否仍被
// 现行画布文档引用"。
//
// 它是系统级存在性检查，不是用户读面：不收 Principal、不返回内容、不授予访问权。
// 调用方（capability/assets 的删除仲裁）已先按 owner 定位资源并完成归属校验；这里
// 只回答"能不能安全地物理删除"。因此本包不做授权，也不把 owner 作为查询条件：
// resource id 全局唯一，任何 owner 的活文档仍在引用它时都必须阻止删除。
//
// 当前画布数据模型里唯一落库的资源级引用事实是活节点的 runtime.outputs[]：
// 任务回写把任务产出的 resource id 写入 Output.AssetID。软删节点与软删画布视为
// 解除引用（保留的行是历史，不再展示也不再提交）。槽位 asset 源因归属端口未接通
// 保持 fail-closed（W-07），目前不能承载资产引用；资产版本钉住由 assets 自己的
// CatalogReferenced 保护，不在这里重复。
//
// fail-closed：持久层读失败或 outputs 形状损坏都返回 error，不得降级成 false。
package resourceref

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/node"
)

// Deps 是本子包唯一的外部能力：删除仲裁引用投影的持久读端口（只做跨 owner 的
// 引用存在性读，不是用户读面）。
type Deps struct {
	Source api.ReferenceSource
}

// T 是删除仲裁引用投影。无跨请求状态。
type T struct {
	source api.ReferenceSource
}

// New 是唯一构造入口，缺 Source 即拒绝。
func New(deps Deps) (*T, error) {
	if deps.Source == nil {
		return nil, errors.New("resourceref: Deps.Source 未注入")
	}
	return &T{source: deps.Source}, nil
}

// ResourceReferenced 报告 resourceID 是否仍被某个现行画布节点的 outputs[] 引用。
func (t *T) ResourceReferenced(ctx context.Context, resourceID string) (bool, error) {
	resourceID = strings.TrimSpace(resourceID)
	if resourceID == "" {
		return false, nil
	}
	path, err := outputsPath()
	if err != nil {
		return false, err
	}
	rows, err := t.source.OutputFieldRows(ctx, path)
	if err != nil {
		return false, fmt.Errorf("canvas/resourceref: read live outputs: %w", err)
	}
	for _, row := range rows {
		outputs, err := node.ParseOutputs(row.Value)
		if err != nil {
			return false, fmt.Errorf("canvas/resourceref: live %s node outputs at %q are corrupt: %w", row.NodeType, path, err)
		}
		for _, output := range outputs {
			if output.AssetID == resourceID {
				return true, nil
			}
		}
	}
	return false, nil
}

// outputsPath 从 node 的字段声明派生 runtime.outputs 的存储路径，不在本包另写
// 字面量。所有声明了 outputs 的类型必须共用同一条存储路径。
func outputsPath() (string, error) {
	path := ""
	for _, nodeType := range node.Types() {
		field, ok := node.FieldOf(nodeType, node.KeyOutputs)
		if !ok {
			continue
		}
		if path == "" {
			path = field.Path
			continue
		}
		if field.Path != path {
			return "", fmt.Errorf("canvas/resourceref: outputs path drift: %q vs %q", path, field.Path)
		}
	}
	if path == "" {
		return "", errors.New("canvas/resourceref: no node type declares outputs")
	}
	return path, nil
}

var _ api.ResourceReferenceCheck = (*T)(nil)
