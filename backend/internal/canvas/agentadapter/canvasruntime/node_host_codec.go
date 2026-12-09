package canvasruntime

import (
	"encoding/json"
	"fmt"

	"yingce/backend/internal/protocol"
)

func (p *NodeFieldProjection) resolveImageParameterValues(parameters []protocol.ImageParameter, values map[string]any) (map[string]any, error) {
	if p == nil || p.host == nil {
		return nil, fmt.Errorf("模型能力解析服务不可用")
	}
	schema, err := json.Marshal(parameters)
	if err != nil {
		return nil, fmt.Errorf("编码图片参数声明: %w", err)
	}
	input, err := json.Marshal(values)
	if err != nil {
		return nil, fmt.Errorf("编码图片参数值: %w", err)
	}
	raw, err := p.host.ResolveImageParameterValues(schema, input)
	if err != nil {
		return nil, err
	}
	var resolved map[string]any
	if err := json.Unmarshal(raw, &resolved); err != nil {
		return nil, fmt.Errorf("解码图片参数值: %w", err)
	}
	if resolved == nil {
		return nil, fmt.Errorf("图片参数值必须是 JSON 对象")
	}
	return resolved, nil
}
