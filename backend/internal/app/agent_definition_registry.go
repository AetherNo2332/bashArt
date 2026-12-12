package app

import (
	"maps"
	"slices"

	"yingce/backend/internal/agentprofiles"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type AgentDefinition struct {
	ID                 string
	Version            int
	BusinessType       string
	IsDefault          bool
	BusinessTools      []string
	SkillIDs           []string
	DefaultSkillScopes []string
	AllowUserSkills    bool
	MemoryPolicy       string
	InteractionPolicy  string
	ReadOnly           bool
	authorize          agentObjectAuthorizer
	tools              map[string]agentToolRegistration
}

type agentObjectAuthorizer func(*Service, string, CloudAgentRequest) (*model.CanvasProject, error)

// agentDefinitionVersion aliases the shared registry key so the tool registry
// and this adapter read the same version index.
type agentDefinitionVersion = agentprofiles.DefinitionKey

// agentDefinitionRegistry keeps the executable payload (tool map and object
// authorizer) next to the shared version index. Registry rules live in
// internal/agentprofiles; this adapter only binds app-owned hooks.
type agentDefinitionRegistry struct {
	core     *agentprofiles.DefinitionRegistry[AgentDefinition]
	latest   map[string]AgentDefinition
	versions map[agentDefinitionVersion]AgentDefinition
	tools    map[string]agentToolRegistration
}

var defaultAgentDefinitionRegistry *agentDefinitionRegistry

func init() {
	agentToolRegistry = builtinAgentToolRegistry()
	drama := AgentDefinition{
		ID: "drama.analysis", Version: 1, BusinessType: "drama", IsDefault: true, ReadOnly: true,
		BusinessTools: []string{"task_get", "drama_read_episode"}, MemoryPolicy: "off",
		DefaultSkillScopes: []string{"global", "drama"},
	}
	// v2 是 Skill-only read 合同的短剧定义：分集改用 drama_read_episode，交互式升到 v3。
	scopedDrama := drama
	scopedDrama.Version = 2
	interactiveDrama := scopedDrama
	interactiveDrama.Version = 3
	interactiveDrama.InteractionPolicy = "ask_user"
	platform := AgentDefinition{
		ID: "platform.default", Version: 1, BusinessType: AgentPlatformBusinessType, IsDefault: true, ReadOnly: true,
		BusinessTools: []string{}, AllowUserSkills: false,
		InteractionPolicy: "ask_user", MemoryPolicy: "off",
	}
	registry, err := newAgentDefinitionRegistry([]AgentDefinition{
		{
			ID: "canvas.default", Version: 2, BusinessType: "canvas", IsDefault: true,
			BusinessTools: []string{
				"director", "canvas_list_node_types", "canvas_list_assets", "shortplay_list_assets", "canvas_read_content", "canvas_search_nodes",
				"canvas_get_state", "canvas_read_batch_table", "task_get", "canvas_inspect_image", "canvas_undo",
				"canvas",
				"canvas_redo", "canvas_bind_asset", "shortplay_asset", "model_list", "storyboard", "canvas_create_character",
				"canvas_edit_batch_table", "canvas_apply_ops", "canvas_arrange_nodes", "generate_media", "media_batch_control", "canvas_build_board", "canvas_preflight",
				"web_search", "conversation_status", "conversation_create", "conversation_send",
			},
			AllowUserSkills: true, InteractionPolicy: "ask_user", MemoryPolicy: "off",
			DefaultSkillScopes: []string{"global", "canvas"},
		},
		drama, scopedDrama, interactiveDrama, platform,
	})
	if err != nil {
		panic(err)
	}
	defaultAgentDefinitionRegistry = registry
}

func newAgentDefinitionRegistry(definitions []AgentDefinition) (*agentDefinitionRegistry, error) {
	return newAgentRegistry(definitions, nil)
}

func newAgentRegistry(definitions []AgentDefinition, additionalTools []agentToolRegistration) (*agentDefinitionRegistry, error) {
	registry := &agentDefinitionRegistry{tools: maps.Clone(agentToolRegistry)}
	for _, tool := range additionalTools {
		tool.order = len(registry.tools)
		if err := registerAgentTool(registry.tools, tool); err != nil {
			return nil, err
		}
	}
	core, err := agentprofiles.NewDefinitionRegistry([]AgentDefinition(nil), agentDefinitionMeta, cloneAgentDefinition)
	if err != nil {
		return nil, err
	}
	registry.core = core
	registry.latest = core.Latest()
	registry.versions = core.Versions()
	for _, definition := range definitions {
		if err := registry.add(definition); err != nil {
			return nil, err
		}
	}
	if err := core.ValidateDefaults(); err != nil {
		return nil, err
	}
	return registry, nil
}

// add binds app-owned tool and authorizer hooks before the shared registry
// applies its version, conflict and default rules.
func (registry *agentDefinitionRegistry) add(definition AgentDefinition) error {
	definition.tools = registry.tools
	if err := validateAgentDefinition(definition); err != nil {
		return err
	}
	if definition.authorize == nil {
		definition.authorize = agentBuiltinObjectAuthorizer(definition.BusinessType)
	}
	return registry.core.Add(definition)
}

func agentDefinitionMeta(definition AgentDefinition) agentprofiles.DefinitionMeta {
	return definition.definition().Meta()
}

func (definition AgentDefinition) definition() agentprofiles.Definition {
	return agentprofiles.Definition{
		ID: definition.ID, Version: definition.Version, BusinessType: definition.BusinessType, IsDefault: definition.IsDefault,
		BusinessTools: definition.BusinessTools, SkillIDs: definition.SkillIDs, DefaultSkillScopes: definition.DefaultSkillScopes,
		AllowUserSkills: definition.AllowUserSkills, MemoryPolicy: definition.MemoryPolicy,
		InteractionPolicy: definition.InteractionPolicy, ReadOnly: definition.ReadOnly,
	}
}

func cloneAgentDefinition(definition AgentDefinition) AgentDefinition {
	definition.BusinessTools = slices.Clone(definition.BusinessTools)
	definition.SkillIDs = slices.Clone(definition.SkillIDs)
	definition.DefaultSkillScopes = slices.Clone(definition.DefaultSkillScopes)
	return definition
}

func (s *Service) agentDefinitionRegistry() *agentDefinitionRegistry {
	if s.agentDefinitions != nil {
		return s.agentDefinitions
	}
	return defaultAgentDefinitionRegistry
}

func (s *Service) ResolveAgentDefinition(businessType, definitionID string) (AgentDefinition, error) {
	definition, ok := s.agentDefinitionRegistry().core.Resolve(businessType, definitionID)
	if !ok {
		err := kernel.BadAuthRequest("该业务未注册所选 Agent 配置")
		err.Reason = "agent_definition_unavailable"
		return AgentDefinition{}, err
	}
	return definition, nil
}

func (s *Service) resolveFrozenAgentDefinition(snapshot *AgentCapabilitySnapshot) (AgentDefinition, error) {
	definition, ok := s.agentDefinitionRegistry().core.Frozen(snapshot.DefinitionID, snapshot.DefinitionVersion)
	if !ok || definition.BusinessType != snapshot.BusinessType {
		err := kernel.NewAppError(409, "本轮冻结的 Agent 配置版本不可用")
		err.Reason = "agent_definition_version_unavailable"
		return AgentDefinition{}, err
	}
	return definition, nil
}
