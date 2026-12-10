package mediaflow

import (
	"encoding/json"
	"fmt"
	"strings"
	"yingce/backend/internal/kernel"
)

// Preflight performs read-only validation and dry-run admission. It never
// creates a task, reserves credits or mutates the owning run checkpoint.
func (r *Runtime) Preflight(run Run, call Call) (json.RawMessage, error) {
	if r == nil {
		return nil, ErrUnavailable
	}
	state, err := decodeState(run.Checkpoint)
	if err != nil {
		return nil, err
	}
	args, err := r.preflightSelection(run.UserID, call.Function.Arguments)
	if err != nil {
		return nil, err
	}
	document, err := r.deps.Documents.ReadDocument(run.UserID, state.Request.CanvasID)
	if err != nil {
		return nil, err
	}
	doc, err := object(document.Raw)
	if err != nil {
		return nil, err
	}
	nodes, err := creationObjects(doc["nodes"])
	if err != nil {
		return nil, err
	}
	// The original lookup is required even for a static-only probe.
	if _, err = r.deps.Documents.ReadOwnerRun(run.UserID, run.RunID); err != nil {
		return nil, err
	}
	withModel := args.LogicalModelID != "" || (args.ChannelID != "" && args.ChannelModelKey != "")
	probe := *state
	probe.Approval, probe.AutoPreparedMedia, probe.AutoPreparedCallHash = nil, nil, ""
	items := make([]map[string]any, 0, len(args.Items))
	failed, warned, total, seconds, limitHit := 0, 0, int64(0), 0, false
	for index := range args.Items {
		entry, level, amount, duration, limited, err := r.preflightItem(run, &probe, call, doc, nodes, document.ProjectID, args, index, withModel)
		if err != nil {
			return nil, err
		}
		total, seconds, limitHit = total+amount, seconds+duration, limitHit || limited
		if level == "error" {
			failed++
		}
		if level == "warning" {
			warned++
		}
		entry["status"] = level
		items = append(items, entry)
	}
	result := map[string]any{"ok": failed == 0, "failed": failed, "warnings": warned, "total": len(items), "items": items}
	issues, err := r.preflightBudget(run.UserID, state, result, withModel, args.Mode, len(items), total, seconds)
	if err != nil {
		return nil, err
	}
	if len(issues) > 0 {
		result["ok"], result["budgetIssues"] = false, issues
	}
	cloudAgentPreflightSummary(result, failed, warned, len(items), total, issues, limitHit)
	return json.Marshal(result)
}
func (r *Runtime) preflightSelection(userID, raw string) (cloudAgentMediaBatchArgs, error) {
	args, err := decodeCloudAgentMediaBatchArgs(raw)
	args.ChannelModelID = ""
	if err != nil || !cloudAgentModelSelectionProvided(raw) {
		return args, err
	}
	selection := Args{SelectionID: args.SelectionID, LogicalModelID: args.LogicalModelID, ChannelID: args.ChannelID, ChannelModelKey: args.ChannelModelKey}
	if err := r.validateCloudAgentModelSelection(userID, raw, &selection); err != nil {
		return args, err
	}
	args.ChannelModelID, args.LogicalModelID, args.ChannelID, args.ChannelModelKey = selection.ChannelModelID, selection.LogicalModelID, selection.ChannelID, selection.ChannelModelKey
	return args, nil
}

func (r *Runtime) preflightItem(run Run, probe *mediaState, call Call, doc map[string]any, nodes map[string]map[string]any, projectID string, args cloudAgentMediaBatchArgs, index int, withModel bool) (map[string]any, string, int64, int, bool, error) {
	var total int64
	videoSeconds := 0
	activeLimitHit := false
	userID := run.UserID
	nodeID := args.Items[index].NodeID
	entry := map[string]any{"index": index, "nodeId": nodeID}
	if node := nodes[nodeID]; node != nil {
		entry["title"] = kernel.TruncateRunes(stringValue(node["title"]), 60)
	}
	level := "ok"
	issues := []string{}
	fail := func(message string) {
		issues = append(issues, kernel.TruncateRunes(message, 160))
		level = "error"
	}
	warn := func(message string) {
		issues = append(issues, kernel.TruncateRunes(message, 160))
		if level == "ok" {
			level = "warning"
		}
	}
	a, argErr := cloudAgentMediaBatchItemArgs(doc, args, index)
	if argErr != nil {
		fail(cloudAgentSafeToolError(argErr))
	} else {
		r.preflightReferences(userID, projectID, nodes, a, args.Mode, fail, warn)
		if withModel && level != "error" {
			amount, seconds, limitHit, err := r.preflightModel(run, probe, call, index, a, entry, fail, warn)
			if err != nil {
				return nil, "", 0, 0, false, err
			}
			total = amount
			videoSeconds = seconds
			activeLimitHit = activeLimitHit || limitHit
		}
	}
	if len(issues) > 0 {
		entry["issues"] = issues
	}
	return entry, level, total, videoSeconds, activeLimitHit, nil
}
func cloudAgentPreflightSummary(result map[string]any, failed, warned, itemCount int, total int64, budgetIssues []string, activeLimitHit bool) {
	summary := fmt.Sprintf("体检：%d 失败 / %d 警告（共 %d 条）", failed, warned, itemCount)
	if total > 0 {
		summary += "，预计 " + cloudAgentCreditsLabel(total)
	}
	if len(budgetIssues) > 0 {
		summary += "；预算：" + strings.Join(budgetIssues, "；")
	}
	if activeLimitHit {
		summary += "；部分报价因同时任务已满未核对"
	}
	result["summary"] = summary
	if result["ok"] == true {
		result["next"] = "可以用 canvas 的 run 子命令按相同目标提交生成（需审批）；条目多或模型新时建议 --canary 先试跑"
	} else {
		result["next"] = "先修正失败项（补提示词、等待参考生成完成、移出已有结果的节点或拆批），再重新体检"
	}
}
