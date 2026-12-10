package capability

import (
	"encoding/json"
	"fmt"
	"yingce/backend/internal/kernel"
)

type Verifier struct {
	Definition  func(*Snapshot) error
	ToolVersion func(string) (int, bool)
}

func DirectoryUnavailable(runID, detail string) error {
	err := kernel.NewAppError(409, "Agent 冻结工具目录不可恢复："+detail+"（诊断 "+runID+"），请发起新一轮")
	err.Reason = "agent_capability_directory_unavailable"
	err.Details = map[string]any{"diagnosticId": runID}
	return err
}
func Verify(verifier Verifier, runID string, frozen *Snapshot, tools []json.RawMessage) error {
	if frozen == nil {
		return DirectoryUnavailable(runID, "缺少冻结工具目录")
	}
	if frozen.DirectoryVersion != DirectoryVersion || frozen.DirectoryHash == "" {
		return DirectoryUnavailable(runID, "版本不兼容")
	}
	hash, err := DirectoryHash(*frozen, tools)
	if err != nil || hash != frozen.DirectoryHash {
		return DirectoryUnavailable(runID, "目录内容已变化")
	}
	if verifier.Definition == nil || verifier.Definition(frozen) != nil {
		return DirectoryUnavailable(runID, "配置版本不可用")
	}
	for name, version := range frozen.Tools {
		if verifier.ToolVersion == nil {
			return DirectoryUnavailable(runID, "工具执行器版本不可用："+name)
		}
		actual, ok := verifier.ToolVersion(name)
		if !ok || actual != version {
			return DirectoryUnavailable(runID, "工具执行器版本不可用："+name)
		}
	}
	return nil
}
func BudgetFailure(runID, budget, tool string, actual, limit, toolTokens int) error {
	reason, unit := "agent_tool_schema_budget_exceeded", "字节"
	if budget == "context_tokens" {
		reason, unit = "agent_context_budget_exceeded", "Token（估算）"
	}
	target := "Agent 工具目录"
	if tool != "" {
		target = "Agent 工具 " + tool
	}
	if budget == "context_tokens" {
		target = "Agent 初始输入"
	}
	err := kernel.NewAppError(422, fmt.Sprintf("%s需要 %d %s，上限 %d（诊断 %s）", target, actual, unit, limit, runID))
	err.Reason = kernel.ErrorReason(reason)
	err.Details = map[string]any{"diagnosticId": runID, "budget": budget, "actual": actual, "limit": limit, "toolTokens": toolTokens}
	if tool != "" {
		err.Details["tool"] = tool
	}
	return err
}
