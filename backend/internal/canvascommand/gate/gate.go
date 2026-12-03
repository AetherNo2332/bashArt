// Package gate 是编译出口门控：命令分类、版本令牌拒绝与新鲜度判据。
//
// 新鲜度只接受服务端账本（Version / Revision / Partial），不接受模型传入的
// 任何 revision / snapshotHash 字段；账本缺失、格式过期、Partial 或版本不等
// 一律 fail-closed。
package gate

import (
	"encoding/json"
	"fmt"
	"strings"

	"yingce/backend/internal/canvascommand"
)

var modelTokenKeys = []string{
	"revision", "snapshothash", "expectedrevision", "expectedsnapshothash",
	"beforerevision", "afterrevision", "canvasrevision", "canvashash",
}

// RejectModelTokens 拒绝模型参数里出现的任何版本令牌；参数只允许 command。
func RejectModelTokens(arguments json.RawMessage) error {
	if len(arguments) == 0 {
		return nil
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(arguments, &payload); err != nil {
		return fmt.Errorf("canvas 参数不是合法 JSON：%w", err)
	}
	for key := range payload {
		lower := strings.ToLower(key)
		for _, token := range modelTokenKeys {
			if lower == token || strings.HasSuffix(lower, token) {
				return fmt.Errorf("canvas 参数不接受版本令牌 %q；新鲜度由服务端读账本判定", key)
			}
		}
	}
	return nil
}

// Classify 在一次编译结果上做分类，未知命令直接 fail-closed。
func Classify(command string, compiler canvascommand.CompilerPort, catalog canvascommand.CatalogPort) (canvascommand.Class, error) {
	if compiler == nil || catalog == nil {
		return canvascommand.ClassUnsupported, fmt.Errorf("编译器或命令表未注入")
	}
	steps, err := compiler.Compile(command)
	if err != nil {
		return canvascommand.ClassUnsupported, err
	}
	class := canvascommand.ClassRead
	for _, step := range steps {
		if classified, err := classifyStep(step, catalog); err != nil {
			return canvascommand.ClassUnsupported, err
		} else if classified > class {
			class = classified
		}
	}
	return class, nil
}

func classifyStep(step canvascommand.CompiledStep, catalog canvascommand.CatalogPort) (canvascommand.Class, error) {
	if !catalog.Known(step.Name) {
		return canvascommand.ClassUnsupported, fmt.Errorf("不支持的命令 %q", step.Name)
	}
	class := canvascommand.ClassRead
	if catalog.Destructive(step.Name) {
		class = canvascommand.ClassDestructive
	} else if catalog.Sensitive(step.Name) {
		class = canvascommand.ClassWrite
	}
	for _, filter := range step.Pipeline {
		if nested, err := classifyStep(filter, catalog); err != nil {
			return canvascommand.ClassUnsupported, err
		} else if nested > class {
			class = nested
		}
	}
	return class, nil
}

// CheckFreshness 用服务端账本判定写入依据是否仍成立。expectedVersion 由 app
// adapter 从 4AI 的 cloudAgentReadFreshnessVersion 注入，模块不复制该常量。
func CheckFreshness(runtime *canvascommand.Context, currentRevision, expectedVersion int64) error {
	if runtime == nil || runtime.Freshness == nil {
		return fmt.Errorf("服务端读账本缺失：请先读取画布再写入")
	}
	freshness := runtime.Freshness
	if freshness.Version != expectedVersion {
		return fmt.Errorf("读账本格式已过期（version=%d，期望 %d）：请重新读取画布", freshness.Version, expectedVersion)
	}
	if freshness.Partial {
		return fmt.Errorf("读账本只覆盖部分字段：请重新读取完整画布后再写入")
	}
	if freshness.Revision != currentRevision {
		return fmt.Errorf("画布在你读取之后发生了变化（账本 revision=%d，当前 %d）：本次未写入", freshness.Revision, currentRevision)
	}
	return nil
}
