package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/prompts"

	"yingce/backend/internal/model"
)

// cloudAgentExecutionOutput 只依赖运行的归属与 ID，不再要求一条根任务行。
//
// 迁移背景：阶段 2 之后的新 run 由 Go 直接创建（run + 预授权 + 不可变快照），
// **不再有根任务**，因此这里不能再从 *model.Task 取身份。旧 run 的调用方传
// 根任务的 ID 即可，语义完全不变（旧的 runID 就等于根任务 ID）。
func (s *Service) cloudAgentExecutionOutput(userID string, identity cloudAgentRunIdentity, initial cloudAgentState, options ...CloudAgentRunViewOptions) (*CloudAgentRun, error) {
	run, err := s.repo.CloudAgent(userID, identity.ID)
	if err != nil {
		return nil, err
	}
	state, stateErr := cloudAgentDecode(run)
	if stateErr != nil {
		// A terminal failed run must remain readable even if its durable runtime
		// blob was damaged. Do not invent permissions or approval state; expose
		// only the identity available from the original task input.
		state = cloudAgentRuntime{Request: initial.Request, ParentID: initial.ParentID, CreativeAnchor: initial.CreativeAnchor, Skills: initial.Skills, TaskIDs: []string{identity.ID}, Events: []CloudAgentEvent{}}
	}
	out := agentRunOutput(identity, initial)
	out.ConversationID = kernel.FirstNonEmpty(run.ConversationID, run.ID)
	out.Status = run.Status
	out.RuntimePhase, out.WaitKind, out.WaitID, out.WaitReason = run.RuntimePhase, run.WaitKind, run.WaitID, run.WaitReason
	out.Revision, out.CleanupPending, out.FailureMessage = run.Revision, run.CleanupPending, run.FailureMessage
	out.UpdatedAt = run.UpdatedAt
	view := CloudAgentRunViewOptions{}
	if len(options) > 0 {
		view = options[0]
	}
	// 事件已全量落库，运行详情只返回一页：默认是尾部窗口，sinceSeq 只取增量。
	// 四个位置字段与 events 一起返回，客户端据此判断"是否还有更早的记录"。
	out.Events = s.cloudAgentRunEventsForView(userID, run, &state, view.SinceSeq, view.EventLimit, view.FromStart)
	// EventSeqBase 必须与真正返回的这一页对齐（eventLimit 把它收窄时也一样），
	// 不变量 events[i].seq == eventSeqBase + i + 1 才成立。页为空时退回窗口水位：
	// 那时没有"首条事件"，但仍然要能说明窗口在整条日志里的位置。
	out.EventSeqBase = state.EventSeqBase
	if len(out.Events) > 0 {
		out.EventSeqBase = out.Events[0].Seq - 1
	}
	out.EventCount = s.cloudAgentRunEventCount(userID, run, &state)
	if len(out.Events) > 0 {
		out.LatestSeq = out.Events[len(out.Events)-1].Seq
	}
	if view.SinceSeq == 0 && !view.FromStart && len(out.Events) < out.EventCount {
		out.EventsTruncated = true
	}
	out.Approval = cloudAgentApprovalOutput(state.Approval)
	if cloudAgentRunTerminal(run.Status) {
		out.Approval = nil
	}
	out.Step = state.Step
	out.PendingDirectorPreview = cloudAgentPendingDirectorPreview(run, &state)
	out.SkillRuntimeMode = kernel.FirstNonEmpty(state.SkillRuntimeMode, cloudAgentSkillRuntimeLegacy)
	if stateErr == nil && state.ActiveTaskID != "" && (run.Status == "running" || run.Status == "queued") {
		active, err := s.repo.TaskForUser(userID, state.ActiveTaskID)
		if err != nil {
			return nil, err
		}
		if message := cloudAgentRunActiveMessage(&state, active); message != nil {
			out.ActiveMessage = message
		}
	}
	out.Skills = cloudAgentRunPublicSkills(state.Skills)
	orders, err := s.repo.BillingOrdersByTaskIDs(userID, state.TaskIDs)
	if err != nil {
		return nil, err
	}
	out.SpentCredits = cloudAgentRunSpentCredits(out.SpentCredits, orders)
	return out, nil
}

func cloudAgentPendingDirectorPreview(run *model.CloudAgentExecution, state *cloudAgentRuntime) *CloudAgentPendingDirectorPreview {
	if run == nil || state == nil {
		return nil
	}
	return cloudAgentPendingDirectorPreviewFields(run, state.DirectorPreview)
}

func cloudAgentPendingDirectorPreviewFields(run *model.CloudAgentExecution, preview *cloudAgentDirectorPreview) *CloudAgentPendingDirectorPreview {
	if run == nil || preview == nil || run.WaitKind != cloudAgentDirectorPreviewWaitKind || run.WaitID != preview.RequestID || cloudAgentRunTerminal(run.Status) {
		return nil
	}
	if !time.Now().UTC().Before(preview.Deadline) {
		return nil
	}
	return &CloudAgentPendingDirectorPreview{
		RunID: run.ID, ConversationID: kernel.FirstNonEmpty(run.ConversationID, run.ID), CanvasID: preview.CanvasID, Title: run.Title,
		NodeID: preview.NodeID, SceneID: preview.SceneID, ShotID: preview.ShotID, RequestID: preview.RequestID,
		Duration: preview.Duration, FPS: preview.FPS, Deadline: preview.Deadline,
	}
}

func cloudAgentRunActiveMessage(state *cloudAgentRuntime, active *model.Task) map[string]string {
	draft := state.ActiveTextDraft
	if draft == "" {
		// Legacy runs have no runtime draft; keep their task-level replay
		// value visible while new runs use the CAS-updated runtime source.
		draft = active.TextDraft
	}
	if draft == "" {
		return nil
	}
	return map[string]string{"messageId": active.ID, "text": draft}
}

func cloudAgentRunPublicSkills(skills []cloudAgentSkill) []cloudAgentSkill {
	out := make([]cloudAgentSkill, 0, len(skills))
	for _, skill := range skills {
		skill.Instruction = ""
		skill.Files = nil
		skill.NativeFiles = nil
		out = append(out, skill)
	}
	return out
}

// cloudAgentRunSpentCredits adds settled amounts onto spent. The orders map has
// no stable order, so it adds onto the caller's running total exactly as the
// original loop added onto out.SpentCredits.
func cloudAgentRunSpentCredits(spent float64, orders map[string]model.BillingOrder) float64 {
	for _, order := range orders {
		// AmountMicrocredits is the reservation/quote, not necessarily the amount
		// finally charged. A run can reserve 100000 microcredits and settle at
		// 100000 microcredits (= 0.1 credits), or be refunded altogether. Never
		// expose the reservation as spend, otherwise the Agent claims a charge
		// that did not happen and budget/usage copy diverges from billing.
		if order.Status == model.BillingStatusSettled {
			spent += float64(order.ActualAmountMicrocredits) / float64(billing.CreditScale)
		}
	}
	return spent
}

func compactCloudAgentContext(request *canonicalAgentRequest, budget cloudAgentContextBudget) bool {
	if request == nil {
		return false
	}
	tokens, err := cloudAgentRequestEstimatedTokens(request)
	if err != nil || tokens < budget.CompactAtTokens {
		return false
	}
	// Retain the latest complete tool turn. Never remove call/result envelopes,
	// user instructions, call arguments or write receipts to fabricate a summary.
	cut := len(request.Messages) - 1
	for cut > 0 && stringField(request.Messages[cut], "role") == "tool" {
		cut--
	}
	changed := false
	for _, message := range request.Messages[:max(0, cut)] {
		if cloudAgentCompactToolMessage(message) {
			changed = true
		}
	}
	return changed
}

// cloudAgentCompactToolMessage replaces one historical tool result with its
// structured facts when that makes the message shorter.
func cloudAgentCompactToolMessage(message map[string]any) bool {
	if stringField(message, "role") != "tool" {
		return false
	}
	var result map[string]any
	if json.Unmarshal([]byte(stringField(message, "content")), &result) != nil || result["contextCompacted"] == true {
		return false
	}
	// Only omit re-readable bodies. Preserve IDs, errors, generation status,
	// approvals and all other structured facts verbatim.
	omitted := false
	if nodes, ok := result["nodes"].([]any); ok {
		if facts := cloudAgentCompactedNodeFacts(nodes); len(facts) > 0 {
			result["observedFacts"] = facts
		}
	}
	for _, key := range []string{"content", "nodes"} {
		if _, exists := result[key]; exists {
			delete(result, key)
			omitted = true
		}
	}
	if !omitted {
		return false
	}
	result["contextCompacted"] = true
	result["guidance"] = "历史读取正文已移出模型上下文；需要时重新读取。保留的历史状态不是当前状态，也不是执行授权，不得据此重复提交生成。"
	body, err := json.Marshal(result)
	if err != nil || len(body) >= len(stringField(message, "content")) {
		return false
	}
	message["content"] = string(body)
	return true
}

func cloudAgentCompactedNodeFacts(nodes []any) []map[string]any {
	facts := make([]map[string]any, 0, len(nodes))
	for _, value := range nodes {
		if node, ok := value.(map[string]any); ok {
			fact := map[string]any{"nodeId": node["id"]}
			for _, key := range []string{"generation", "generationDraft", "outputReference"} {
				if value, exists := node[key]; exists {
					fact[key] = value
				}
			}
			if len(fact) > 1 {
				facts = append(facts, fact)
			}
		}
	}
	return facts
}

func validateCloudAgentRuntime(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	if run == nil || state == nil {
		return errors.New("Agent runtime state is missing")
	}
	if run.ID == "" {
		// Package-level tool tests use an in-memory runtime without a durable
		// execution identity. Durable rows are always validated below.
		return nil
	}
	for _, check := range []func(*model.CloudAgentExecution, *cloudAgentRuntime) error{
		validateCloudAgentRuntimeRequest,
		validateCloudAgentRuntimeCounters,
		validateCloudAgentRuntimeCursor,
		validateCloudAgentRuntimeTaskHistory,
		validateCloudAgentRuntimeAutoMedia,
		validateCloudAgentRuntimeEvents,
		validateCloudAgentRuntimeCalls,
		validateCloudAgentRuntimeApproval,
	} {
		if err := check(run, state); err != nil {
			return err
		}
	}
	return validateCloudAgentMediaBatch(state)
}

func validateCloudAgentRuntimeRequest(_ *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	if agentTaskProjectID(state.Request) == "" || state.Request.Prompt == "" || state.Request.PermissionMode == "" {
		return errors.New("Agent runtime request is incomplete")
	}
	// 运行中可以切换权限，但预算按开局请求校验（例如自动执行开局带生成预算、中途收紧为只读）。
	startRequest := state.Request
	startRequest.PermissionMode = cloudAgentStartPermissionMode(state)
	if err := validateCloudAgentRequest(&startRequest); err != nil {
		return fmt.Errorf("invalid Agent runtime request: %w", err)
	}
	if !cloudAgentValidPermissionMode(state.Request.PermissionMode) {
		return errors.New("Agent runtime permission mode is invalid")
	}
	return validateCloudAgentPolicySnapshotStructure(state.Policy)
}

func validateCloudAgentRuntimeAutoMedia(_ *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	if state.AutoPreparedMedia == nil {
		return nil
	}
	if state.AutoPreparedCallHash == "" || state.CallIndex < 0 || state.CallIndex >= len(state.Calls) {
		return errors.New("Agent runtime auto media preparation is invalid")
	}
	current := state.Calls[state.CallIndex]
	if current.Function.Name != "generate_media" {
		return errors.New("Agent runtime auto media preparation is not attached to a media call")
	}
	if state.AutoPreparedCallHash != cloudAgentApprovalCallHash(current) {
		return errors.New("Agent runtime auto media preparation does not match current call")
	}
	return nil
}

func validateCloudAgentExecutionPolicy(state *cloudAgentRuntime) error {
	return validateCloudAgentPolicySnapshot(state.Policy)
}

func validateCloudAgentPolicySnapshot(snapshot cloudAgentPolicySnapshot) error {
	if err := validateCloudAgentPolicySnapshotStructure(snapshot); err != nil {
		return err
	}
	if snapshot.CompilerVersion != cloudAgentCompilerVersion {
		return errors.New("Agent runtime policy compiler is unsupported")
	}
	if snapshot.CapabilitySetVersion != cloudAgentCapabilitySetVersion {
		return errors.New("Agent runtime capability contract is unsupported")
	}
	if !validCloudAgentReasoningMode(snapshot.ReasoningMode) {
		return errors.New("Agent runtime reasoning mode is invalid")
	}
	system, media, err := prompts.LoadAgentPolicies()
	if err != nil {
		return fmt.Errorf("load Agent runtime policies: %w", err)
	}
	general, err := prompts.LoadAgentGeneralPolicy()
	if err != nil {
		return fmt.Errorf("load general Agent policy: %w", err)
	}
	systemMatches := snapshot.SystemPolicyID == system.ID && snapshot.SystemPolicyVersion == system.Version && snapshot.SystemPolicyHash == system.Hash
	generalMatches := snapshot.CompilerVersion == cloudAgentCompilerVersion &&
		snapshot.SystemPolicyID == general.ID && snapshot.SystemPolicyVersion == general.Version && snapshot.SystemPolicyHash == general.Hash
	// P3 兼容窗口：允许已开启 Profile 提示的词合同恢复运行；默认部署不会产生这类快照。
	profileMatches := cloudAgentPolicySnapshotMatchesProfile(snapshot)
	if (!systemMatches && !generalMatches && !profileMatches) || snapshot.MediaPolicyID != media.ID || snapshot.MediaPolicyVersion != media.Version {
		return errors.New("Agent runtime policy version is unsupported")
	}
	// An existing run keeps its admitted prompt and tool schema. Never resume it
	// against changed policies or capabilities under an unchanged version label.
	if snapshot.MediaPolicyHash != media.Hash || snapshot.CapabilitySetHash != cloudAgentCapabilitySetHash() {
		return errors.New("Agent runtime policy or capability contract has changed")
	}
	return nil
}

func cloudAgentPolicySnapshotMatchesProfile(snapshot cloudAgentPolicySnapshot) bool {
	registry := defaultAgentProfiles()
	if registry == nil {
		return false
	}
	for _, compiled := range registry.All() {
		if snapshot.SystemPolicyID == compiled.Profile.ID && snapshot.SystemPolicyVersion == compiled.Profile.Version &&
			snapshot.SystemPolicyHash == compiled.ProfileHash {
			return true
		}
	}
	return false
}

func cloudAgentCheckpointValidation(state *cloudAgentRuntime) agentruntime.CheckpointValidation {
	view := agentruntime.CheckpointValidation{
		Step: state.Step, Generations: state.Generations, VideoSeconds: state.VideoSeconds, ImageInspectCalls: state.ImageInspectCalls, ReadToolCalls: state.ReadToolCalls,
		CallLimits:         agentruntime.CallLimits{ToolCallsPerStep: state.CallLimits.ToolCallsPerStep, ReadCallsPerRun: state.CallLimits.ReadCallsPerRun, StepsPerRun: state.CallLimits.StepsPerRun, MutationCallsPerStep: state.CallLimits.MutationCallsPerStep},
		ImageInspectCounts: state.ImageInspectCounts, ImageInspectionReads: state.ImageInspectionReads, ToolReadReplays: state.ToolReadReplays,
		Budget: cloudAgentRequestValidation(&state.Request).Budget, CallIndex: state.CallIndex, ToolAttemptLimit: cloudAgentToolAttemptLimit,
		HistoryIncludesCurrent: state.HistoryIncludesCurrent, CanonicalMessages: len(state.Canonical.Messages), TextHistory: len(state.TextHistory),
		TaskIDs: state.TaskIDs, ActiveTaskID: state.ActiveTaskID, MediaTaskID: state.MediaTaskID,
	}
	view.Calls = make([]agentruntime.ValidationCall, len(state.Calls))
	for i, c := range state.Calls {
		view.Calls[i] = cloudAgentValidationCall(c)
	}
	view.ToolRepairs = make(map[string]agentruntime.ValidationRepair, len(state.ToolRepairs))
	for name, repair := range state.ToolRepairs {
		view.ToolRepairs[name] = agentruntime.ValidationRepair{Attempt: repair.Attempt, GroupID: repair.GroupID}
	}
	for _, item := range state.PendingGenerations {
		view.PendingGenerations = append(view.PendingGenerations, agentruntime.ValidationPendingTask{TaskID: item.TaskID})
	}
	if state.Approval != nil {
		view.Approval = &agentruntime.ValidationApproval{ID: state.Approval.ID, Decision: state.Approval.Decision, Call: cloudAgentValidationCall(state.Approval.Call)}
	}
	return view
}

func cloudAgentValidationCall(call cloudAgentCall) agentruntime.ValidationCall {
	result := agentruntime.ValidationCall{ID: call.ID}
	result.Function.Name = call.Function.Name
	result.Function.Arguments = call.Function.Arguments
	return result
}

func cloudAgentValidationExecution(run *model.CloudAgentExecution) *agentruntime.ValidationExecution {
	return &agentruntime.ValidationExecution{ID: run.ID, Engine: run.Engine}
}

func validateCloudAgentRuntimeCounters(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	view := cloudAgentCheckpointValidation(state)
	return agentruntime.ValidateCloudAgentRuntimeCounters(nil, &view)
}

func validateCloudAgentRuntimeHistoryCounts(state *cloudAgentRuntime) error {
	view := cloudAgentCheckpointValidation(state)
	return agentruntime.ValidateCloudAgentRuntimeHistoryCounts(&view)
}

func validateCloudAgentRuntimeCursor(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	view := cloudAgentCheckpointValidation(state)
	return agentruntime.ValidateCloudAgentRuntimeCursor(nil, &view, func() error { return validateCloudAgentRuntimeEnvironmentConflicts(state) })
}

func validateCloudAgentRuntimeTaskHistory(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	view := cloudAgentCheckpointValidation(state)
	return agentruntime.ValidateCloudAgentRuntimeTaskHistory(nil, &view, cloudAgentAwaitingFirstStep(state), func() error { return cloudAgentFirstStepWaitError(state) })
}

func validateCloudAgentRuntimeEvents(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	view := agentruntime.CheckpointValidation{DecisionsPresent: state.Decisions != nil, EventsPresent: state.Events != nil, EventSeqBase: state.EventSeqBase, EventWindowLimit: cloudAgentEventWindowSanityLimit, EventPayloadLimit: cloudAgentEventPayloadLimitBytes}
	for _, event := range state.Events {
		view.Events = append(view.Events, agentruntime.ValidationEvent{RunID: event.RunID, EventID: event.EventID, Type: event.Type, Seq: event.Seq, PayloadPresent: event.Payload != nil, CreatedAtZero: event.CreatedAt.IsZero()})
	}
	return agentruntime.ValidateCloudAgentRuntimeEvents(cloudAgentValidationExecution(run), &view, func(index int) (json.RawMessage, error) { return json.Marshal(state.Events[index].Payload) })
}

func validateCloudAgentRuntimeCalls(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	view := cloudAgentCheckpointValidation(state)
	return agentruntime.ValidateCloudAgentRuntimeCalls(cloudAgentValidationExecution(run), &view, func(index int) bool { return piHasRejectedArgumentState(state, index) })
}

func validateCloudAgentRuntimeApproval(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	view := cloudAgentCheckpointValidation(state)
	return agentruntime.ValidateCloudAgentRuntimeApproval(nil, &view)
}

func cloudAgentPolicyValidation(snapshot cloudAgentPolicySnapshot) agentruntime.PolicyValidation {
	return agentruntime.PolicyValidation{SystemPolicyID: snapshot.SystemPolicyID, SystemPolicyVersion: snapshot.SystemPolicyVersion, SystemPolicyHash: snapshot.SystemPolicyHash, MediaPolicyID: snapshot.MediaPolicyID, MediaPolicyVersion: snapshot.MediaPolicyVersion, MediaPolicyHash: snapshot.MediaPolicyHash, CapabilitySetVersion: snapshot.CapabilitySetVersion, CapabilitySetHash: snapshot.CapabilitySetHash, ReasoningMode: snapshot.ReasoningMode, CompilerVersion: snapshot.CompilerVersion}
}

func validateCloudAgentPolicySnapshotStructure(snapshot cloudAgentPolicySnapshot) error {
	return agentruntime.ValidateCloudAgentPolicySnapshotStructure(cloudAgentPolicyValidation(snapshot))
}

var cloudAgentSHA256 = agentruntime.CloudAgentSHA256

var cloudAgentContainsString = agentruntime.CloudAgentContainsString
