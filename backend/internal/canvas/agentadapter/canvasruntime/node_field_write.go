package canvasruntime

import (
	"encoding/json"
	"errors"
)

// canvasNodeProjectedWriteError 带上出错字段的契约键（size / params / model），
// 让 字段文件、new、update_node 三条写通道都能把错误定位到各自的入参名。
type NodeProjectedWriteError struct {
	Key string
	Err error
}

func (e *NodeProjectedWriteError) Error() string { return e.Err.Error() }
func (e *NodeProjectedWriteError) Unwrap() error { return e.Err }

func canvasNodeProjectedWriteErrorKey(err error) string {
	var projected *NodeProjectedWriteError
	if errors.As(err, &projected) {
		return projected.Key
	}
	return "params"
}

func makeCanvasNodeProjectedWriteError(key string, err error) error {
	if err == nil {
		return nil
	}
	return &NodeProjectedWriteError{Key: key, Err: err}
}

// NormalizeProjectedWrites 在 node 已写入本次字段后，按当前模型校验并归一语义字段。
//
// written 是本次真正写过的契约键集合（size / params / model）。返回需要回写的规范值：
//   - size：只接受 W:H，像素尺寸与模型未声明的比例一律拒绝；宽高比等价的写法归一成
//     模型声明的那一条（1920:1080 → 16:9）。
//   - params：只接受当前模型 capability ∩ 中央白名单里的键；类型、候选值、范围、必填
//     与默认值都走生成侧同一份 resolveImageParameterValues，不另造校验语义。
//   - model：不在这里拒绝「旧 params 新模型不兼容」；换模型后的逐字段保留/回落由
//     generation_spec_transition.go 统一裁决，本函数只负责清掉旧模型的隐藏参数层。
//
// inputs 是本次真正请求写入的原始值（契约键 → 值）。params 必须拿它来校验：
// 落库后的参数袋混着服务端维护的隐藏键，只读落库对象会把 Agent 新写的技术参数
// 当成「原有的隐藏键」放过去。
//
// 这个函数只校验和归一，不落库：调用方拿返回值走各自的 Field.Write / ApplyPatch。
func (p *canvasNodeFieldProjection) normalizeProjectedWrites(node map[string]any, written map[string]bool, inputs, baseParams map[string]any) (map[string]any, error) {
	normalized := map[string]any{}
	if written["size"] || written["ratio"] {
		// 暴露面同时接受 ratio 与 size，代码侧统一落到 options.size。
		// The local contract stores both ratio intent and pixel presets in
		// options.size. It has no options.ratio field.
		raw := stringValue(inputs["size"])
		key := "size"
		if written["ratio"] {
			raw = stringValue(inputs["ratio"])
			key = "ratio"
		}
		ratio, err := p.aspectRatioWrite(node, raw)
		if err != nil {
			return nil, makeCanvasNodeProjectedWriteError(key, err)
		}
		normalized["size"] = ratio
	}
	if written["params"] {
		params, _ := inputs["params"].(map[string]any)
		// 同一批同时换模型时，旧模型的隐藏参数属于上一版形态，不能带进新模型。
		resolved, err := p.paramWrite(node, params, baseParams, written["model"])
		if err != nil {
			return nil, makeCanvasNodeProjectedWriteError("params", err)
		}
		normalized["params"] = resolved
	} else if written["model"] {
		// 换模型时旧参数袋里没被策略放行的服务端参数（渠道默认值 / 技术参数）属于
		// 上一个模型的形态，继续留着会让新模型的生成准入报未知参数。这里清掉落库
		// 的隐藏层，只保留 Agent 暴露且已校验兼容的那一层；隐藏层由新模型默认值重建。
		current, err := p.imageCapability(node)
		if err != nil || !current.Known {
			return normalized, nil
		}
		raw, err := readCanvasNodeRawImageParameters(node)
		if err != nil {
			return nil, makeCanvasNodeProjectedWriteError("model", err)
		}
		// 新模型能力不可解析时不清参数袋：换模型本身仍应可写，参数兼容问题留给
		// 生成准入报错，不在这里把模型字段写死。
		if len(raw) > 0 {
			if schema, err := p.paramSchema(node); err == nil {
				exposed := make(map[string]bool, len(schema))
				for _, parameter := range schema {
					exposed[parameter.Name] = true
				}
				hidden := false
				for name := range raw {
					if !exposed[name] {
						hidden = true
						break
					}
				}
				if hidden {
					filtered := make(map[string]any, len(exposed))
					for name, value := range raw {
						if exposed[name] {
							filtered[name] = value
						}
					}
					normalized["params"] = filtered
				}
			}
		}
	}
	return normalized, nil
}

func canvasNodeStoreImageParams(node map[string]any, parameters map[string]any) error {
	encoded, err := json.Marshal(parameters)
	if err != nil {
		return err
	}
	metadata := cloudAgentNodeMetadata(node)
	metadata["imageParameters"] = string(encoded)
	if spec, ok := metadata["generationSettings"].(map[string]any); ok {
		options, _ := spec["options"].(map[string]any)
		if options == nil {
			options = map[string]any{}
			spec["options"] = options
		}
		options["imageParameters"] = string(encoded)
	}
	return nil
}
