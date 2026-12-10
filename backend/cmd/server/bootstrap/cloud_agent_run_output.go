package bootstrap

import (
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"strings"
	"time"
	"yingce/backend/internal/agent/conversation"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessionconversation"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/canvas/agentadapter/readprojection"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/prompts"
	"yingce/backend/internal/repository"
)

func (s *Host) cloudAgentExecutionOutput(userID string, identity cloudAgentRunIdentity, initial cloudAgentState, options ...CloudAgentRunViewOptions) (*CloudAgentRun, error) {
	run, err := s.repo.CloudAgent(userID, identity.ID)
	if err != nil {
		return nil, err
	}
	state, stateErr := cloudAgentDecode(run)
	if stateErr != nil {
		state = cloudAgentRuntime{Request: initial.Request, ParentID: initial.ParentID, CreativeAnchor: initial.CreativeAnchor, Skills: initial.Skills, TaskIDs: []string{identity.ID}, Events: []cloudAgentEvent{}}
	}
	out, err := agentRunOutput(identity, initial)
	if err != nil {
		return nil, err
	}
	out.ConversationID = kernel.FirstNonEmpty(run.ConversationID, run.ID)
	out.Status = run.Status
	out.RuntimePhase, out.WaitKind, out.WaitID, out.WaitReason = run.RuntimePhase, run.WaitKind, run.WaitID, run.WaitReason
	out.Revision, out.CleanupPending, out.FailureMessage = run.Revision, run.CleanupPending, run.FailureMessage
	out.UpdatedAt = run.UpdatedAt
	view := CloudAgentRunViewOptions{}
	if len(options) > 0 {
		view = options[0]
	}
	out.Events, err = sessionEventValues(s.cloudAgentRunEventsForView(userID, run, &state, view.SinceSeq, view.EventLimit, view.FromStart))
	if err != nil {
		return nil, err
	}
	out.SetEventPage(state.EventSeqBase, s.cloudAgentRunEventCount(userID, run, &state), view)
	if approval := cloudAgentApprovalOutput(state.Approval); approval != nil {
		out.Approval, err = json.Marshal(approval)
		if err != nil {
			return nil, err
		}
	}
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
	out.Skills, err = cloudAgentPublicSkillValues(cloudAgentRunPublicSkills(state.Skills))
	if err != nil {
		return nil, err
	}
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
func cloudAgentPendingDirectorPreviewFields(run *model.CloudAgentExecution, preview *canvasruntime.DirectorPreview) *CloudAgentPendingDirectorPreview {
	if run == nil || preview == nil || run.WaitKind != canvasruntime.DirectorPreviewWaitKind || run.WaitID != preview.RequestID || cloudAgentRunTerminal(run.Status) {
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
	return agentruntime.ActiveRunMessage(active.ID, state.ActiveTextDraft, active.TextDraft)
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
func cloudAgentRunSpentCredits(spent float64, orders map[string]model.BillingOrder) float64 {
	values := make([]agentruntime.CreditOrder, 0, len(orders))
	for _, order := range orders {
		values = append(values, agentruntime.CreditOrder{Settled: order.Status == model.BillingStatusSettled, ActualMicrocredits: order.ActualAmountMicrocredits})
	}
	return agentruntime.SpentCredits(spent, values, billing.CreditScale)
}
func compactCloudAgentContext(request *canonicalAgentRequest, budget cloudAgentContextBudget) bool {
	if request == nil {
		return false
	}
	tokens, err := cloudAgentRequestEstimatedTokens(request)
	if err != nil || tokens < budget.CompactAtTokens {
		return false
	}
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
func cloudAgentCompactToolMessage(message map[string]any) bool {
	raw, err := json.Marshal(message)
	if err != nil {
		return false
	}
	next, changed, err := mediaflow.CompactHistoricalToolReceipt(raw)
	if err != nil || !changed {
		return false
	}
	var updated map[string]any
	if json.Unmarshal(next, &updated) != nil {
		return false
	}
	// Preserve the original message identity used by canonical aliases.
	message["content"] = updated["content"]
	return true
}
func cloudAgentCompactedNodeFacts(nodes []any) []map[string]any {
	raw, err := json.Marshal(nodes)
	if err != nil {
		return nil
	}
	facts, err := mediaflow.CompactedNodeFacts(raw)
	if err != nil {
		return nil
	}
	var result []map[string]any
	if json.Unmarshal(facts, &result) != nil {
		return nil
	}
	return result
}
func validateCloudAgentRuntime(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	if run == nil || state == nil {
		return errors.New("Agent runtime state is missing")
	}
	if run.ID == "" {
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
	if state.AutoPreparedCallHash != canvasruntime.ApprovalCallHash(current) {
		return errors.New("Agent runtime auto media preparation does not match current call")
	}
	return nil
}
func validateCloudAgentExecutionPolicy(state *cloudAgentRuntime) error {
	return validateCloudAgentPolicySnapshot(state.Policy)
}
func validateCloudAgentPolicySnapshot(snapshot cloudAgentPolicySnapshot) error {
	view := cloudAgentPolicyValidation(snapshot)
	if err := agentruntime.ValidatePolicyHeader(view, cloudAgentCompilerVersion, canvasruntime.CapabilitySetVersion); err != nil {
		return err
	}
	system, media, err := prompts.LoadAgentPolicies()
	if err != nil {
		return fmt.Errorf("load Agent runtime policies: %w", err)
	}
	general, err := prompts.LoadAgentGeneralPolicy()
	if err != nil {
		return fmt.Errorf("load general Agent policy: %w", err)
	}
	return agentruntime.ValidatePolicyCompatibility(view, agentruntime.CurrentPolicy{
		Compiler: cloudAgentCompilerVersion, CapabilityVersion: canvasruntime.CapabilitySetVersion, CapabilityHash: canvasruntime.CapabilitySetHash(),
		System:  agentruntime.PolicyIdentity{ID: system.ID, Version: system.Version, Hash: system.Hash},
		General: agentruntime.PolicyIdentity{ID: general.ID, Version: general.Version, Hash: general.Hash},
		Media:   agentruntime.PolicyIdentity{ID: media.ID, Version: media.Version, Hash: media.Hash}, Profiles: cloudAgentCurrentPolicyProfiles(),
	})
}
func cloudAgentCurrentPolicyProfiles() []agentruntime.PolicyIdentity {
	registry := defaultAgentProfiles()
	if registry == nil {
		return nil
	}
	profiles := make([]agentruntime.PolicyIdentity, 0)
	for _, compiled := range registry.All() {
		profiles = append(profiles, agentruntime.PolicyIdentity{ID: compiled.Profile.ID, Version: compiled.Profile.Version, Hash: compiled.ProfileHash})
	}
	return profiles
}
func cloudAgentPolicySnapshotMatchesProfile(snapshot cloudAgentPolicySnapshot) bool {
	return agentruntime.MatchesPolicyProfile(cloudAgentPolicyValidation(snapshot), cloudAgentCurrentPolicyProfiles())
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

type CloudAgentConversation = sessionconversation.Conversation
type AgentConversationSelector = agentruntime.AgentConversationSelector
type CloudAgentConversationPage = sessionconversation.Page
type CloudAgentConversationRunPage = sessionconversation.RunPage

func cloudAgentHistoryCursor(value string, limit int) (*repository.CloudAgentHistoryCursor, error) {
	cursor, err := sessionconversation.DecodeCursor(value, limit)
	if err != nil || cursor == nil {
		return nil, err
	}
	return &repository.CloudAgentHistoryCursor{CreatedAt: cursor.CreatedAt, ID: cursor.ID}, nil
}
func encodeCloudAgentHistoryCursor(run model.CloudAgentExecution) string {
	return sessionconversation.EncodeCursor(run)
}
func (s *Host) CloudAgentConversations(userID, canvasID, before string, limit int) (*CloudAgentConversationPage, error) {
	return s.ScopedCloudAgentConversations(userID, AgentConversationSelector{Scope: AgentBusinessScope{Type: "canvas", ID: canvasID}}, before, limit)
}
func (s *Host) agentConversationBinding(userID string, selector AgentConversationSelector) (model.AgentConversationBinding, error) {
	var definition AgentDefinition
	return sessionconversation.ResolveBinding(sessionconversation.BindingPorts{
		Normalize: s.NormalizeAgentConversationSelector,
		Definition: func(business, id string) (sessionconversation.BindingDefinition, error) {
			var err error
			definition, err = s.ResolveAgentDefinition(business, id)
			return sessionconversation.BindingDefinition{ID: definition.ID, ReadOnly: definition.ReadOnly}, err
		},
		Authorize: func(userID string, req CloudAgentRequest) error {
			_, err := s.authorizeAgentDefinition(definition, userID, req)
			return err
		},
	}, userID, selector)
}
func (s *Host) RequireAgentTargetScope(userID, id string, conversation bool, selector AgentConversationSelector) error {
	if s == nil || s.AgentSessionHistory == nil {
		return sessionconversation.ErrUnavailable
	}
	return s.AgentSessionHistory.RequireTarget(userID, id, conversation, selector)
}
func (s *Host) ScopedCloudAgentConversations(userID string, selector AgentConversationSelector, before string, limit int) (*CloudAgentConversationPage, error) {
	if s == nil || s.AgentSessionHistory == nil {
		return nil, sessionconversation.ErrUnavailable
	}
	return s.AgentSessionHistory.Conversations(userID, selector, before, limit)
}
func (s *Host) ArchiveCloudAgentConversation(userID, conversationID string) error {
	if s == nil || s.AgentSessionHistory == nil {
		return sessionconversation.ErrUnavailable
	}
	return s.AgentSessionHistory.Archive(userID, conversationID)
}
func (s *Host) CloudAgentConversationRuns(userID, conversationID, after string, limit int) (*CloudAgentConversationRunPage, error) {
	if s == nil || s.AgentSessionHistory == nil {
		return nil, sessionconversation.ErrUnavailable
	}
	return s.AgentSessionHistory.Runs(userID, conversationID, after, limit)
}

func (s *Host) cloudAgentConversationCreateRequest(run *model.CloudAgentExecution, state *cloudAgentRuntime, args cloudAgentConversationCreateArgs, name, prompt string) (CloudAgentRequest, error) {
	if state == nil || run == nil {
		return CloudAgentRequest{}, sessionconversation.ErrUnavailable
	}
	return sessionconversation.CreateRequest(cloudAgentFocusResolver{s}, run.UserID, run.ID, state.Request, args, name, prompt)
}
func cloudAgentConversationSelectModel(req *CloudAgentRequest, args cloudAgentConversationCreateArgs) {
	sessionconversation.SelectModel(req, args)
}
func cloudAgentConversationMessageText(raw string) (string, error) {
	text, err := conversation.MessageText(raw)
	if err != nil {
		return "", kernel.BadAuthRequest(err.Error())
	}
	return text, nil
}

const AgentSDKContractVersion = agentruntime.SDKContractVersion

type AgentBusinessScope = agentruntime.BusinessScope
type AgentRuleSnapshot = agentruntime.RuleSnapshot

var cloudAgentID = agentruntime.ExecutionID

func cloudAgentFingerprint(req CloudAgentRequest, parent string) string {
	return agentruntime.Fingerprint(req, parent)
}
func agentBusinessScope(req CloudAgentRequest) AgentBusinessScope {
	return agentruntime.BusinessScopeFor(req)
}
func validateAgentBusinessScope(req *CloudAgentRequest) error {
	return agentruntime.ValidateBusinessScope(req)
}
func validAgentScopedRequest(req *CloudAgentRequest) bool {
	return agentruntime.ValidScopedRequest(req)
}
func agentSDKAdmissionEnabled(req CloudAgentRequest) error {
	return agentruntime.SDKAdmissionEnabled(req)
}
func agentTaskProjectID(req CloudAgentRequest) string { return agentruntime.TaskProjectID(req) }
func agentIdempotencyConflict(message string) error   { return agentruntime.IdempotencyConflict(message) }
func validateCloudAgentRequestModelIDs(req *CloudAgentRequest) error {
	return agentruntime.ValidateRequestModelIDs(req)
}
func validateCloudAgentRequestModelRoute(req *CloudAgentRequest) error {
	return agentruntime.ValidateRequestModelRoute(req)
}
func validateCloudAgentRequestBudgetBounds(req *CloudAgentRequest) error {
	return agentruntime.ValidateRequestBudgetBounds(req)
}
func validateCloudAgentRequestSkills(req *CloudAgentRequest) error {
	return agentruntime.ValidateRequestSkills(req)
}
func validateCloudAgentRequest(req *CloudAgentRequest) error {
	if req == nil {
		return kernel.BadAuthRequest("请求不能为空")
	}
	for _, check := range []func(*CloudAgentRequest) error{
		validateAgentBusinessScope,
		validateCloudAgentRequestBasics,
		validateCloudAgentRequestModelIDs,
		validateCloudAgentRequestFocus,
		validateCloudAgentRequestModelRoute,
		validateCloudAgentRequestBudgetBounds,
		validateCloudAgentRequestSkills,
		validateCloudAgentRequestScope,
	} {
		if err := check(req); err != nil {
			return err
		}
	}
	return nil
}
func validateCloudAgentRequestBasics(req *CloudAgentRequest) error {
	return agentruntime.ValidateRequestBasics(req)
}
func validateCloudAgentRequestFocus(req *CloudAgentRequest) error {
	view := canvasruntime.RequestContextValidation{ReasoningMode: req.ReasoningMode, ReasoningModeValid: validCloudAgentReasoningMode(req.ReasoningMode), FocusNodeIDs: req.FocusNodeIDs, ContextScope: req.ContextScope, MaxCredits: req.Budget.MaxCredits}
	err := canvasruntime.ValidateCloudAgentRequestFocus(&view)
	req.FocusNodeIDs = view.FocusNodeIDs
	req.ContextScope = view.ContextScope
	return err
}
func validateCloudAgentRequestScope(req *CloudAgentRequest) error {
	view := canvasruntime.RequestContextValidation{ReasoningMode: req.ReasoningMode, ReasoningModeValid: validCloudAgentReasoningMode(req.ReasoningMode), FocusNodeIDs: req.FocusNodeIDs, ContextScope: req.ContextScope, MaxCredits: req.Budget.MaxCredits}
	err := canvasruntime.ValidateCloudAgentRequestScope(&view)
	req.FocusNodeIDs = view.FocusNodeIDs
	req.ContextScope = view.ContextScope
	return err
}
func cloudAgentRequestValidation(req *CloudAgentRequest) agentruntime.RequestValidation {
	return agentruntime.RequestValidationFor(req)
}
func cloudAgentParentDefinitionMismatch(capabilities *AgentCapabilitySnapshot, id string) bool {
	return capabilities != nil && capabilities.DefinitionID != id
}

type cloudAgentRunScope struct {
	Workspace             *WorkspaceSnapshot
	Skills                []cloudAgentSkill
	ConversationID        string
	ParentID              string
	Prepared              *repository.CloudAgentAdmission
	PresetLookupSnapshots []cloudAgentSkill
	SkillMountParentID    string
	ConversationFacts     *cloudAgentConversationFacts
}

func (s *Host) checkCloudAgentRunRequest(draft *cloudAgentRunDraft) error {
	draft.req.PresetTools, draft.req.PresetSkills, draft.req.PresetNote = nil, nil, ""
	if draft.req.Workflow == "image_to_director" {
		return kernel.BadAuthRequest("图片转导演台工作流已下线：请在图片工具栏使用「生成预演台」，或让 Agent 调用 director 工具")
	}
	if err := validateCloudAgentRequest(&draft.req); err != nil {
		return err
	}
	if draft.userID == "" {
		return kernel.Unauthorized("请先登录")
	}
	definition, err := s.ResolveAgentDefinition(agentBusinessScope(draft.req).Type, draft.req.AgentDefinitionID)
	if err != nil {
		return err
	}
	draft.definition = definition
	draft.req.ReadOnlyProfile = definition.ReadOnly
	canvas, err := s.authorizeAgentDefinition(definition, draft.userID, draft.req)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return kernel.NotFound("画布不存在或尚未保存到服务端，请先完成画布同步")
		}
		return err
	}
	draft.canvas = canvas
	return nil
}

type cloudAgentFocusResolver struct{ svc *Host }

func (r cloudAgentFocusResolver) ResolveFocusTitles(userID, scopeID string, titles []string) ([]string, error) {
	if r.svc == nil {
		return nil, sessionconversation.ErrUnavailable
	}
	return r.svc.cloudAgentResolveConversationFocusTitles(userID, scopeID, titles)
}

type cloudAgentConversationCreateArgs = sessionconversation.CreateArgs

// Raw codecs preserve the existing skill objects and fail instead of dropping
// an unencodable payload from the public view.
func cloudAgentPublicSkillValues(skills []cloudAgentSkill) ([]json.RawMessage, error) {
	if skills == nil {
		return nil, nil
	}
	result := make([]json.RawMessage, 0, len(skills))
	for _, skill := range skills {
		raw, err := json.Marshal(skill)
		if err != nil {
			return nil, err
		}
		result = append(result, raw)
	}
	return result, nil
}

func (s *Host) cloudAgentResolveConversationFocusTitles(userID, canvasID string, titles []string) ([]string, error) {
	_, _, doc, err := s.repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return nil, err
	}
	resolved := make([]string, 0, len(titles))
	for _, title := range titles {
		raw, err := json.Marshal(map[string]any{"query": title})
		if err != nil {
			return nil, err
		}
		call := cloudAgentCall{ID: "conv-focus"}
		call.Function.Name = "canvas_search_nodes"
		call.Function.Arguments = string(raw)
		result, err := canvasRuleResult(canvasruntime.SearchNodes(s.repo, userID, canvasID, canvasReadPortJSON(doc), call, readprojection.Default()))
		if err != nil {
			return nil, err
		}
		payload, _ := result.(map[string]any)
		var ids, names []string
		for _, node := range creationMaps(payload["nodes"]) {
			names = append(names, stringField(node, "title"))
			if stringField(node, "title") == title {
				ids = append(ids, stringField(node, "id"))
			}
		}
		if len(ids) == 0 {
			return nil, kernel.BadAuthRequest("找不到标题为「" + title + "」的节点；候选：" + strings.Join(names, "、"))
		}
		if len(ids) > 1 {
			return nil, kernel.BadAuthRequest("标题「" + title + "」有歧义，请写完整后再试；候选 ID：" + strings.Join(ids, "、"))
		}
		resolved = append(resolved, ids[0])
	}
	return resolved, nil
}
