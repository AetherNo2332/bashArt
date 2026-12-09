package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
	agentcapability "yingce/backend/internal/agent/capability"
	"yingce/backend/internal/agent/pi"
	agentregistry "yingce/backend/internal/agent/registry"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	projectagent "yingce/backend/internal/project/agentadapter"
	"yingce/backend/internal/repository"
)

func validatePiToolBatchEnvelope(calls []cloudAgentCall) error {
	seen := make(map[string]bool, len(calls))
	for _, call := range calls {
		if err := validateCloudAgentID(call.ID, "工具调用 ID", 160); err != nil || seen[call.ID] || call.Function.Name == "" || len(call.Function.Name) > 80 || !utf8.ValidString(call.Function.Name) {
			return errors.New("invalid Pi tool call")
		}
		if len(call.Function.Arguments) > 32000 || !utf8.ValidString(call.Function.Arguments) {
			return errors.New("invalid Pi tool argument envelope")
		}
		seen[call.ID] = true
	}
	return nil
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

type piNativeReadBlock struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
	Invalid   json.RawMessage `json:"canvasInvalidArguments"`
}

func (s *Service) validatePiNativeRawRead(repo *repository.Repository, userID string, state *cloudAgentRuntime, transcript []model.CloudAgentMessageRecord, callID string, isError bool) error {
	for index := len(transcript) - 1; index >= 0; index-- {
		if transcript[index].Kind != cloudAgentMessageKindPi {
			continue
		}
		var message struct {
			Role    string              `json:"role"`
			Content []piNativeReadBlock `json:"content"`
		}
		if json.Unmarshal([]byte(transcript[index].MessageJSON), &message) != nil || message.Role != "assistant" {
			continue
		}
		for _, block := range message.Content {
			if block.Type != "toolCall" || block.ID != callID || block.Name != "read" {
				continue
			}
			return piVerifyNativeReadRejection(repo, userID, state, block, callID, isError)
		}
		return nil // Existing native pairing checks reject a missing current call.
	}
	return nil
}
func piVerifyNativeReadRejection(repo *repository.Repository, userID string, state *cloudAgentRuntime, block piNativeReadBlock, callID string, isError bool) error {
	denied := func() error { return kernel.Forbidden("Pi native read argument rejection is not verified") }
	if len(block.Invalid) == 0 {
		return nil
	}
	raw, ok := piNativeReadRawArguments(block, isError)
	if !ok {
		return denied()
	}
	if state.PiAssistantCheckpointTaskID == "" {
		return denied()
	}
	task, err := repo.TaskForUser(userID, state.PiAssistantCheckpointTaskID)
	if err != nil || task.Status != model.TaskStatusSucceeded || task.ProjectID != agentTaskProjectID(state.Request) {
		return denied()
	}
	if !piNativeReadMatchesBilledCall(state, task, callID, raw) {
		return denied()
	}
	return nil
}
func piNativeReadRawArguments(block piNativeReadBlock, isError bool) (string, bool) {
	var raw *string
	var invalid map[string]json.RawMessage
	var arguments map[string]any
	if !isError || json.Unmarshal(block.Invalid, &invalid) != nil || len(invalid) != 1 || json.Unmarshal(invalid["rawArguments"], &raw) != nil || raw == nil ||
		json.Unmarshal(block.Arguments, &arguments) != nil || len(arguments) != 1 || arguments["__canvasInvalidToolArguments"] != true || cloudAgentStrictArgumentObjectError(*raw) == nil {
		return "", false
	}
	return *raw, true
}
func piNativeReadMatchesBilledCall(state *cloudAgentRuntime, task *model.Task, callID, raw string) bool {
	var output struct {
		Calls          []cloudAgentCall `json:"toolCalls"`
		Legacy         []cloudAgentCall `json:"tool_calls"`
		StopReasonKind string           `json:"stopReasonKind"`
	}
	if json.Unmarshal([]byte(task.ResultJSON), &output) != nil {
		return false
	}
	stop := output.StopReasonKind
	if stop == "" {
		stop = cloudAgentStopKindUnknown
	}
	if cloudAgentStepStopDisposition(state, stop) != cloudAgentStepDispositionAccept {
		return false
	}
	calls := output.Calls
	if len(calls) == 0 {
		calls = output.Legacy
	}
	matches := 0
	for _, original := range calls {
		if original.ID == callID && original.Function.Name == "read" {
			if original.Function.Arguments != raw || validatePiToolBatchEnvelope([]cloudAgentCall{original}) != nil {
				return false
			}
			matches++
		}
	}
	return matches == 1
}

type agentToolExecutor func(*Service, *model.CloudAgentExecution, *cloudAgentRuntime, cloudAgentCall, bool) error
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
func (s *Service) authorizeAgentRunTool(run *model.CloudAgentExecution, state *cloudAgentRuntime, name string) error {
	return agentregistry.AuthorizeTool(state.Capabilities, agentRegistryTool(s.agentDefinitionRegistry().tools[name], nil), name, cloudAgentRunAllowsTool(state, name), func() error {
		return s.authorizeRegisteredAgentRun(run, state)
	})
}
func (s *Service) checkRegisteredAgentToolBeforeDispatch(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) error {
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
	service *Service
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
func (s *Service) dispatchRegisteredAgentTool(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, allowed bool) error {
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
func (s *Service) authorizeRegisteredAgentRun(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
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

func (s *Service) checkAgentModelToolSupport(req CloudAgentRequest, runID string) error {
	if !s.cloudAgentModelSupportsTools(req) {
		err := kernel.NewAppError(422, "当前模型或可用回退线路声明不支持调用工具（诊断 "+runID+"）")
		err.Reason = "agent_model_tools_unsupported"
		err.Details = map[string]any{"diagnosticId": runID}
		return err
	}
	return nil
}
func (s *Service) cloudAgentModelSupportsTools(req CloudAgentRequest) bool {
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

func (s *Service) verifyAgentCapabilityDirectory(state *cloudAgentRuntime) error {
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
func (s *Service) stopIncompatibleAgentDirectory(run *model.CloudAgentExecution, state *cloudAgentRuntime, cause error) error {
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

type cloudAgentSchemaHost struct{}
type cloudAgentToolPolicy struct{}

var _ canvasruntime.SchemaHost = cloudAgentSchemaHost{}
var _ canvasruntime.ToolPolicy = cloudAgentToolPolicy{}

func cloudAgentToolRequest(req CloudAgentRequest) canvasruntime.ToolRequest {
	return canvasruntime.ToolRequest{
		Environment: &canvasruntime.ToolEnvironment{
			Schemas: cloudAgentSchemaHost{},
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
func (cloudAgentSchemaHost) DirectorToolSchema(readOnly bool) json.RawMessage {
	return cloudAgentSchemaJSON(cloudAgentDirectorToolSchema(readOnly))
}
func (cloudAgentSchemaHost) DirectorContracts(schema json.RawMessage) json.RawMessage {
	var parameters map[string]any
	if err := json.Unmarshal(schema, &parameters); err != nil {
		panic(fmt.Errorf("decode registered director schema: %w", err))
	}
	if parameters == nil {
		panic("registered director schema must contain a JSON object")
	}
	cloudAgentDirectorContracts(parameters)
	return cloudAgentSchemaJSON(parameters)
}
func (cloudAgentSchemaHost) ModelListDescription() string {
	return cloudAgentModelListDescription()
}
func (cloudAgentSchemaHost) ModelListSchema() json.RawMessage {
	return cloudAgentSchemaJSON(cloudAgentModelListSchema())
}
func (cloudAgentSchemaHost) ShortplayAssetSchema() json.RawMessage {
	return cloudAgentSchemaJSON(cloudAgentShortplayAssetSchema())
}
func (cloudAgentSchemaHost) CharacterCreateSchema() json.RawMessage {
	return projectagent.CreateSchema()
}
func (cloudAgentSchemaHost) BatchTablePatchSchema() json.RawMessage {
	return cloudAgentSchemaJSON(cloudAgentBatchTablePatchSchema())
}
func (cloudAgentSchemaHost) PatchSchema() json.RawMessage {
	return cloudAgentSchemaJSON(canvasruntime.CloudAgentPatchSchema())
}
func (cloudAgentSchemaHost) BatchProductionTools() json.RawMessage {
	return canvasruntime.BatchProductionTools()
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
