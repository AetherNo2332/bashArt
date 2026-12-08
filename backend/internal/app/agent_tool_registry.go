package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	agentcapability "yingce/backend/internal/agent/capability"
	agentread "yingce/backend/internal/agent/read"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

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

// 工具命名合同与 Schema 完整性在 internal/agent/tool；这里只叠加平台前缀策略。
func registerAgentTool(tools map[string]agentToolRegistration, tool agentToolRegistration) error {
	if !agenttool.ValidName(tool.name) ||
		strings.HasPrefix(tool.name, "agent_tools_") ||
		!agentToolRegistrationSchemaValid(tool.name, tool.schema) ||
		tool.version <= 0 || tool.execute == nil || tools[tool.name].version != 0 ||
		(!tool.platform && len(tool.businesses) == 0) {
		return agentCapabilityConfigurationError("工具注册无效或重复", tool.name)
	}
	for _, variant := range []map[string]any{tool.readOnlySchema} {
		if variant != nil && !agentToolRegistrationSchemaValid(tool.name, variant) {
			return agentCapabilityConfigurationError("工具 Schema 变体无效", tool.name)
		}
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
	if validateCloudAgentID(definition.ID, "Agent 配置 ID", 80) != nil || definition.Version <= 0 || definition.BusinessType == "" {
		return fmt.Errorf("invalid Agent definition identity %q v%d", definition.ID, definition.Version)
	}
	if definition.authorize == nil && agentBuiltinObjectAuthorizer(definition.BusinessType) == nil {
		return fmt.Errorf("missing object authorizer for %q", definition.BusinessType)
	}
	if definition.BusinessTools == nil {
		return fmt.Errorf("Agent definition %q must declare businessTools", definition.ID)
	}
	seen := make(map[string]bool)
	for _, name := range definition.BusinessTools {
		tool := definition.toolRegistrations()[name]
		if seen[name] || !tool.appliesToDefinition(definition) {
			return agentCapabilityConfigurationError("业务工具未知、重复或不适用于该业务", name)
		}
		seen[name] = true
	}
	if definition.MemoryPolicy != "" && definition.MemoryPolicy != "off" && definition.MemoryPolicy != "scope" {
		return fmt.Errorf("invalid Agent memory policy in %q", definition.ID)
	}
	if definition.InteractionPolicy != "" && definition.InteractionPolicy != "ask_user" {
		return fmt.Errorf("invalid Agent interaction policy in %q", definition.ID)
	}
	return validateAgentDefaultSkillScopes(definition)
}

func validateAgentDefaultSkillScopes(definition AgentDefinition) error {
	for index, scope := range definition.DefaultSkillScopes {
		if (scope != "global" && scope != definition.BusinessType) || slices.Contains(definition.DefaultSkillScopes[:index], scope) {
			return fmt.Errorf("invalid default Skill scope %q in %q", scope, definition.ID)
		}
	}
	return nil
}

func (tool agentToolRegistration) appliesToDefinition(definition AgentDefinition) bool {
	return tool.execute != nil && !tool.platform && slices.Contains(tool.businesses, definition.BusinessType) &&
		(!definition.ReadOnly || !tool.writeOnly)
}

// AgentCapabilityAdmission / AgentCapabilitySnapshot 的契约与编译规则在
// internal/agent/capability；app 保留别名供云端 Agent 运行时与测试直接使用。
type AgentCapabilityAdmission = agentcapability.Admission

type AgentCapabilitySnapshot = agentcapability.Snapshot

// CompileAgentCapabilities freezes the tool versions a run may execute. The
// generic read tool exists only when this run was admitted with enabled Skills;
// business content belongs to each business's own named tools.
func CompileAgentCapabilities(definition AgentDefinition, admission AgentCapabilityAdmission) (AgentCapabilitySnapshot, error) {
	return agentcapability.Compile(agentCapabilityPolicy(definition), admission, definition.toolVersionLookup())
}

func agentCapabilityPolicy(definition AgentDefinition) agentcapability.Policy {
	return agentcapability.Policy{
		DefinitionID: definition.ID, DefinitionVersion: definition.Version, BusinessType: definition.BusinessType,
		BusinessTools: definition.BusinessTools, ReadOnly: definition.ReadOnly,
		InteractionPolicy: definition.InteractionPolicy, MemoryPolicy: definition.MemoryPolicy,
	}
}

// toolVersionLookup 把注册表投影成规则包需要的版本查询；执行器缺失即不可用。
func (definition AgentDefinition) toolVersionLookup() agentcapability.ToolVersionLookup {
	return func(name string) (int, bool) {
		tool := definition.toolRegistrations()[name]
		if tool.execute == nil {
			return 0, false
		}
		return tool.version, true
	}
}

func compileAgentRunCapabilityDirectory(definition AgentDefinition, req CloudAgentRequest, hasSkills bool) (AgentCapabilitySnapshot, []map[string]any, error) {
	if err := validateAgentDefinition(definition); err != nil {
		return AgentCapabilitySnapshot{}, nil, err
	}
	capabilities, err := CompileAgentCapabilities(definition, AgentCapabilityAdmission{VisionEnabled: req.VisionEnabled, HasSkills: hasSkills})
	if err != nil {
		return AgentCapabilitySnapshot{}, nil, err
	}
	var selected []agentToolRegistration
	for name := range capabilities.Tools {
		tool := definition.toolRegistrations()[name]
		if tool.eligible(req) {
			selected = append(selected, tool)
		} else {
			delete(capabilities.Tools, name)
		}
	}
	sort.Slice(selected, func(left, right int) bool { return selected[left].order < selected[right].order })
	tools := make([]map[string]any, 0, len(selected))
	for _, tool := range selected {
		if tool.writeOnly || (!req.readOnlyProfile && tool.readOnlySchema != nil && cloudAgentWrite(tool.name)) {
			capabilities.WriteTools = append(capabilities.WriteTools, tool.name)
		}
		tools = append(tools, tool.modelSchema(req))
	}
	return capabilities, tools, nil
}

func (tool agentToolRegistration) eligible(req CloudAgentRequest) bool {
	if req.readOnlyProfile && tool.writeOnly {
		return false
	}
	return tool.allowed == nil || tool.allowed(req)
}

func (tool agentToolRegistration) modelSchema(req CloudAgentRequest) map[string]any {
	switch {
	case req.readOnlyProfile && tool.readOnlySchema != nil:
		return tool.readOnlySchema
	default:
		return tool.schema
	}
}

func compileRegisteredAgentTools(req CloudAgentRequest, runtimeMode string, capabilities *AgentCapabilitySnapshot) []map[string]any {
	tools := compileCloudAgentToolsForRuntime(req, runtimeMode)
	if capabilities == nil {
		return tools
	}
	return slices.DeleteFunc(tools, func(tool map[string]any) bool {
		name := stringField(tool["function"].(map[string]any), "name")
		return capabilities.Tools[name] == 0
	})
}

func cloudAgentRunAllowsTool(state *cloudAgentRuntime, name string) bool {
	req := state.Request
	if state.Capabilities != nil {
		err := agentread.AuthorizeDirectory(agentread.Directory{
			Version: state.Capabilities.DirectoryVersion, Tools: state.Capabilities.Tools,
			ReadOnly: state.Capabilities.ReadOnly, WriteTools: state.Capabilities.WriteTools,
		}, name)
		if err == nil {
			// 冻结目录已经按运行条件裁剪过一次；这里按当前角色再校验一次，避免目录与
			// 运行态不一致时把写入或平台控制工具放出权限边界。
			return true
		}
		if !errors.Is(err, agentread.ErrNoDirectory) {
			return false
		}
	}
	return cloudAgentToolAllowed(req, name)
}

func (s *Service) authorizeAgentRunTool(run *model.CloudAgentExecution, state *cloudAgentRuntime, name string) error {
	if !cloudAgentRunAllowsTool(state, name) {
		return kernel.Forbidden("工具未获本轮权限授权")
	}
	registration := s.agentDefinitionRegistry().tools[name]
	if state.Capabilities == nil || registration.execute == nil || state.Capabilities.Tools[name] != registration.version {
		return kernel.Forbidden("本轮工具执行器版本不可用")
	}
	return s.authorizeRegisteredAgentRun(run, state)
}

func (s *Service) checkRegisteredAgentToolBeforeDispatch(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) error {
	if state.Capabilities == nil {
		return nil
	}
	name := call.Function.Name
	parameters, disclosed := cloudAgentAdvertisedTool(state, name)
	if !disclosed || !cloudAgentRunAllowsTool(state, name) {
		return kernel.Forbidden("工具未获本轮权限授权")
	}
	if err := s.authorizeAgentRunTool(run, state, name); err != nil {
		return err
	}
	return validateCloudAgentToolArguments(parameters, call.Function.Arguments)
}

// isCloudAgentConversationTool 标记会话族工具的独立执行类别。
// 本地 conversation 工具不进画布写/审批通道，必须在单点分派里单独认领。
func isCloudAgentConversationTool(name string) bool {
	switch name {
	case "conversation_status", "conversation_create", "conversation_send":
		return true
	}
	return false
}

// cloudAgentToolDispatchRequest 是一次工具分派的全部输入。消费者按会话族、
// 冻结注册表和回退路由三层认领；分派骨架在 internal/agent/tool。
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
	return cloudAgentToolDispatcher.Dispatch(request.call.Function.Name, request)
}

func dispatchCloudAgentConversationConsumer(request cloudAgentToolDispatchRequest) (bool, error) {
	if !request.allowed || !isCloudAgentConversationTool(request.call.Function.Name) {
		return false, nil
	}
	return true, request.service.dispatchCloudAgentConversationTool(request.run, request.state, request.call, true)
}

func dispatchCloudAgentRegisteredConsumer(request cloudAgentToolDispatchRequest) (bool, error) {
	if request.state == nil || request.state.Capabilities == nil || !request.allowed {
		return false, nil
	}
	registration := request.service.agentDefinitionRegistry().tools[request.call.Function.Name]
	if registration.execute == nil || registration.version != request.state.Capabilities.Tools[request.call.Function.Name] {
		return true, request.service.recordCloudAgentToolReceipt(request.run, request.state, request.call, nil, agentCapabilityConfigurationError("冻结工具执行器不可用", request.call.Function.Name))
	}
	return true, registration.execute(request.service, request.run, request.state, request.call, true)
}

func dispatchCloudAgentToolFallback(request cloudAgentToolDispatchRequest) (bool, error) {
	if handled, err := dispatchCloudAgentRegisteredConsumer(request); handled {
		return true, err
	}
	return true, request.service.routeCloudAgentToolCall(request.run, request.state, request.call, request.allowed)
}

func (s *Service) dispatchRegisteredAgentTool(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, allowed bool) error {
	return cloudAgentDispatchTool(cloudAgentToolDispatchRequest{
		service: s, run: run, state: state, call: call, allowed: allowed,
	})
}

// 两态切换：只读配置（readOnlyProfile）不允许提到 auto；platform/drama 是无写工具的
// 只读业务，同样不允许提到 auto（删掉 read_only 权限态后，这条不变量从模式名改由
// 业务类型表达）。有写工具的画布业务两态可切。
func agentRunPermissionPermitted(state *cloudAgentRuntime, mode string) bool {
	if mode == "auto" {
		scope := agentBusinessScope(state.Request).Type
		if scope == AgentPlatformBusinessType || scope == "drama" {
			return false
		}
	}
	if state.Capabilities != nil {
		return !state.Capabilities.ReadOnly
	}
	return agentBusinessScope(state.Request).Type != "drama"
}

func (s *Service) authorizeRegisteredAgentRun(run *model.CloudAgentExecution, state *cloudAgentRuntime) error {
	if err := s.verifyAgentCapabilityDirectory(state); err != nil {
		return err
	}
	scope := agentBusinessScope(state.Request)
	if err := agentRequireIsolatedContext(state.Context, run.UserID, scope); err != nil {
		return err
	}
	if state.Capabilities.BusinessType != scope.Type {
		return kernel.Forbidden("本轮 Agent 配置不属于当前业务")
	}
	definition := s.agentDefinitionRegistry().versions[agentDefinitionVersion{ID: state.Capabilities.DefinitionID, Version: state.Capabilities.DefinitionVersion}]
	_, err := definition.authorize(s, run.UserID, state.Request)
	return err
}
