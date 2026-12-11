package bootstrap

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	agentcapability "yingce/backend/internal/agent/capability"
	agentctx "yingce/backend/internal/agent/context"
	"yingce/backend/internal/agent/pi"
	piStore "yingce/backend/internal/agent/pi/store"
	agentregistry "yingce/backend/internal/agent/registry"
	"yingce/backend/internal/agent/runlife"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessionprewarm"
	"yingce/backend/internal/agent/sessiontools"
	agentskill "yingce/backend/internal/agent/skill"
	agentstream "yingce/backend/internal/agent/stream"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider/text"
	providertext "yingce/backend/internal/provider/text"
	"yingce/backend/internal/repository"
	toolkit "yingce/backend/internal/tools"
)

// cloudAgentStreamCodec binds the stream owner's delta plan to one run
// checkpoint. Decode, event append and save stay in the same CAS callback.
type cloudAgentStreamCodec struct{}

func (cloudAgentStreamCodec) Update(current *model.CloudAgentExecution, plan func(agentstream.Draft) agentstream.Delta) error {
	state, err := cloudAgentDecode(current)
	if err != nil {
		return err
	}
	delta := plan(agentstream.Draft{ActiveTaskID: state.ActiveTaskID, Status: current.Status, Text: state.ActiveTextDraft})
	if delta.Text == "" {
		return nil
	}
	state.event(current.ID, delta.Kind, map[string]any{"messageId": delta.MessageID, "text": delta.Text})
	if delta.AppendText {
		state.ActiveTextDraft += delta.Text
	}
	return cloudAgentSave(current, &state)
}

// cloudAgentStreamPort keeps the composition root's existing construction
// seam; the persistence and retry rules live in pi/store and stream.
type cloudAgentStreamPort struct{ service *Host }

func cloudAgentStreamStore(s *Host) piStore.StreamStore {
	return piStore.StreamStore{Repo: s.repo, Codec: cloudAgentStreamCodec{}}
}
func (p cloudAgentStreamPort) ActiveRun(userID, taskID string) (agentstream.Run, error) {
	return cloudAgentStreamStore(p.service).ActiveRun(userID, taskID)
}
func (p cloudAgentStreamPort) Update(run agentstream.Run, plan func(agentstream.Draft) agentstream.Delta) error {
	return cloudAgentStreamStore(p.service).Update(run, plan)
}
func (cloudAgentStreamPort) Missing(err error) bool  { return piStore.StreamStore{}.Missing(err) }
func (cloudAgentStreamPort) Conflict(err error) bool { return piStore.StreamStore{}.Conflict(err) }
func (cloudAgentStreamPort) ConflictError() error    { return piStore.StreamStore{}.ConflictError() }

func newCloudAgentStreamPublisher(s *Host, userID, taskID, kind string) *text.Publisher {
	return text.NewPublisher(text.PublisherOptions{Append: func(delta string) error {
		return agentstream.Append(cloudAgentStreamPort{s}, userID, taskID, kind, delta)
	}, Warn: func(err error) { _ = s.ProjectLog(userID, taskID, "warn", "文本流持久化已降级", err.Error()) }})
}
func CloudAgentToolSchemaArtifact() (json.RawMessage, error) {
	catalog, err := agentregistry.NewCatalog(cloudAgentCatalogSchemas, agentskill.ReadToolSchema(piNativeSkillReadMaxRunes))
	if err != nil {
		return nil, err
	}
	return catalog.Artifact()
}
func CloudAgentToolCount() int {
	catalog, err := agentregistry.NewCatalog(cloudAgentCatalogSchemas, agentskill.ReadToolSchema(piNativeSkillReadMaxRunes))
	if err != nil {
		panic(err)
	}
	return catalog.Count()
}
func cloudAgentSchemaArtifactRequests() []CloudAgentRequest {
	return agentregistry.ArtifactRequests()
}
func backendToolArtifact() toolkit.AgentToolSchemaArtifact {
	artifact, err := agentregistry.CompileSchemaArtifact(cloudAgentCatalogSchemas, agentskill.ReadToolSchema(piNativeSkillReadMaxRunes))
	if err != nil {
		panic(err)
	}
	var result toolkit.AgentToolSchemaArtifact
	raw, err := json.Marshal(artifact)
	if err != nil {
		panic(err)
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		panic(err)
	}
	return result
}
func cloudAgentCatalogSchemas(req CloudAgentRequest) ([]json.RawMessage, error) {
	tools := cloudAgentTools(req)
	out := make([]json.RawMessage, 0, len(tools))
	for _, tool := range tools {
		raw, err := json.Marshal(tool)
		if err != nil {
			return nil, err
		}
		out = append(out, raw)
	}
	return out, nil
}
func builtinAgentToolRegistry() map[string]agentToolRegistration {
	catalog := backendToolArtifact().Tools
	readOnly := agentSchemasByName(compileCloudAgentTools(CloudAgentRequest{PermissionMode: "request_approval", ReadOnlyProfile: true, ContextScope: []string{"canvas"}}))
	registrations := make(map[string]agentToolRegistration, len(catalog))
	for index, schema := range catalog {
		name, _ := cloudAgentToolSchemaIdentity(schema)
		tool := builtinAgentToolPolicy(name)
		tool.name, tool.order, tool.version, tool.schema = name, index, 1, schema
		tool.version = agentregistry.BuiltinTool(name).Version
		tool.readOnlySchema = readOnly[name]
		if err := registerAgentTool(registrations, tool); err != nil {
			panic(err)
		}
	}
	return registrations
}
func agentSchemasByName(tools []map[string]any) map[string]map[string]any {
	schemas := make(map[string]map[string]any, len(tools))
	for _, schema := range tools {
		name, _ := cloudAgentToolSchemaIdentity(schema)
		schemas[name] = schema
	}
	return schemas
}
func builtinAgentToolPolicy(name string) agentToolRegistration {
	policy := agentregistry.BuiltinTool(name)
	tool := agentToolRegistration{businesses: policy.Businesses, platform: policy.Platform, writeOnly: policy.WriteOnly, allowed: policy.Allowed}
	if policy.Executable {
		tool.execute = (*Host).routeCloudAgentToolCall
	}
	if policy.Conversation {
		tool.execute = (*Host).dispatchCloudAgentConversationTool
	}
	return tool
}
func agentCapabilityConfigurationError(message, tool string) error {
	return agentcapability.NewConfigurationError(message, tool)
}
func cloudAgentCanonical(system string, history []providerTextMessage, prompt string, req CloudAgentRequest) canonicalAgentRequest {
	return cloudAgentCanonicalWithTools(system, history, prompt, req, compileCloudAgentTools(req))
}
func cloudAgentCanonicalWithTools(system string, history []providerTextMessage, prompt string, req CloudAgentRequest, tools []map[string]any) canonicalAgentRequest {
	messages := []map[string]any{}
	for _, item := range agentctx.CanonicalMessages(agentctx.CanonicalInput{History: history, Prompt: prompt}) {
		message := map[string]any{"role": item.Role, "content": item.Content}
		if item.AgentContextSource != "" {
			message[cloudAgentContextSourceKey] = item.AgentContextSource
		}
		messages = append(messages, message)
	}
	return canonicalAgentRequest{SystemPrompt: system, Messages: messages, Tools: tools, ToolChoice: "auto", PromptCacheKey: cloudAgentPromptCacheKey(req)}
}
func cloudAgentPromptCacheKey(req CloudAgentRequest) string {
	return agentregistry.PromptKey(req, agentBusinessScope(req), cloudAgentCompilerVersion, canvasruntime.CapabilitySetVersion, cloudAgentReasoningMode(req))
}
func sortedCloudAgentIDs(ids []string) []string {
	return agentregistry.SortedIDs(ids)
}

const (
	cloudAgentPromptCacheSchemaVersion = agentregistry.PromptCacheSchemaVersion
	cloudAgentToolSchemaVersion        = agentregistry.ToolSchemaVersion
)

func cloudAgentPromptCacheIdentity(req CloudAgentRequest, policy cloudAgentPolicySnapshot) string {
	return agentregistry.CacheIdentity(req, agentregistry.CachePolicy{SystemPolicyID: policy.SystemPolicyID, SystemPolicyVersion: policy.SystemPolicyVersion, SystemPolicyHash: policy.SystemPolicyHash, MediaPolicyID: policy.MediaPolicyID, MediaPolicyVersion: policy.MediaPolicyVersion, MediaPolicyHash: policy.MediaPolicyHash, CapabilitySetHash: policy.CapabilitySetHash}, cloudAgentPromptCacheKey(req))
}
func cloudAgentPromptCacheKeyForRequest(canvasID, identity, system string, tools []map[string]any) string {
	raw, err := json.Marshal(tools)
	fallback := cloudAgentPromptCacheKey(CloudAgentRequest{CanvasID: canvasID})
	if err != nil {
		return fallback
	}
	return agentregistry.CacheKey(identity, system, raw, fallback)
}
func cloudAgentTools(req CloudAgentRequest) []map[string]any {
	return compileCloudAgentTools(req)
}
func compileCloudAgentToolsForRuntime(req CloudAgentRequest, runtimeMode string) []map[string]any {
	tools := compileCloudAgentTools(req)
	if runtimeMode == cloudAgentSkillRuntimeNative {
		tools = append(tools, nativeSkillReadToolSchema())
	}
	return tools
}
func nativeSkillReadToolSchema() map[string]any {
	var schema map[string]any
	if err := json.Unmarshal(agentskill.ReadToolSchema(piNativeSkillReadMaxRunes), &schema); err != nil {
		panic(err)
	}
	return schema
}
func CloudAgentSupportedToolNames() []string {
	catalog, err := agentregistry.NewCatalog(cloudAgentCatalogSchemas, agentskill.ReadToolSchema(piNativeSkillReadMaxRunes))
	if err != nil {
		panic(err)
	}
	return catalog.SupportedToolNames()
}

var cloudAgentStrictToolRejections sync.Map
var validateCloudAgentID = agentruntime.ValidateIdentifier

func cloudAgentToolAllowed(req CloudAgentRequest, name string) bool {
	return (cloudAgentToolPolicy{}).Allowed(cloudAgentToolRequest(req), name)
}

var cloudAgentStrictToolKey = sessiontools.StrictKey

func cloudAgentStrictToolsRejected(channelID, modelKey string) bool {
	return sessiontools.StrictRejected(&cloudAgentStrictToolRejections, channelID, modelKey)
}
func cloudAgentRememberStrictToolsRejected(channelID, modelKey string) {
	sessiontools.RememberStrictRejected(&cloudAgentStrictToolRejections, channelID, modelKey)
}
func (s *Host) cloudAgentStepStrictTools(state *cloudAgentRuntime) bool {
	if s == nil || s.repo == nil || state == nil {
		return false
	}
	if cloudAgentStrictToolsRejected(state.Request.ChannelID, state.Request.ChannelModelKey) {
		return false
	}
	channelModel, err := s.repo.ChannelModelByKey(state.Request.ChannelID, state.Request.ChannelModelKey)
	if err != nil || channelModel == nil || analytics.NormalizeCapability(channelModel.Capability) != "text" {
		return false
	}
	config, err := agentNormalizedCapability(s.ModelRuntime, channelModel)
	if err != nil || config == nil || config.Text == nil || config.Text.StrictTools == nil {
		return false
	}
	return *config.Text.StrictTools
}
func isAgentStrictToolsCompatibilityError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	var payloadErr providerPayloadError
	if errors.As(err, &payloadErr) {
		message += " " + strings.ToLower(payloadErr.Raw())
	}
	var httpErr providerHTTPError
	if errors.As(err, &httpErr) {
		message += " " + strings.ToLower(httpErr.Body)
	}
	return sessiontools.StrictCompatibility(message)
}

var applyAgentStrictTools = providertext.ApplyStrictTools
var stripAgentStrictTools = providertext.StripStrictTools

// The CLI catalog is always compiled from the same registry as Agent requests.
type canvasCLIHost struct{}

func (canvasCLIHost) Tools() json.RawMessage {
	tools := compileCloudAgentTools(CloudAgentRequest{CanvasID: "cli", PermissionMode: "auto", ContextScope: []string{"canvas"}})
	raw, err := json.Marshal(tools)
	if err != nil {
		panic(err)
	}
	return raw
}
func (canvasCLIHost) Runnable(name string) bool {
	if isCloudAgentConversationTool(name) {
		return false
	}
	_, registered := agentToolRegistry[name]
	return registered
}
func (canvasCLIHost) WriteTool(name string) bool {
	return canvasruntime.WriteTool(name) || canvasruntime.CanvasWriteTool(name)
}
func (canvasCLIHost) NextCallID() string { return "cli-" + kernel.NewID() }

func cloudAgentCLIInitialState(seed runops.CLISeed) (*cloudAgentRuntime, error) {
	var req CloudAgentRequest
	if err := json.Unmarshal(seed.Request, &req); err != nil {
		return nil, err
	}
	if err := validateCloudAgentRequest(&req); err != nil {
		return nil, err
	}
	_, policy, err := compileCloudAgentPoliciesForRuntime(req, nil, "", cloudAgentSkillRuntimeNative)
	if err != nil {
		return nil, err
	}
	return &cloudAgentRuntime{RuntimeRunID: seed.ID, Request: req, Policy: policy,
		Decisions: map[string]string{}, Events: []cloudAgentEvent{}, TaskIDs: []string{seed.ID}, PlaceholderTaskID: seed.ID,
		Canonical: cloudAgentCanonicalWithTools("", nil, req.Prompt, req, compileCloudAgentTools(req)),
	}, nil
}

func cloudAgentCanonicalPrewarmRecords(state *cloudAgentRuntime, items []map[string]any, note string) ([]map[string]any, error) {
	entries := make([]sessionprewarm.Entry, 0, len(items))
	for _, item := range items {
		arguments, err := json.Marshal(item["arguments"])
		if err != nil {
			return nil, err
		}
		entry := sessionprewarm.Entry{Tool: stringField(item, "tool"), Arguments: arguments}
		if result, ok := item["result"]; ok {
			raw, err := json.Marshal(result)
			if err != nil {
				return nil, err
			}
			entry.Result = raw
		} else {
			entry.Error = stringField(item, "error")
		}
		entries = append(entries, entry)
	}
	records, err := sessionprewarm.Records(cloudAgentPrewarmProjector{state: state}, entries, note)
	if err != nil {
		return nil, err
	}
	result := make([]map[string]any, 0, len(records))
	for _, raw := range records {
		var record map[string]any
		if err := json.Unmarshal(raw, &record); err != nil {
			return nil, err
		}
		result = append(result, record)
	}
	return result, nil
}

type cloudAgentPrewarmProjector struct{ state *cloudAgentRuntime }

func (p cloudAgentPrewarmProjector) ProjectPrewarmReceipt(tool string, raw json.RawMessage) (json.RawMessage, error) {
	var result any
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("预执行结果无法解析: %w", err)
	}
	result = cloudAgentReceiptForAgentWithState(p.state, tool, result, nil)
	encoded, err := sessionprewarm.Marshal(result)
	if err != nil {
		return nil, fmt.Errorf("预执行回执无法序列化: %w", err)
	}
	return encoded, nil
}

func (s *Host) canvasVideoModelReader() (interface {
	runops.VideoProfileReader
	VisionBudget(string, string) (runops.VisionBudget, error)
}, error) {
	if s == nil || s.AgentCanvasNodeHosts == nil {
		return nil, runops.ErrUnavailable
	}
	host, _, err := s.AgentCanvasNodeHosts(s.repo, "")
	if err != nil {
		return nil, err
	}
	reader, ok := host.(interface {
		runops.VideoProfileReader
		VisionBudget(string, string) (runops.VisionBudget, error)
	})
	if !ok || reader == nil {
		return nil, runops.ErrUnavailable
	}
	return reader, nil
}
func (s *Host) cloudAgentVisionBatchBudget(req CloudAgentRequest) (cloudAgentVisionBatchBudget, error) {
	if s == nil || s.repo == nil || req.ChannelID == "" || req.ChannelModelKey == "" {
		return cloudAgentVisionBatchBudget{}, kernel.BadAuthRequest("看图需要指定支持图片输入的渠道模型")
	}
	reader, err := s.canvasVideoModelReader()
	if err != nil {
		return cloudAgentVisionBatchBudget{}, err
	}
	budget, err := reader.VisionBudget(req.ChannelID, req.ChannelModelKey)
	return cloudAgentVisionBatchBudget{MaxImages: budget.MaxImages, MaxCost: budget.MaxCost}, err
}
func (s *Host) cloudAgentQueryModels(userID, canvasID, arguments string) (any, error) {
	if s == nil || s.AgentMedia == nil {
		return nil, mediaflow.ErrUnavailable
	}
	raw, err := s.AgentMedia.QueryCanvasModels(userID, canvasID, arguments)
	if err != nil {
		return nil, err
	}
	return decodeCloudAgentQuery[cloudAgentModelQueryResult](raw)
}

func agentNormalizedCapability(runtime *logicalmodel.Runtime, item *model.ChannelModel) (*generation.ModelCapabilityConfig, error) {
	if runtime == nil || item == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	raw, err := json.Marshal(item)
	if err != nil {
		return nil, err
	}
	state := logicalmodel.StateChannelWire{Record: *item, CapabilityJSON: item.CapabilityConfigJSON, Deleted: item.DeletedAt.Valid, DeletedAt: item.DeletedAt.Time}
	for _, tier := range item.PriceTiers {
		state.Tiers = append(state.Tiers, logicalmodel.StateTierWire{Record: tier, SelectorJSON: tier.SelectorJSON, Cost: tier.CostPricing, Deleted: tier.DeletedAt.Valid, DeletedAt: tier.DeletedAt.Time})
	}
	snapshot, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	raw, err = runtime.ChannelCapabilityRecordRaw(raw, snapshot)
	if err != nil {
		return nil, err
	}
	var result *generation.ModelCapabilityConfig
	err = logicalmodel.DecodeStateJSON(raw, &result)
	return result, err
}
func agentRouteCatalog(runtime *logicalmodel.Runtime) (*logicalmodel.CatalogSnapshot, error) {
	if runtime == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	raw, err := runtime.RouteCatalogStateRaw()
	if err != nil {
		return nil, err
	}
	return logicalmodel.DecodeRouteCatalogState(raw)
}

// Shared checkpoint and wire conversion; rules and IO execute in their owners.
func cloudAgentReadCanvasCommand(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, services ...*Host) (any, error) {
	if canvasruntime.WriteCall(call) {
		return nil, cloudAgentCanvasCommandReadOnlyError(call)
	}
	return firstService(services...).readCanvasCommandFacade(repo, userID, state, call)
}
func cloudAgentReadDramaEpisodeTool(service *Host, userID string, state *cloudAgentRuntime, call cloudAgentCall) (any, error) {
	if service == nil || state == nil {
		return nil, errors.New("短剧分集读取缺少服务上下文")
	}
	return service.cloudAgentReadDramaEpisode(userID, state, call)
}
func cloudAgentReadModels(service *Host, userID string, state *cloudAgentRuntime, call cloudAgentCall) (any, error) {
	if service == nil || state == nil {
		return nil, errors.New("Agent 模型目录工具缺少服务上下文")
	}
	return service.cloudAgentQueryModels(userID, state.Request.CanvasID, call.Function.Arguments)
}
func cloudAgentReadWebSearch(service *Host, state *cloudAgentRuntime, call cloudAgentCall) (any, error) {
	if service == nil || state == nil || !state.Request.WebSearchEnabled {
		return nil, kernel.Forbidden("本轮未启用联网搜索")
	}
	var args struct {
		Query string `json:"query"`
	}
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	return service.agentWebSearch(args.Query)
}
func cloudAgentReadNodeTypes(call cloudAgentCall) (any, error) {
	var args struct {
		NodeType string `json:"nodeType"`
	}
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	return cloudAgentNodeTypesFiltered(args.NodeType)
}
func cloudAgentReadStoryboardTool(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, services ...*Host) (any, error) {
	svc := firstService(services...)
	if svc == nil || svc.AgentStoryboardAdapter == nil || state == nil {
		return nil, runops.ErrUnavailable
	}
	raw, err := runops.ReadStoryboardTool(svc.AgentStoryboardAdapter, repo, userID, state.Request.CanvasID, call)
	return canvasRuleResult(raw, err)
}
func agentBusinessRead(s *Host, repo *repository.Repository) (runops.BusinessReadPort, error) {
	if s == nil || repo == nil || s.AgentBusinessReadForStore == nil {
		return nil, fmt.Errorf("agent business read binding: %w", runops.ErrUnavailable)
	}
	port, err := s.AgentBusinessReadForStore(repo)
	if err != nil {
		return nil, fmt.Errorf("agent business read factory: %w", err)
	}
	if nilReadPort(port) {
		return nil, fmt.Errorf("agent business read factory returned nil: %w", runops.ErrUnavailable)
	}
	return port, nil
}
func cloudAgentReadBatchTable(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, services ...*Host) (any, error) {
	if state == nil {
		return nil, runops.ErrUnavailable
	}
	port, err := agentBusinessRead(firstService(services...), repo)
	if err != nil {
		return nil, err
	}
	return canvasRuleResult(port.ReadBatchTable(userID, state.Request.CanvasID, call.Function.Arguments))
}
func cloudAgentReadTask(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, services ...*Host) (any, error) {
	if state == nil {
		return nil, runops.ErrUnavailable
	}
	var args struct {
		TaskID string `json:"taskId"`
	}
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	port, err := agentBusinessRead(firstService(services...), repo)
	if err != nil {
		return nil, err
	}
	scope := agentBusinessScope(state.Request)
	return canvasRuleResult(port.ReadTask(runops.ScopedTaskRead{UserID: userID, ScopeType: scope.Type, ScopeID: scope.ID, Isolated: state.Context != nil, Call: call}, func(row *model.CloudAgentExecution) (runops.Scope, error) {
		if row == nil {
			return runops.Scope{}, runops.ErrUnavailable
		}
		decoded, err := cloudAgentDecode(row)
		current := agentBusinessScope(decoded.Request)
		return runops.Scope{Type: current.Type, ID: current.ID}, err
	}))
}

const cloudAgentMaxEmptyOutputNudges = agentruntime.MaxEmptyOutputNudges

func cloudAgentFailureFacts(task *model.Task) agentruntime.TaskFailure {
	if task == nil {
		return agentruntime.TaskFailure{}
	}
	return agentruntime.TaskFailure{ID: task.ID, Status: string(task.Status), Operation: task.Operation, Error: task.Error}
}

func cloudAgentTruncatedToolArguments(task *model.Task) bool {
	return task != nil && agentruntime.TruncatedToolArguments(cloudAgentFailureFacts(task))
}

func cloudAgentStopRetryView(state *cloudAgentRuntime) *agentruntime.StopRetryState {
	if state == nil {
		return nil
	}
	return &agentruntime.StopRetryState{TruncatedStepEscalated: state.TruncatedStepEscalated, ForceThinkingOff: state.ForceThinkingOff, BoostStepOutputBudget: state.BoostStepOutputBudget, EscalationRestore: state.EscalationRestore}
}

func cloudAgentStopRetryWriteback(state *cloudAgentRuntime, view *agentruntime.StopRetryState) {
	if state == nil || view == nil {
		return
	}
	state.TruncatedStepEscalated = view.TruncatedStepEscalated
	state.ForceThinkingOff = view.ForceThinkingOff
	state.BoostStepOutputBudget = view.BoostStepOutputBudget
	state.EscalationRestore = view.EscalationRestore
}

func cloudAgentStepStopDisposition(state *cloudAgentRuntime, kind string) string {
	return agentruntime.CloudAgentStepStopDisposition(cloudAgentStopRetryView(state), kind)
}

func cloudAgentAdoptRecovery(state *cloudAgentRuntime, next agentruntime.RecoveryState) {
	cloudAgentStopRetryWriteback(state, &next.Stop)
	state.EmptyOutputNudged, state.EmptyOutputEscalated = next.Output.EmptyNudges, next.Output.EmptyEscalations
	state.ForceThinkingOff, state.BoostStepOutputBudget = next.Output.ForceThinkingOff, next.Output.BoostOutput
}

func cloudAgentRecoveryPorts(state *cloudAgentRuntime) runlife.RecoveryPorts {
	if state == nil {
		return runlife.RecoveryPorts{}
	}
	return runlife.RecoveryPorts{
		State: agentruntime.RecoveryState{
			Output: agentruntime.RecoveryFacts{EmptyNudges: state.EmptyOutputNudged, EmptyEscalations: state.EmptyOutputEscalated, ForceThinkingOff: state.ForceThinkingOff, BoostOutput: state.BoostStepOutputBudget},
			Stop:   *cloudAgentStopRetryView(state),
		},
		Adopt:           func(next agentruntime.RecoveryState) { cloudAgentAdoptRecovery(state, next) },
		ClearActiveTask: func() { state.ActiveTaskID = "" },
		ClearCalls:      func() { state.Calls = nil; state.CallIndex = 0 },
		Context: func(context agentruntime.RecoveryContext) {
			state.Canonical.Messages = append(state.Canonical.Messages, canvasruntime.RuntimeContextMessage(canvasruntime.RuntimeContext{Kind: canvasruntime.RuntimeContextKind(context.Kind), Detail: context.Detail, MaxOutputBytes: context.MaxOutputBytes, MaxToolCalls: context.MaxToolCalls}))
		},
		Event: func(runID, kind string, payload json.RawMessage) {
			state.event(runID, kind, contextMetricResult(payload, nil))
		},
	}
}

func cloudAgentRestoreEscalationSwitches(state *cloudAgentRuntime) {
	if state != nil {
		runlife.RestoreRecoveredStep(cloudAgentRecoveryPorts(state))
	}
}

func cloudAgentEscalateTruncatedStep(runID string, state *cloudAgentRuntime) {
	if state != nil {
		_ = runlife.EscalateTruncatedStep(runID, cloudAgentRecoveryPorts(state))
	}
}

func cloudAgentCorrectStep(s *Host, run *model.CloudAgentExecution, state *cloudAgentRuntime, request agentruntime.RecoveryRequest, ignoreApplyError bool) error {
	var current *model.CloudAgentExecution
	return pi.CorrectStepOutput(run.ID, request, pi.StepRecoveryPorts{
		Mutate: func(apply func() error) error {
			return s.repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(row *model.CloudAgentExecution, _ *repository.Repository) error {
				current = row
				return apply()
			})
		},
		Recovery:         cloudAgentRecoveryPorts(state),
		Save:             func() error { return cloudAgentSave(current, state) },
		IgnoreApplyError: ignoreApplyError,
	})
}

func (s *Host) correctCloudAgentOutput(run *model.CloudAgentExecution, state *cloudAgentRuntime, violation string) error {
	return cloudAgentCorrectStep(s, run, state, agentruntime.RecoveryRequest{Kind: agentruntime.RecoveryInvalidOutput, Detail: violation, MaxOutputBytes: cloudAgentMaxOutputBytes, Limits: agentruntime.CallLimits(state.callLimits())}, false)
}

func (s *Host) correctCloudAgentTruncatedCalls(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	return cloudAgentCorrectStep(s, run, state, agentruntime.RecoveryRequest{Kind: agentruntime.RecoveryTruncatedArguments}, false)
}

// cloudAgentEmptyModelOutput 判断模型任务是不是「上游成功、但正文与工具调用都为空」。
// 开思考时偶发只流 reasoning、可见正文和工具调用都空，解析层会归为「没有返回内容」。
func cloudAgentEmptyModelOutput(task *model.Task) bool {
	return task != nil && agentruntime.EmptyModelOutput(cloudAgentFailureFacts(task))
}

// cloudAgentStreamStalled 判断模型步是不是被中转在流中途掐断：中转以 200 开流，模型在生成长工具参数时
// 长时间没有输出，中转超过空闲时限后在流内回一条错误。请求已发出且无工具调用落地，重发同一步是安全的。
func cloudAgentStreamStalled(task *model.Task) bool {
	return task != nil && agentruntime.StreamStalled(cloudAgentFailureFacts(task))
}
func (s *Host) correctCloudAgentEmptyOutput(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	return cloudAgentCorrectStep(s, run, state, agentruntime.RecoveryRequest{Kind: "empty_output"}, true)
}
func cloudAgentToolCallSummary(call cloudAgentCall) string {
	var args struct {
		Summary string `json:"summary"`
	}
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &args); err != nil {
		return ""
	}
	return strings.TrimSpace(args.Summary)
}
func cloudAgentFailBlockedCompletion(current *model.CloudAgentExecution, state *cloudAgentRuntime, runID string, block cloudAgentCompletionBlock) error {
	message := cloudAgentCompletionExhaustedMessage(block)
	current.Status = "failed"
	current.FailureMessage = kernel.TruncateRunes(message, 1000)
	cloudAgentDropInterjections(runID, "本轮已结束："+kernel.TruncateRunes(message, 120), state)
	state.event(runID, "run_failed", map[string]any{
		"text": message, "reason": cloudAgentCompletionBlockedReason,
		"blockers": block.Blockers, "attempts": block.Attempt,
	})
	return cloudAgentSave(current, state)
}

var cloudAgentSafeUserMessage = canvasruntime.CloudAgentSafeUserMessage
var cloudAgentModelFailure = canvasruntime.CloudAgentModelFailure
