package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	agentcapability "yingce/backend/internal/agent/capability"
	"yingce/backend/internal/agent/pi"
	agentregistry "yingce/backend/internal/agent/registry"
	agentruntime "yingce/backend/internal/agent/runtime"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func validatePiToolBatchEnvelope(calls []cloudAgentCall) error {
	values := make([]pi.ToolCall, 0, len(calls))
	for _, call := range calls {
		var value pi.ToolCall
		value.ID = call.ID
		value.Function.Name = call.Function.Name
		value.Function.Arguments = call.Function.Arguments
		values = append(values, value)
	}
	return pi.ValidateToolBatchEnvelope(values)
}
func piSameToolArguments(left, right string) bool {
	return pi.SameToolArguments(left, right)
}
func piHasRejectedArgumentState(state *cloudAgentRuntime, index int) bool {
	if state == nil || state.PiToolBatchTaskID == "" || index < 0 || index >= len(state.Calls) {
		return false
	}
	admission, ok := cloudAgentAdmissionFor(state, index)
	return ok && !admission.Allowed && admission.CallID == state.Calls[index].ID &&
		cloudAgentStrictArgumentObjectError(state.Calls[index].Function.Arguments) != nil
}

type piNativeReadBlock = pi.NativeReadBlock

type cloudAgentPiTaskStore interface {
	TaskForUser(userID, id string) (*model.Task, error)
}

func (s *Host) validatePiNativeRawRead(store cloudAgentPiTaskStore, userID string, state *cloudAgentRuntime, transcript []model.CloudAgentMessageRecord, callID string, isError bool) error {
	return pi.ValidateNativeRawRead(pi.Messages(transcript), state.PiAssistantCheckpointTaskID, agentTaskProjectID(state.Request), callID, isError, piNativeReadPorts(store, userID, state))
}
func piVerifyNativeReadRejection(store cloudAgentPiTaskStore, userID string, state *cloudAgentRuntime, block piNativeReadBlock, callID string, isError bool) error {
	return pi.VerifyNativeReadRejection(block, state.PiAssistantCheckpointTaskID, agentTaskProjectID(state.Request), callID, isError, piNativeReadPorts(store, userID, state))
}
func piNativeReadPorts(store cloudAgentPiTaskStore, userID string, state *cloudAgentRuntime) pi.NativeReadPorts {
	return pi.NativeReadPorts{StrictArguments: cloudAgentStrictArgumentObjectError, Accepted: func(stop string) bool {
		return cloudAgentStepStopDisposition(state, stop) == cloudAgentStepDispositionAccept
	}, Task: func(id string) (pi.NativeReadTask, error) {
		task, err := store.TaskForUser(userID, id)
		if err != nil {
			return pi.NativeReadTask{}, err
		}
		return pi.NativeReadTask{Succeeded: task.Status == model.TaskStatusSucceeded, ProjectID: task.ProjectID, Result: json.RawMessage(task.ResultJSON)}, nil
	}}
}
func piNativeReadRawArguments(block piNativeReadBlock, isError bool) (string, bool) {
	return pi.NativeReadRawArguments(block, isError, cloudAgentStrictArgumentObjectError)
}
func piNativeReadMatchesBilledCall(state *cloudAgentRuntime, task *model.Task, callID, raw string) bool {
	return pi.NativeReadMatchesBilledCall(json.RawMessage(task.ResultJSON), callID, raw, func(stop string) bool {
		return cloudAgentStepStopDisposition(state, stop) == cloudAgentStepDispositionAccept
	})
}

type agentToolExecutor func(*Host, *model.CloudAgentExecution, *cloudAgentRuntime, cloudAgentCall, bool) error
type agentToolRegistration struct {
	name           string
	order          int
	version        int
	businesses     []string
	platform       bool
	writeOnly      bool
	allowed        func(CloudAgentRequest) bool
	schema         map[string]any
	readOnlySchema map[string]any
	execute        agentToolExecutor
}

var agentToolRegistry map[string]agentToolRegistration

func registerAgentTool(tools map[string]agentToolRegistration, tool agentToolRegistration) error {
	projected := agentRegistryTools(tools, nil)
	if err := agentregistry.Register(projected, agentRegistryTool(tool, nil)); err != nil {
		return err
	}
	tools[tool.name] = tool
	return nil
}
func agentToolRegistrationSchemaValid(name string, schema map[string]any) bool {
	encoded, err := json.Marshal(schema)
	if err != nil {
		return false
	}
	return agenttool.SchemaValid(name, encoded)
}
func (definition AgentDefinition) toolRegistrations() map[string]agentToolRegistration {
	if definition.tools != nil {
		return definition.tools
	}
	return agentToolRegistry
}
func validateAgentDefinition(definition AgentDefinition) error {
	return agentregistry.Validate(agentRegistryDefinition(definition), agentRegistryTools(definition.toolRegistrations(), nil))
}
func validateAgentDefaultSkillScopes(definition AgentDefinition) error {
	return agentregistry.ValidateSkillScopes(definition.definition())
}
func (tool agentToolRegistration) appliesToDefinition(definition AgentDefinition) bool {
	return agentregistry.Applies(agentRegistryTool(tool, nil), definition.definition())
}

type AgentCapabilityAdmission = agentcapability.Admission
type AgentCapabilitySnapshot = agentcapability.Snapshot

func CompileAgentCapabilities(definition AgentDefinition, admission AgentCapabilityAdmission) (AgentCapabilitySnapshot, error) {
	return agentregistry.Compile(agentRegistryDefinition(definition), admission, agentRegistryTools(definition.toolRegistrations(), nil))
}
func agentCapabilityPolicy(definition AgentDefinition) agentcapability.Policy {
	return agentregistry.Policy(definition.definition())
}
func (definition AgentDefinition) toolVersionLookup() agentcapability.ToolVersionLookup {
	return agentregistry.VersionLookup(agentRegistryTools(definition.toolRegistrations(), nil))
}
func compileAgentRunCapabilityDirectory(definition AgentDefinition, req CloudAgentRequest, hasSkills bool) (AgentCapabilitySnapshot, []map[string]any, error) {
	capabilities, raw, err := agentregistry.CompileDirectory(agentRegistryDefinition(definition), AgentCapabilityAdmission{VisionEnabled: req.VisionEnabled, HasSkills: hasSkills}, req.ReadOnlyProfile, agentRegistryTools(definition.toolRegistrations(), &req), cloudAgentWrite)
	if err != nil {
		return capabilities, nil, err
	}
	tools := make([]map[string]any, 0, len(raw))
	for _, schema := range raw {
		var value map[string]any
		if err := json.Unmarshal(schema, &value); err != nil {
			return capabilities, nil, err
		}
		tools = append(tools, value)
	}
	return capabilities, tools, nil
}
func (tool agentToolRegistration) eligible(req CloudAgentRequest) bool {
	return agentregistry.Eligible(agentRegistryTool(tool, &req), req.ReadOnlyProfile)
}
func (tool agentToolRegistration) modelSchema(req CloudAgentRequest) map[string]any {
	raw := agentregistry.ModelSchema(agentRegistryTool(tool, &req), req.ReadOnlyProfile)
	var value map[string]any
	_ = json.Unmarshal(raw, &value)
	return value
}
func compileRegisteredAgentTools(req CloudAgentRequest, runtimeMode string, capabilities *AgentCapabilitySnapshot) []map[string]any {
	tools := compileCloudAgentToolsForRuntime(req, runtimeMode)
	raw := make([]json.RawMessage, 0, len(tools))
	for _, tool := range tools {
		encoded, err := json.Marshal(tool)
		if err != nil {
			panic(err)
		}
		raw = append(raw, encoded)
	}
	filtered, err := agentregistry.FilterSchemas(raw, capabilities)
	if err != nil {
		panic(err)
	}
	out := make([]map[string]any, 0, len(filtered))
	for _, encoded := range filtered {
		var tool map[string]any
		if err := json.Unmarshal(encoded, &tool); err != nil {
			panic(err)
		}
		out = append(out, tool)
	}
	return out
}
func cloudAgentRunAllowsTool(state *cloudAgentRuntime, name string) bool {
	if state == nil {
		return false
	}
	return agentregistry.Allows(state.Capabilities, name, func(name string) bool {
		return cloudAgentToolAllowed(state.Request, name)
	})
}
func (s *Host) authorizeAgentRunTool(run *model.CloudAgentExecution, state *cloudAgentRuntime, name string) error {
	return agentregistry.AuthorizeTool(state.Capabilities, agentRegistryTool(s.agentDefinitionRegistry().tools[name], nil), name, cloudAgentRunAllowsTool(state, name), func() error {
		return s.authorizeRegisteredAgentRun(run, state)
	})
}
func (s *Host) checkRegisteredAgentToolBeforeDispatch(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) error {
	name := call.Function.Name
	parameters, disclosed := cloudAgentAdvertisedTool(state, name)
	return agentregistry.PreDispatch(state.Capabilities, disclosed, cloudAgentRunAllowsTool(state, name), func() error {
		return s.authorizeAgentRunTool(run, state, name)
	}, func() error {
		return validateCloudAgentToolArguments(parameters, call.Function.Arguments)
	})
}
func isCloudAgentConversationTool(name string) bool {
	return agentregistry.ConversationTool(name)
}

type cloudAgentToolDispatchRequest struct {
	service *Host
	run     *model.CloudAgentExecution
	state   *cloudAgentRuntime
	call    cloudAgentCall
	allowed bool
}

var cloudAgentToolDispatcher = agenttool.NewDispatcher[cloudAgentToolDispatchRequest]("cloud-agent").
	Route("conversation_status", dispatchCloudAgentConversationConsumer).
	Route("conversation_create", dispatchCloudAgentConversationConsumer).
	Route("conversation_send", dispatchCloudAgentConversationConsumer).
	Fallback(dispatchCloudAgentToolFallback)

func cloudAgentDispatchTool(request cloudAgentToolDispatchRequest) error {
	return request.service.dispatchRegisteredAgentTool(request.run, request.state, request.call, request.allowed)
}
func dispatchCloudAgentConversationConsumer(request cloudAgentToolDispatchRequest) (bool, error) {
	return true, request.service.dispatchRegisteredAgentTool(request.run, request.state, request.call, request.allowed)
}
func dispatchCloudAgentRegisteredConsumer(request cloudAgentToolDispatchRequest) (bool, error) {
	return true, request.service.dispatchRegisteredAgentTool(request.run, request.state, request.call, request.allowed)
}
func dispatchCloudAgentToolFallback(request cloudAgentToolDispatchRequest) (bool, error) {
	return true, request.service.dispatchRegisteredAgentTool(request.run, request.state, request.call, request.allowed)
}
func (s *Host) dispatchRegisteredAgentTool(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, allowed bool) error {
	registration := s.agentDefinitionRegistry().tools[call.Function.Name]
	return agentregistry.Dispatch(call.Function.Name, allowed, state.Capabilities, agentRegistryTool(registration, nil), func() error {
		return s.dispatchCloudAgentConversationTool(run, state, call, true)
	}, func(tool agentToolRegistration) error {
		return tool.execute(s, run, state, call, true)
	}, func(err error) error {
		return s.recordCloudAgentToolReceipt(run, state, call, nil, err)
	}, func() error {
		return s.routeCloudAgentToolCall(run, state, call, allowed)
	})
}
func agentRunPermissionPermitted(state *cloudAgentRuntime, mode string) bool {
	if state == nil {
		return false
	}
	return agentregistry.PermissionPermitted(state.Capabilities, agentBusinessScope(state.Request).Type, mode)
}
func (s *Host) authorizeRegisteredAgentRun(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	scope := agentBusinessScope(state.Request)
	return agentregistry.AuthorizeRun(state.Capabilities, scope.Type, func() error {
		return s.verifyAgentCapabilityDirectory(state)
	}, func() error {
		return agentRequireIsolatedContext(state.Context, run.UserID, scope)
	}, func() error {
		definition := s.agentDefinitionRegistry().versions[agentDefinitionVersion{ID: state.Capabilities.DefinitionID, Version: state.Capabilities.DefinitionVersion}]
		if definition.authorize == nil {
			return agentregistry.ErrUnavailable
		}
		_, err := definition.authorize(s, run.UserID, state.Request)
		return err
	})
}
func agentRegistryTool(tool agentToolRegistration, request *CloudAgentRequest) agentregistry.Tool[agentToolRegistration] {
	schema, _ := json.Marshal(tool.schema)
	var readOnly json.RawMessage
	if tool.readOnlySchema != nil {
		readOnly, _ = json.Marshal(tool.readOnlySchema)
	}
	allowed := true
	if request != nil && tool.allowed != nil {
		allowed = tool.allowed(*request)
	}
	return agentregistry.Tool[agentToolRegistration]{Name: tool.name, Order: tool.order, Version: tool.version, Businesses: tool.businesses, Platform: tool.platform, WriteOnly: tool.writeOnly, Allowed: allowed, Executable: tool.execute != nil, Schema: schema, ReadOnlySchema: readOnly, Payload: tool}
}
func agentRegistryTools(tools map[string]agentToolRegistration, request *CloudAgentRequest) map[string]agentregistry.Tool[agentToolRegistration] {
	out := make(map[string]agentregistry.Tool[agentToolRegistration], len(tools))
	for name, tool := range tools {
		out[name] = agentRegistryTool(tool, request)
	}
	return out
}
func agentRegistryDefinition(definition AgentDefinition) agentregistry.Definition[agentObjectAuthorizer] {
	authorizer := definition.authorize
	if authorizer == nil {
		authorizer = agentBuiltinObjectAuthorizer(definition.BusinessType)
	}
	return agentregistry.Definition[agentObjectAuthorizer]{Definition: definition.definition(), Authorizer: authorizer, Authorized: authorizer != nil}
}

const (
	cloudAgentToolSchemaTotalBudget   = agentcapability.ToolSchemaTotalBudget
	cloudAgentToolSchemaPerToolBudget = agentcapability.ToolSchemaPerToolBudget
	agentCapabilityDirectoryVersion   = agentcapability.DirectoryVersion
)

func cloudAgentToolDirectoryCost(tools []map[string]any, runID string) (int, error) {
	schemas, err := marshalAgentToolSchemas(tools)
	if err != nil {
		return 0, agentCapabilityConfigurationError("工具目录无法序列化", "")
	}
	tokens, err := agentcapability.DirectoryCost(schemas)
	if err == nil {
		return tokens, nil
	}
	var budget *agentcapability.BudgetError
	if errors.As(err, &budget) {
		return 0, agentCapabilityBudgetError(runID, budget.Budget, budget.Tool, budget.Actual, budget.Limit, budget.ToolTokens)
	}
	return 0, agentCapabilityConfigurationError("工具目录无法序列化", "")
}

var agentCapabilityBudgetError = agentcapability.BudgetFailure

func (s *Host) checkAgentModelToolSupport(req CloudAgentRequest, runID string) error {
	if !s.cloudAgentModelSupportsTools(req) {
		err := kernel.NewAppError(422, "当前模型或可用回退线路声明不支持调用工具（诊断 "+runID+"）")
		err.Reason = "agent_model_tools_unsupported"
		err.Details = map[string]any{"diagnosticId": runID}
		return err
	}
	return nil
}
func (s *Host) cloudAgentModelSupportsTools(req CloudAgentRequest) bool {
	if text := s.cloudAgentChannelTextCapability(req); text != nil && text.ToolCallingSupported != nil && !*text.ToolCallingSupported {
		return false
	}
	logicalID := strings.TrimSpace(req.LogicalModelID)
	if logicalID == "" {
		return true
	}
	catalog, err := agentRouteCatalog(s.ModelRuntime)
	if err != nil || catalog == nil {
		return true
	}
	for _, route := range catalog.Models[logicalID].Routes {
		channelModel := route.ChannelModel
		config, err := agentNormalizedCapability(s.ModelRuntime, &channelModel)
		if err == nil && config != nil && config.Text != nil &&
			config.Text.ToolCallingSupported != nil && !*config.Text.ToolCallingSupported {
			return false
		}
	}
	return true
}
func agentCapabilityDirectoryHash(snapshot AgentCapabilitySnapshot, tools []map[string]any) (string, error) {
	schemas, err := marshalAgentToolSchemas(tools)
	if err != nil {
		return "", err
	}
	return agentcapability.DirectoryHash(snapshot, schemas)
}
func marshalAgentToolSchemas(tools []map[string]any) ([]json.RawMessage, error) {
	schemas := make([]json.RawMessage, 0, len(tools))
	for _, tool := range tools {
		encoded, err := json.Marshal(tool)
		if err != nil {
			return nil, err
		}
		schemas = append(schemas, encoded)
	}
	return schemas, nil
}

type PiAgentCapabilityDirectory = agentcapability.DirectoryView

var agentCapabilityDirectoryUnavailable = agentcapability.DirectoryUnavailable

func (s *Host) verifyAgentCapabilityDirectory(state *cloudAgentRuntime) error {
	schemas, err := marshalAgentToolSchemas(state.Canonical.Tools)
	if err != nil {
		return agentCapabilityDirectoryUnavailable(state.RuntimeRunID, "目录内容已变化")
	}
	registry := s.agentDefinitionRegistry()
	return agentcapability.Verify(agentcapability.Verifier{
		Definition: func(frozen *agentcapability.Snapshot) error {
			_, err := s.resolveFrozenAgentDefinition(frozen)
			return err
		},
		ToolVersion: func(name string) (int, bool) { tool := registry.tools[name]; return tool.version, tool.execute != nil },
	}, state.RuntimeRunID, state.Capabilities, schemas)
}
func piAgentCapabilityDirectory(state *cloudAgentRuntime) PiAgentCapabilityDirectory {
	if frozen := state.Capabilities; frozen != nil {
		return PiAgentCapabilityDirectory{
			Version: frozen.DirectoryVersion, Hash: frozen.DirectoryHash,
			DefinitionID: frozen.DefinitionID, DefinitionVersion: frozen.DefinitionVersion,
		}
	}
	raw, _ := json.Marshal(state.Canonical.Tools)
	return PiAgentCapabilityDirectory{Version: 0, Hash: cloudAgentTextDigest(string(raw))}
}
func (s *Host) stopIncompatibleAgentDirectory(run *model.CloudAgentExecution, state *cloudAgentRuntime, cause error) error {
	if cloudAgentAwaitingFirstStep(state) {
		if err := s.failCloudAgentFirstStepAdmission(run, state, cause); err != nil {
			return err
		}
	} else if err := s.failCloudAgent(run, state, cause.Error()); err != nil {
		return err
	}
	terminal, err := s.repo.CloudAgent(run.UserID, run.ID)
	if err != nil {
		return err
	}
	if err := s.finishCloudAgentCleanup(context.Background(), terminal); err != nil {
		return err
	}
	return cause
}

type cloudAgentSchemaHost = canvasruntime.SessionSchemas
type cloudAgentModelSchemas struct{}
type cloudAgentToolPolicy struct{}

var _ canvasruntime.SchemaHost = cloudAgentSchemaHost{}
var _ canvasruntime.ToolPolicy = cloudAgentToolPolicy{}

func cloudAgentToolRequest(req CloudAgentRequest) canvasruntime.ToolRequest {
	return canvasruntime.ToolRequest{
		Environment: &canvasruntime.ToolEnvironment{
			Schemas: canvasruntime.SessionSchemas{ModelSchemaPort: cloudAgentModelSchemas{}},
			Policy:  cloudAgentToolPolicy{},
		},
		ContextScope:      append([]string(nil), req.ContextScope...),
		MemoryMode:        req.MemoryMode,
		VisionEnabled:     req.VisionEnabled,
		WebSearchEnabled:  req.WebSearchEnabled,
		ReadOnlyProfile:   req.ReadOnlyProfile,
		PermissionMode:    req.PermissionMode,
		BusinessScopeType: agentBusinessScope(req).Type,
	}
}
func compileCloudAgentTools(req CloudAgentRequest) []map[string]any {
	return canvasruntime.CompileCloudAgentTools(cloudAgentToolRequest(req))
}
func cloudAgentSchemaJSON(value any) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(fmt.Errorf("encode registered agent schema: %w", err))
	}
	return raw
}
func (cloudAgentModelSchemas) ModelListDescription() string {
	return cloudAgentModelListDescription()
}
func (cloudAgentModelSchemas) ModelListSchema() json.RawMessage {
	return cloudAgentSchemaJSON(cloudAgentModelListSchema())
}
func (cloudAgentToolPolicy) Allowed(req canvasruntime.ToolRequest, name string) bool {
	for _, tool := range canvasruntime.CompileCloudAgentTools(req) {
		if tool["function"].(map[string]any)["name"] == name {
			return true
		}
	}
	return false
}
func (cloudAgentToolPolicy) SupportedToolNames() []string {
	return CloudAgentSupportedToolNames()
}
func (cloudAgentToolPolicy) WriteCall(call canvasruntime.Call) bool {
	return cloudAgentWriteCall(cloudAgentPolicyCall(call))
}
func (cloudAgentToolPolicy) ReadCall(call canvasruntime.Call) bool {
	return cloudAgentReadCall(cloudAgentPolicyCall(call))
}
func (cloudAgentToolPolicy) ReadOnlyTool(name string) bool {
	return cloudAgentReadToolReadOnly(name)
}
func (cloudAgentToolPolicy) CanvasWriteTool(name string) bool {
	return cloudAgentCanvasWriteTool(name)
}
func cloudAgentPolicyCall(call canvasruntime.Call) cloudAgentCall {
	return cloudAgentCall{
		ID: call.ID, Type: call.Type, ThoughtSignature: call.ThoughtSignature,
		Function: call.Function,
	}
}

const (
	cloudAgentCompletionNudgeLimit    = agentruntime.CompletionNudgeLimit
	cloudAgentCompletionBlockedReason = agentruntime.CompletionBlockedReason
	cloudAgentCompletionTruncatedKind = agentruntime.CompletionTruncatedKind
)

type cloudAgentCompletionBlocker = agentruntime.CompletionBlocker
type cloudAgentCompletionBlock = agentruntime.CompletionBlock

func cloudAgentCompletionFacts(state *cloudAgentRuntime) agentruntime.CompletionFacts {
	var facts agentruntime.CompletionFacts
	if state == nil {
		return facts
	}
	facts.PendingImages = state.VisionRequestTail && (len(state.VisionQueue) > 0 || len(state.PendingImageInspections) > 0)
	for _, item := range state.PendingInterjections {
		if item.Source != cloudAgentPermissionSource && item.Source != cloudAgentGenerationSource {
			facts.PendingInterjection = true
			break
		}
	}
	return facts
}
func cloudAgentCompletionBlockers(state *cloudAgentRuntime) []cloudAgentCompletionBlocker {
	if state == nil {
		return nil
	}
	return agentruntime.CompletionBlockers(cloudAgentCompletionFacts(state))
}
func cloudAgentEvaluateCompletion(state *cloudAgentRuntime) cloudAgentCompletionBlock {
	return agentruntime.EvaluateCompletion(cloudAgentCompletionFacts(state))
}
func cloudAgentBlockTruncatedCompletion(block cloudAgentCompletionBlock, stopKind string) cloudAgentCompletionBlock {
	return agentruntime.BlockTruncatedCompletion(block, cloudAgentStopReasonTruncated(stopKind))
}

var cloudAgentCompletionHasBlocker = agentruntime.CompletionHasBlocker
var cloudAgentCompletionBlockerText = agentruntime.CompletionBlockerText
var cloudAgentCompletionExhaustedMessage = agentruntime.CompletionExhaustedMessage

func cloudAgentNoteCompletionBlocked(state *cloudAgentRuntime, fingerprint string) (int, bool) {
	value := agentruntime.CompletionNudgeState{Fingerprint: state.CompletionNudgeFingerprint, Attempt: state.CompletionNudgeAttempt, Total: state.CompletionNudges}
	attempt, exhausted := value.NoteBlocked(fingerprint)
	state.CompletionNudgeFingerprint, state.CompletionNudgeAttempt, state.CompletionNudges = value.Fingerprint, value.Attempt, value.Total
	return attempt, exhausted
}
func cloudAgentCompletionPayload(block cloudAgentCompletionBlock, text string) map[string]any {
	return map[string]any{
		"blockers":    block.Blockers,
		"attempt":     block.Attempt,
		"maxAttempts": block.MaxAttempts,
		"fingerprint": block.Fingerprint,
		"text":        text,
	}
}
func cloudAgentCompletionBlockedNudge(runID string, state *cloudAgentRuntime, block cloudAgentCompletionBlock) {
	text := cloudAgentCompletionBlockerText(block) + "；已将阻塞原因返回 Agent。"
	state.event(runID, "completion_blocked", cloudAgentCompletionPayload(block, text))
	state.Canonical.Messages = append(state.Canonical.Messages, cloudAgentRuntimeMessage(cloudAgentRuntimeContext{
		Kind: cloudAgentContextCompletionBlocked, Detail: cloudAgentCompletionBlockerText(block),
	}))
}
func cloudAgentFinishRun(tc *cloudAgentToolCheckpoint, current *model.CloudAgentExecution, call cloudAgentCall) (any, error) {
	summary, continuation, err := cloudAgentFinishRunArguments(call)
	if err != nil {
		return nil, err
	}
	if continuation != nil {
		if tc.repo == nil || current == nil {
			return nil, cloudAgentFieldError("continuation", "unavailable", "当前运行无法登记生成续接")
		}
		batch, lookupErr := tc.repo.AgentGenerationBatchBySourceRun(current.UserID, current.ID)
		if lookupErr != nil || batch.ExpectedTasks == 0 {
			return nil, cloudAgentFieldError("continuation", "no_generation_batch", "本轮没有成功提交的生成任务，不能登记 all_generations_terminal 续接")
		}
		if batch.Status == model.AgentGenerationBatchDetached {
			return nil, cloudAgentFieldError("continuation", "detached", "本轮生成批次已结束且未登记续接")
		}
		// 续接提示词由后端拼装，必须与运行提示词共用同一长度预算；否则指令合法
		// 但拼装后必然 400，source run 已 completed，内部项只能被停派。
		if limit := generationContinuationInstructionLimit(batch.ExpectedTasks); runeCount(continuation.Instruction) > limit {
			return nil, cloudAgentFieldError("continuation.instruction", "too_long",
				fmt.Sprintf("continuation.instruction 过长：本批次 %d 个任务最多 %d 字（续接提示词与运行提示词共用 %d 字上限）", batch.ExpectedTasks, limit, cloudAgentPromptMaxRunes))
		}
		tc.finishBatch = batch
	}
	tc.finishContinuation = continuation
	state := tc.state
	transition := agentruntime.PlanFinishRequest(agentruntime.CompletionNudgeState{Fingerprint: state.CompletionNudgeFingerprint, Attempt: state.CompletionNudgeAttempt, Total: state.CompletionNudges}, agentruntime.FinishRequest{Summary: summary, AlreadyRequested: cloudAgentFinishRunAlreadyRequested(state), Facts: cloudAgentCompletionFacts(state)})
	state.CompletionNudgeFingerprint, state.CompletionNudgeAttempt, state.CompletionNudges = transition.Next.Fingerprint, transition.Next.Attempt, transition.Next.Total
	if transition.Event != nil {
		payload := contextMetricResult(json.Marshal(transition.Event))
		payload["blockers"] = transition.Event.Blockers
		state.event(current.ID, "completion_blocked", payload)
	}
	result := contextMetricResult(json.Marshal(transition.Receipt))
	// Preserve the legacy in-process blocker slice consumed before wire encoding.
	if len(transition.Receipt.Blockers) > 0 {
		result["blockers"] = transition.Receipt.Blockers
	}
	return result, nil
}
func cloudAgentCompleteByFinishRun(current *model.CloudAgentExecution, state *cloudAgentRuntime, runID string, call cloudAgentCall, result any) error {
	summary := cloudAgentToolCallSummary(call)
	if receipt, ok := result.(map[string]any); ok {
		receipt["runId"], receipt["finalMessageId"] = runID, call.ID
		receipt["committed"], receipt["terminalStatus"] = true, "completed"
	}
	cloudAgentRecordToolResult(current, state, call, result, nil)
	// 同批剩下的调用与"纯文本收尾"的路径一样收成回执：本轮已经结束，它们不会被执行。
	skipRemainingCloudAgentCalls(runID, state)
	if summary != "" {
		state.Canonical.Messages = append(state.Canonical.Messages, map[string]any{"role": "assistant", "content": summary})
		state.event(runID, "assistant_message", map[string]any{"messageId": call.ID, "text": summary, "final": true, "via": "finish_run"})
	}
	current.Status = "completed"
	return cloudAgentSave(current, state)
}
