package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
	"time"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/billing"
	storyboardagent "yingce/backend/internal/canvas/agentadapter/storyboard"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/canvas/previs"
	"yingce/backend/internal/correlation"
	cpapp "yingce/backend/internal/creationplatform/application"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// The async task, canvas binding and Agent checkpoint commit together. A worker
// restart observes either all three or none, just like media generation.
func (s *Service) recordStoryboardResult(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, result any, toolErr error) error {
	var commandErr *commands.Error
	if errors.As(toolErr, &commandErr) {
		toolErr = cloudAgentFieldError(commandErr.Field, commandErr.Reason, commandErr.Message)
	}
	if toolErr != nil && !cloudAgentToolErrorIsBusiness(toolErr) {
		return toolErr
	}
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		cloudAgentRecordToolResult(current, state, call, result, toolErr)
		return cloudAgentSave(current, state)
	})
}

func storyboardArguments(call cloudAgentCall) (map[string]any, string, error) {
	var fields map[string]any
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &fields); err != nil {
		return nil, "", cloudAgentJSONArgumentError(err)
	}
	action := stringValue(fields["action"])
	if stringValue(fields["nodeId"]) == "" {
		return nil, action, cloudAgentFieldError("nodeId", "required", "分镜工具需要 nodeId")
	}
	return fields, action, nil
}
func storyboardCallFields(call cloudAgentCall, fields map[string]any, keys ...string) cloudAgentCall {
	subset := map[string]any{}
	for _, key := range keys {
		if value, exists := fields[key]; exists {
			subset[key] = value
		}
	}
	raw, _ := json.Marshal(subset)
	call.Function.Arguments = string(raw)
	return call
}

func (s *Service) executeCloudAgentStoryboard(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) error {
	fields, action, err := storyboardArguments(call)
	if err != nil {
		return s.recordStoryboardResult(run, state, call, nil, err)
	}
	if action == "read" {
		result, err := cloudAgentReadToolCached(s.repo, run.UserID, state, call, s)
		if resultMap, ok := result.(map[string]any); ok && fields["view"] == nil && fields["fields"] == nil {
			resultMap["markdown"] = cloudAgentStoryboardMarkdown(resultMap)
		}
		return s.recordStoryboardResult(run, state, call, result, err)
	}
	if state.Request.readOnlyProfile {
		return s.recordStoryboardResult(run, state, call, nil, kernel.Forbidden("当前权限只允许读取分镜"))
	}
	if action == "split" || action == "resplit" {
		return s.executeCloudAgentStoryboardSplit(run, state, call, fields, action)
	}
	internal, replayErr := normalizedStoryboardWriteCall(call, fields, action)
	if replayErr != nil {
		return s.recordStoryboardResult(run, state, call, nil, replayErr)
	}
	if result, found, err := storyboardAdapter().Replay(s.repo, run.UserID, state.Request.CanvasID, internal); found || err != nil {
		return s.recordStoryboardResult(run, state, call, result, err)
	}
	policy, err := s.Platform().RuntimePolicy()
	if err != nil {
		return err
	}
	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, repo *repository.Repository) error {
		internal, err := prepareStoryboardWriteCall(repo, run.UserID, state.Request.CanvasID, call, fields, action)
		if err != nil {
			if !cloudAgentToolErrorIsBusiness(err) {
				return err
			}
			cloudAgentRecordToolResult(current, state, call, nil, err)
			return cloudAgentSave(current, state)
		}
		if state.Request.PermissionMode == "request_approval" && state.Approval == nil {
			plan, err := storyboardAdapter().PrepareEdit(repo, run.UserID, state.Request.CanvasID, internal)
			if err != nil {
				if !cloudAgentToolErrorIsBusiness(err) {
					return err
				}
				cloudAgentRecordToolResult(current, state, call, nil, err)
				return cloudAgentSave(current, state)
			}
			requestStoryboardApproval(current, state, call, plan.Preview, "")
			return cloudAgentSave(current, state)
		}
		result, err := storyboardAdapter().ApplyMutation(repo, run.UserID, state.Request.CanvasID, internal, policy, cloudAgentCanvasEventRecorder(run.ID, state))
		if err != nil && !cloudAgentToolErrorIsBusiness(err) {
			return err
		}
		cloudAgentRecordToolResult(current, state, call, result, err)
		return cloudAgentSave(current, state)
	})
}

func prepareStoryboardWriteCall(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, fields map[string]any, action string) (cloudAgentCall, error) {
	switch action {
	case "write_rows", "update", "lock", "unlock", "set_assets", "add_assets", "remove_assets", "upsert_assets", "set_references", "add_references", "remove_references", "bind_output", "unbind_output":
	default:
		return call, cloudAgentFieldError("action", "invalid_value", "未知分镜 action；请先读取工具合同")
	}
	_, _, doc, err := repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return call, err
	}
	_, _, rows, err := storyboardagent.NodeFromDocument(doc, stringValue(fields["nodeId"]))
	if err != nil {
		return call, err
	}
	ids := cloudAgentStrings(fields["rowIds"])
	if id := stringValue(fields["rowId"]); id != "" {
		ids = append(ids, id)
	}
	ids = storyboardWriteRowIDs(fields, ids, action)
	if storyboardagent.SharedAction(action) {
		ids = nil
		for _, row := range rows {
			ids = append(ids, stringValue(row["id"]))
		}
	} else if len(ids) == 0 && action != "write_rows" {
		return call, cloudAgentFieldError("rowIds", "required", "请指定要修改的真实镜头 ID")
	}
	if !storyboardagent.SharedAction(action) && len(ids) > 0 {
		if err := storyboardAdapter().ValidateRowIDs(rows, ids, "rowIds"); err != nil {
			return call, err
		}
	}
	for _, row := range rows {
		if row["locked"] == true && action != "unlock" && cloudAgentContainsString(ids, stringValue(row["id"])) {
			return call, cloudAgentFieldError("rowIds", "locked", fmt.Sprintf("镜头 %v 已锁定，请先请用户解锁或跳过", row["shotNumber"]))
		}
	}
	return normalizedStoryboardWriteCall(call, fields, action)
}

func storyboardWriteRowIDs(fields map[string]any, ids []string, action string) []string {
	for _, update := range creationMaps(fields["updates"]) {
		ids = append(ids, stringValue(update["rowId"]))
	}
	if action == "write_rows" {
		ids = append(ids, cloudAgentStrings(fields["removeRowIds"])...)
	}
	return ids
}

func normalizedStoryboardWriteCall(call cloudAgentCall, fields map[string]any, action string) (cloudAgentCall, error) {
	internal := storyboardCallFields(call, fields, "operationId", "storyboardRevision", "snapshotHash", "nodeId", "rowId", "rowIds", "patch", "updates", "newRows", "removeRowIds", "assets", "references", "referenceNodeIds", "outputMode", "outputNodeId")
	var args map[string]any
	_ = json.Unmarshal([]byte(internal.Function.Arguments), &args)
	if action == "lock" || action == "unlock" {
		args["action"] = "update"
		args["patch"] = map[string]any{"locked": action == "lock"}
	} else if action == "update" && fields["updates"] != nil {
		args["action"] = "batch_update"
	} else {
		args["action"] = action
	}
	if action == "update" {
		patches := []map[string]any{}
		if patch, ok := fields["patch"].(map[string]any); ok {
			patches = append(patches, patch)
		}
		for _, update := range creationMaps(fields["updates"]) {
			if patch, ok := update["patch"].(map[string]any); ok {
				patches = append(patches, patch)
			}
		}
		for _, patch := range patches {
			for key := range patch {
				if key == "locked" || key == "mediaReview" {
					return call, cloudAgentFieldError("patch."+key, "managed_field", "锁定请用 lock/unlock；媒体复核标记由画布管理")
				}
			}
		}
	}
	raw, _ := json.Marshal(args)
	internal.Function.Arguments = string(raw)
	return internal, nil
}
func requestStoryboardApproval(current *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, preview cloudAgentApprovalPreview, quoteHash string) {
	// Execution receives a clone with server freshness tokens injected. Bind
	// approval to the frozen public call so restart validation and CallHash
	// compare the same user-visible operation.
	call = state.Calls[state.CallIndex]
	state.Approval = &cloudAgentApproval{ID: fmt.Sprintf("%s-%d-%d", current.ID, state.Step, state.CallIndex), Call: call, CallHash: cloudAgentApprovalCallHash(call), Preview: preview, QuoteHash: quoteHash}
	current.Status = "waiting_approval"
	state.event(current.ID, "approval_requested", map[string]any{"approvalId": state.Approval.ID, "toolName": "storyboard", "arguments": json.RawMessage(call.Function.Arguments), "preview": preview, "text": preview.Description})
}

func (s *Service) executeCloudAgentStoryboardSplit(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, fields map[string]any, action string) error {
	rowIDs := cloudAgentStrings(fields["rowIds"])
	if err := cloudAgentSplitRowAndBudgetGate(state, action, rowIDs); err != nil {
		return s.recordStoryboardResult(run, state, call, nil, err)
	}
	orders, err := s.repo.BillingOrdersByTaskIDs(run.UserID, state.TaskIDs)
	if err != nil {
		return err
	}
	remaining := int64(math.Floor(state.Request.Budget.MaxCredits * float64(billing.CreditScale)))
	for _, order := range orders {
		remaining -= order.AmountMicrocredits
	}
	if remaining < 0 {
		return s.recordStoryboardResult(run, state, call, nil, kernel.BadAuthRequest("Agent 累计预算已耗尽"))
	}
	logical, channel, key, fallback, err := s.cloudAgentResolveSplitModelSelection(run, state, fields)
	if err != nil {
		return s.recordStoryboardResult(run, state, call, nil, err)
	}
	if logical != "" && (channel != "" || key != "") {
		return s.recordStoryboardResult(run, state, call, nil, cloudAgentFieldError("logicalModelId", "mutually_exclusive", "模型选择不能并用"))
	}
	config, _ := json.Marshal(map[string]any{"channelId": channel, "channelModelKey": key, "model": key})
	req := canvasapp.StoryboardSplitRequest{NodeID: stringValue(fields["nodeId"]), RowIDs: rowIDs, Request: stringValue(fields["request"]), ShotCount: int(previs.NumberValue(fields["shotCount"], 0)), ShotDurationSeconds: int(previs.NumberValue(fields["shotDurationSeconds"], 0)), LogicalModelID: logical, Config: config, ClientID: "cloud-agent", OperationID: cloudAgentID(run.UserID, fmt.Sprintf("storyboard:%s:%d:%s", run.ID, state.Step, call.ID))}
	approvalID := ""
	if state.Approval != nil {
		approvalID = state.Approval.ID
	}
	admission := &cpapp.Admission{ID: cloudAgentID(run.UserID, fmt.Sprintf("%s:task:%d", run.ID, len(state.TaskIDs))), MaxCharge: remaining, AgentRunID: run.ID, ApprovalID: approvalID}
	prepareStart := time.Now()
	ids := s.cloudAgentRunCorrelation(run)
	ctx := correlation.WithRequest(context.Background(), ids)
	plan, err := s.PrepareStoryboardSplit(ctx, run.UserID, state.Request.CanvasID, req, admission)
	log.Printf("agent storyboard split prepare: run=%s call=%s action=%s fallback=%t duration=%s err=%v", run.ID, call.ID, action, fallback, time.Since(prepareStart), err)
	if err != nil {
		return s.recordStoryboardResult(run, state, call, nil, err)
	}
	if state.Approval != nil {
		if err := s.VerifyStoryboardQuote(state.Approval.QuoteHash, plan.QuoteKey); err != nil {
			return s.recordStoryboardResult(run, state, call, nil, err)
		}
	}
	s.storageMu.Lock()
	commitStart := time.Now()
	err = s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, s.cloudAgentCommitStoryboardSplitMutation(run, state, call, action, req, plan, fallback))
	s.storageMu.Unlock()
	log.Printf("agent storyboard split commit: run=%s call=%s action=%s duration=%s err=%v", run.ID, call.ID, action, time.Since(commitStart), err)
	if err != nil {
		return s.recordStoryboardResult(run, state, call, nil, err)
	}
	s.wakeTaskDispatcher()
	return nil
}

// cloudAgentRunCorrelation 复用运行当前活跃任务绑定的 request/trace。
// 查不到时返回空 IDs，由日志层标记 correlation_missing，不在 app 内另生成。
func (s *Service) cloudAgentRunCorrelation(run *model.CloudAgentExecution) correlation.IDs {
	if run == nil {
		return correlation.IDs{}
	}
	task, err := s.repo.TaskForUser(run.UserID, stateTaskID(run))
	if err != nil || task == nil {
		return correlation.IDs{}
	}
	return correlation.IDs{RequestID: task.RequestID, TraceID: task.TraceID}
}

// stateTaskID 优先返回运行的活动任务，退回到媒体任务。
func stateTaskID(run *model.CloudAgentExecution) string {
	if run == nil {
		return ""
	}
	if run.ActiveTaskID != "" {
		return run.ActiveTaskID
	}
	return run.MediaTaskID
}

// cloudAgentSplitRowAndBudgetGate 校验拆镜入参形态与生成容量：resplit 必须带连续
// rowIds、split 不接受 rowIds，且本步待回执生成数与轮内生成预算都不能超限。
func cloudAgentSplitRowAndBudgetGate(state *cloudAgentRuntime, action string, rowIDs []string) error {
	if (action == "resplit" && len(rowIDs) == 0) || (action == "split" && len(rowIDs) > 0) {
		return cloudAgentFieldError("rowIds", "invalid_value", "resplit 必须指定连续镜头；split 不接受 rowIds")
	}
	if len(state.PendingGenerations) >= cloudAgentMaxPendingGenerations || (state.Request.Budget.MaxGenerationTasks > 0 && cloudAgentParentGenerationAllowance(state) <= 0) {
		return kernel.BadAuthRequest("本轮生成数量已达到上限，请等待已有任务完成或调整预算")
	}
	return nil
}

// cloudAgentResolveSplitModelSelection 解析拆镜的模型选择：selectionId 与显式
// logicalModelId/channel 三元组互斥，selectionId 展开成三元组。三种凭证完全
// 省略时回退本轮运行的系统渠道模型对——同一个模型对就是模型步骤用的写作
// 模型（cloud_agent_pi_model_step 的 config），必然存在且是文本模型；没有它的
// 运行连模型步都走不了，所以不给第三层兜底，缺渠道对时明确报错。
func (s *Service) cloudAgentResolveSplitModelSelection(run *model.CloudAgentExecution, state *cloudAgentRuntime, fields map[string]any) (string, string, string, bool, error) {
	logical, channel, key := "", "", ""
	fallback := false
	if legacy := firstCloudAgentLegacySelectionFieldIn(fields); legacy != "" {
		return "", "", "", fallback, cloudAgentModelQueryRequired(legacy, "该字段已不再是模型选择方式；请先调用 model_list，再把返回的 selectionId 原样传入，或省略选择使用本轮文本模型")
	}
	if token := stringValue(fields["selectionId"]); token != "" {
		selected, err := s.resolveCloudAgentSelectionID(run.UserID, token)
		if err != nil {
			return "", "", "", fallback, err
		}
		logical, channel, key = selected.LogicalModelID, selected.ChannelID, selected.ChannelModelKey
	} else {
		fallback = true
		channel, key = state.Request.ChannelID, state.Request.ChannelModelKey
		if channel == "" || key == "" {
			return "", "", "", fallback, kernel.InvalidModelSelection("本轮运行缺少系统渠道模型，无法回退拆镜；请重新发起运行或显式提供文本模型凭证")
		}
	}
	if err := s.cloudAgentAssertSplitModelCapability(channel, key, fallback); err != nil {
		return "", "", "", fallback, err
	}
	return logical, channel, key, fallback, nil
}

// cloudAgentAssertSplitModelCapability 把能力不匹配拦在任务准入之前：拆镜任务
// 固定 mode=text，图像/音频模型凭证即使过了 schema 也必然在 CreateTask 被拒，
// 提前报错才能让模型在下一步自纠（省略选择即回退本轮模型）。
func (s *Service) cloudAgentAssertSplitModelCapability(channelID, modelKey string, fallback bool) error {
	if channelID == "" || modelKey == "" {
		return nil
	}
	models, err := s.repo.ChannelModels(channelID, false)
	if err != nil {
		return err
	}
	for i := range models {
		item := &models[i]
		if item.ModelKey != modelKey {
			continue
		}
		if analytics.NormalizeCapability(item.Capability) == "text" {
			return nil
		}
		if fallback {
			return kernel.InvalidModelSelection(fmt.Sprintf("本轮运行的渠道模型 %s 能力是 %s，不支持文本拆镜；请确认写作模型，或显式提供文本模型凭证", modelKey, item.Capability))
		}
		return cloudAgentFieldError("selectionId", "capability_mismatch",
			fmt.Sprintf("拆镜使用文本模型：渠道模型 %s 的能力是 %s；请省略模型选择由服务端使用本轮文本模型，或改用文本模型凭证", modelKey, item.Capability))
	}
	return kernel.InvalidModelSelection(fmt.Sprintf("渠道模型 %s 不存在或已停用，无法用于拆镜；请省略模型选择由服务端使用本轮文本模型", modelKey))
}

// cloudAgentCommitStoryboardSplitMutation 在 Agent 存储事务里落地拆镜：首次执行
// 请求审批，已批准则提交计费任务并登记待回执生成。
func (s *Service) cloudAgentCommitStoryboardSplitMutation(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, action string, req canvasapp.StoryboardSplitRequest, plan *canvasapp.StoryboardSplitPlan, fallback bool) func(current *model.CloudAgentExecution, repo *repository.Repository) error {
	return func(current *model.CloudAgentExecution, repo *repository.Repository) error {
		if state.Request.PermissionMode == "request_approval" && state.Approval == nil {
			preview := cloudAgentApprovalPreview{Kind: "canvas_mutation", Title: "确认分镜拆镜", Description: fmt.Sprintf("从画布剧情和风格执行%s，预计费用 %.4f 积分；结果由服务端写回。", action, float64(plan.Result.Quote.AmountMicrocredits)/float64(billing.CreditScale))}
			requestStoryboardApproval(current, state, call, preview, plan.Result.Quote.QuoteHash)
			return cloudAgentSave(current, state)
		}
		if s.SubmitCanvasStoryboardInTx == nil {
			return canvasapp.ErrUnavailable
		}
		handle, err := s.SubmitCanvasStoryboardInTx(correlation.WithRequest(context.Background(), s.cloudAgentRunCorrelation(run)), repo, plan)
		if err != nil {
			return err
		}
		plan.Result.TaskID = handle.TaskID
		state.TaskIDs = append(state.TaskIDs, handle.TaskID)
		state.Generations++
		pending := cloudAgentPendingGeneration{TaskID: handle.TaskID, NodeID: req.NodeID, CallID: call.ID, Mode: "storyboard", Title: "分镜拆镜", SubmittedAt: time.Now().UTC()}
		batch, err := cloudAgentEnsureGenerationBatch(repo, run, state, handle.TaskID, req.NodeID, "storyboard", "分镜拆镜")
		if err != nil {
			return err
		}
		pending.BatchID = batch.ID
		state.PendingGenerations = append(state.PendingGenerations, pending)
		state.MediaTaskID = handle.TaskID
		state.event(run.ID, "generation_task_created", map[string]any{"toolName": "storyboard", "taskId": handle.TaskID, "nodeId": req.NodeID, "mode": "storyboard", "canvasId": state.Request.CanvasID})
		cloudAgentRecordToolResult(current, state, call, cloudAgentStoryboardSubmittedReceipt(&plan.Result, action, req.NodeID, len(state.PendingGenerations), fallback, batch.ID, batch.ExpectedTasks), nil)
		return cloudAgentSave(current, state)
	}
}

func cloudAgentStoryboardSubmittedReceipt(result *canvasapp.StoryboardSplitResult, action, nodeID string, pending int, fallback bool, batchID string, batchTasks int) map[string]any {
	next := "拆镜在后台执行；写回后会通过系统通知告知结果。需要结果后再继续时，先完成本轮提交并用 finish_run.continuation 声明续接条件，不要轮询 task_get"
	if fallback {
		next = "未传模型选择，服务端使用本轮运行的文本模型拆镜。" + next
	}
	return map[string]any{"status": "submitted", "taskSubmitted": true, "taskId": result.TaskID, "nodeId": nodeID, "action": action, "partial": result.Partial, "rowIds": result.RowIDs, "pendingGenerations": pending, "generationBatchId": batchID, "batchTaskCount": batchTasks, "modelFallback": fallback, "next": next}
}
func cloudAgentStoryboardMarkdown(result map[string]any) string {
	board, _ := result["storyboard"].(map[string]any)
	rows := creationMaps(board["rows"])
	lines := []string{"| 镜头 | rowId | 时长 | 景别 | 画面 | 台词 | 角色 | 锁定 | 待复核 |", "|---:|---|---:|---|---|---|---|---|---|"}
	cell := func(value any) string {
		if value == nil {
			return ""
		}
		text := fmt.Sprint(value)
		text = strings.ReplaceAll(text, "\r", "")
		text = strings.ReplaceAll(text, "\n", "<br>")
		return strings.ReplaceAll(text, "|", "\\|")
	}
	for _, row := range rows {
		lines = append(lines, fmt.Sprintf("| %s | %s | %s | %s | %s | %s | %s | %s | %s |", cell(row["shotNumber"]), cell(row["rowId"]), cell(row["durationSeconds"]), cell(row["shotSize"]), cell(row["plotDescription"]), cell(row["dialogue"]), cell(row["characters"]), cell(row["locked"]), cell(row["mediaReview"])))
	}
	return strings.Join(lines, "\n")
}

func cloudAgentResolveWorkflowIDs(userID, runID string, state *cloudAgentRuntime, call cloudAgentCall) (cloudAgentCall, error) {
	if call.Function.Name != "canvas_create_storyboard" && call.Function.Name != "canvas_create_character" && call.Function.Name != "canvas_edit_storyboard" {
		return call, nil
	}
	var fields map[string]json.RawMessage
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &fields); err != nil {
		return call, cloudAgentJSONArgumentError(err)
	}
	if call.Function.Name == "canvas_edit_storyboard" {
		var action string
		if err := json.Unmarshal(fields["action"], &action); err != nil {
			return call, cloudAgentJSONArgumentError(err)
		}
		if action == "append" || action == "append_rows" {
			// These inputs are checkpointed while approval is pending. Rebuild the
			// seed on restart without rewriting the original, schema-validated call.
			call.MutationID = cloudAgentID(userID, fmt.Sprintf("storyboard-append:%s:%s:%d:%s:%s", state.Request.CanvasID, runID, state.Step, state.LastStepTaskID, call.ID))
		}
		return call, nil
	}
	var id string
	if raw, exists := fields["nodeId"]; exists {
		if err := json.Unmarshal(raw, &id); err != nil {
			return call, cloudAgentJSONArgumentError(err)
		}
	}
	if id != "" {
		return call, nil
	}
	id = cloudAgentID(userID, fmt.Sprintf("%s:%s:%s:%d:%s:%s", call.Function.Name, state.Request.CanvasID, runID, state.Step, state.LastStepTaskID, call.ID))
	fields["nodeId"], _ = json.Marshal(id)
	raw, err := json.Marshal(fields)
	if err != nil {
		return call, err
	}
	call.Function.Arguments = string(raw)
	return call, nil
}
