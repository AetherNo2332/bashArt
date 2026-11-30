package protocol

import (
	"fmt"
	"math/rand/v2"
	"net/url"
	"strings"
)

// evaluateManifestRef 读取环境路径；当路径含 {{...}} 时先做占位符插值，
// 以便访问以动态 taskId 作为顶层键的响应（如 ComfyUI 的 /history）。
func evaluateManifestRef(operand any, env map[string]any) (any, error) {
	path, ok := operand.(string)
	if !ok {
		return nil, fmt.Errorf("$ref requires a string path")
	}
	if strings.Contains(path, "{{") {
		path = interpolateManifestString(path, env)
		if strings.TrimSpace(path) == "" {
			return nil, nil
		}
	}
	return manifestPathValue(env, path), nil
}

// evaluateManifestExtraOperator 处理独立算子，避免继续增大 evaluateManifestOperator 的分支体量。
func evaluateManifestExtraOperator(operator string, operand any, env map[string]any) (any, error) {
	switch operator {
	case "$urlEncode":
		value, err := evaluateManifestValue(operand, env)
		if err != nil {
			return nil, err
		}
		// 上游文件名常含空格、中文或括号，拼进查询串前必须转义，
		// 否则下载地址会被下游按空格截断或直接 404。
		return url.QueryEscape(manifestString(value)), nil
	case "$randomInt":
		// 上游要求每次请求换一次随机种子时，模板里没有别的可用来源：
		// 任务 ID 在 create 阶段尚未确定，宿主也不把随机数塞进 request。
		return evaluateManifestRandomInt(operand, env)
	default:
		return nil, fmt.Errorf("unsupported manifest operator %q", operator)
	}
}

func evaluateManifestRandomInt(operand any, env map[string]any) (any, error) {
	values, ok := operand.([]any)
	if !ok || len(values) != 2 {
		return nil, fmt.Errorf("$randomInt requires [min, max]")
	}
	lowValue, err := evaluateManifestValue(values[0], env)
	if err != nil {
		return nil, err
	}
	highValue, err := evaluateManifestValue(values[1], env)
	if err != nil {
		return nil, err
	}
	low, high := int64(manifestInt(lowValue)), int64(manifestInt(highValue))
	if high < low {
		low, high = high, low
	}
	if low == high {
		return low, nil
	}
	return low + rand.Int64N(high-low+1), nil
}
