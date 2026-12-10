package capabilitiesview

import (
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"yingce/backend/internal/agent/capability"
	agentruntime "yingce/backend/internal/agent/runtime"
	agentscheduler "yingce/backend/internal/agent/scheduler"
	"yingce/backend/internal/agentprofiles"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/skills/defaults"
)

var (
	agentProfilesOnce     sync.Once
	agentProfilesRegistry *agentprofiles.Registry
)

// defaultAgentProfiles 是 P3 起的唯一业务配置来源；加载失败时保留 nil，能力视图回退到
// 现有 Definition 映射，保证启动期不会因为配置包损坏而整体不可用。
func defaultAgentProfiles() *agentprofiles.Registry {
	agentProfilesOnce.Do(func() {
		registry, err := agentprofiles.LoadDefault()
		if err == nil {
			agentProfilesRegistry = registry
		}
	})
	return agentProfilesRegistry
}

// The wire DTOs live in internal/agentprofiles so non-HTTP callers can project
// the same profile surface. The aliases keep existing app call sites compiling.
type (
	AgentModelRequirements     = agentprofiles.ModelRequirements
	AgentContextCompactionAPI  = agentprofiles.ContextCompactionAPI
	AgentPanelControlsView     = agentprofiles.PanelControlsView
	AgentPanelCapabilitiesView = agentprofiles.PanelCapabilitiesView
	AgentWebSearchFeatureView  = agentprofiles.WebSearchFeatureView
	AgentFeaturesView          = agentprofiles.FeaturesView
	AgentCreditsBudgetView     = agentprofiles.CreditsBudgetView
	AgentStepsBudgetView       = agentprofiles.StepsBudgetView
	AgentGenerationBudgetView  = agentprofiles.GenerationBudgetView
	AgentBudgetsView           = agentprofiles.BudgetsView
)
type AgentCapabilitiesView struct {
	Version                 int                                `json:"version"`
	Scope                   agentruntime.BusinessScope         `json:"scope"`
	AgentDefinitionID       string                             `json:"agentDefinitionId"`
	AgentDefinitionVersion  int                                `json:"agentDefinitionVersion"`
	PermissionModes         []string                           `json:"permissionModes"`
	ContextScopes           []string                           `json:"contextScopes"`
	Skills                  bool                               `json:"skills"`
	AllowUserSkills         bool                               `json:"allowUserSkills"`
	WriteTools              bool                               `json:"writeTools"`
	BusinessTools           []string                           `json:"businessTools"`
	Tools                   []string                           `json:"tools"`
	DefaultSkills           defaults.AgentSkillDefaultsSummary `json:"defaultSkills"`
	ModelRequirements       AgentModelRequirements             `json:"modelRequirements"`
	InteractionPolicy       string                             `json:"interactionPolicy,omitempty"`
	MemoryPolicy            string                             `json:"memoryPolicy"`
	Availability            agentscheduler.AgentAvailability   `json:"availability"`
	CapabilitySetVersion    string                             `json:"capabilitySetVersion,omitempty"`
	CapabilitySetHash       string                             `json:"capabilitySetHash,omitempty"`
	NodeTypes               []string                           `json:"nodeTypes,omitempty"`
	ContextCompactionPolicy *AgentContextCompactionAPI         `json:"contextCompaction,omitempty"`
	Panel                   AgentPanelCapabilitiesView         `json:"panel"`
	Features                AgentFeaturesView                  `json:"features"`
	Budgets                 AgentBudgetsView                   `json:"budgets"`
}

// 授权是运行时状态，不放进 Profile；capabilities 只带首屏快照，写入走 /agent/scopes/.../features/...
// AgentCapabilities resolves UI capabilities from the same registered
// definition and object authorizer used for admission. It never broadens the
// run's frozen tool directory.
func (s *Service) AgentCapabilities(userID string, scope agentruntime.BusinessScope, definitionID string) (*AgentCapabilitiesView, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	if userID == "" {
		return nil, kernel.Unauthorized("请先登录")
	}
	canonical, err := s.NormalizeScope(userID, scope)
	if err != nil {
		return nil, err
	}
	definition, err := s.ResolveDefinition(canonical.Type, definitionID)
	if err != nil {
		return nil, err
	}
	authRequest := agentruntime.CloudAgentRequest{Scope: &canonical, AgentDefinitionID: definition.ID, PermissionMode: "request_approval", ReadOnlyProfile: definition.ReadOnly}
	if canonical.Type == "canvas" {
		authRequest.CanvasID = canonical.ID
		authRequest.ContextScope = []string{"canvas"}
	}
	if err := s.AuthorizeDefinition(definition.ID, userID, authRequest); err != nil {
		return nil, err
	}
	compileRequest := authRequest
	if !definition.ReadOnly {
		compileRequest.PermissionMode = "auto"
	}
	capabilities, tools, err := s.CompileDirectory(definition.ID, compileRequest, false)
	if err != nil {
		return nil, err
	}
	names, err := toolNames(tools)
	if err != nil {
		return nil, err
	}
	defaultSkills, err := s.defaultSkillsSummary(userID, canonical.Type, definition)
	if err != nil {
		return nil, err
	}
	availability, err := s.Availability()
	if err != nil {
		return nil, err
	}
	permissionModes := []string{"request_approval", "auto"}
	if definition.ReadOnly {
		permissionModes = []string{"request_approval"}
	}
	view := &AgentCapabilitiesView{
		Version: 4, Scope: canonical,
		AgentDefinitionID: definition.ID, AgentDefinitionVersion: definition.Version,
		PermissionModes: permissionModes, ContextScopes: []string{canonical.Type},
		Skills:          definition.AllowUserSkills || len(definition.DefaultSkillScopes) > 0 || len(definition.SkillIDs) > 0,
		AllowUserSkills: definition.AllowUserSkills,
		WriteTools:      len(capabilities.WriteTools) > 0, BusinessTools: slices.Clone(definition.BusinessTools),
		Tools: names, DefaultSkills: defaultSkills,
		ModelRequirements: AgentModelRequirements{Text: true, ToolCalling: true, StreamOutput: true},
		InteractionPolicy: definition.InteractionPolicy, MemoryPolicy: definition.MemoryPolicy,
		Availability: availability,
	}
	if canonical.Type == "canvas" {
		set := s.CapabilitySet()
		view.CapabilitySetVersion, view.CapabilitySetHash, view.NodeTypes = set.Version, set.Hash, set.Nodes
		view.ModelRequirements.Vision = true
	}
	view.Panel, view.Features, view.Budgets = agentPanelSurface(s, definition, canonical, permissionModes)
	if s.PublicScope != nil {
		view.Scope = s.PublicScope(canonical)
	}
	return view, nil
}

// agentPanelSurface 是 v4 的 P1 实现：先由现有 Definition/业务类型映射；P3 改由 Profile 生成。
// agentProfilePromptSource 是 Profile 片段的编译结果，供 P3 的提示词接线使用。
// 默认关闭（CANVAS_AGENT_PROFILE_PROMPTS=1 才生效），保证旧运行合同不变。
type agentProfilePromptSource struct {
	Text    string
	ID      string
	Version int
	Hash    string
}

func profilePromptSource(businessType string, req agentruntime.CloudAgentRequest) (agentProfilePromptSource, bool) {
	compiled, ok := defaultAgentProfiles().Resolve(businessType, req.AgentDefinitionID)
	if !ok {
		return agentProfilePromptSource{}, false
	}
	texts := make([]string, 0, len(compiled.Fragments))
	facts := agentprofiles.FragmentFacts{
		PermissionMode:   req.PermissionMode,
		VisionEnabled:    req.VisionEnabled,
		WebSearchEnabled: req.WebSearchEnabled,
		ShortplayEnabled: req.ShortplayEnabled,
	}
	for _, fragment := range compiled.Fragments {
		if !agentprofiles.FragmentApplies(fragment.Ref, facts) {
			continue
		}
		texts = append(texts, fragment.Text)
	}
	if len(texts) == 0 {
		return agentProfilePromptSource{}, false
	}
	return agentProfilePromptSource{
		Text: strings.Join(texts, "\n\n"), ID: compiled.Profile.ID,
		Version: compiled.Profile.Version, Hash: compiled.ProfileHash,
	}, true
}
func agentPanelSurface(s *Service, definition agentprofiles.Definition, scope agentruntime.BusinessScope, permissionModes []string) (AgentPanelCapabilitiesView, AgentFeaturesView, AgentBudgetsView) {
	if compiled, ok := defaultAgentProfiles().Resolve(scope.Type, definition.ID); ok {
		return agentPanelSurfaceFromProfile(s, compiled.Profile)
	}
	return agentPanelSurfaceFromDefinition(s, definition, scope, permissionModes)
}

// agentPanelSurfaceFromProfile 把 Profile 的 panel/features/budgets 投影成 wire 视图。
// 运行期授权（consent）不在这里，仍由调用方读取持久化状态。
func agentPanelSurfaceFromProfile(s *Service, profile agentprofiles.Profile) (AgentPanelCapabilitiesView, AgentFeaturesView, AgentBudgetsView) {
	webSearchEnabled := false
	if profile.Tools.Features.WebSearch {
		if enabled, err := s.WebSearchEnabled(); err == nil && enabled {
			webSearchEnabled = true
		}
	}
	return agentprofiles.ProjectPanelSurface(profile, webSearchEnabled)
}

// agentPanelSurfaceFromDefinition 是 Profile 不可用时的回退映射（P1 行为）。
func agentPanelSurfaceFromDefinition(s *Service, definition agentprofiles.Definition, scope agentruntime.BusinessScope, permissionModes []string) (AgentPanelCapabilitiesView, AgentFeaturesView, AgentBudgetsView) {
	skillsAvailable := definition.AllowUserSkills || len(definition.DefaultSkillScopes) > 0 || len(definition.SkillIDs) > 0
	panel := AgentPanelCapabilitiesView{
		Docking: "floating",
		Controls: AgentPanelControlsView{
			Model: true, Reasoning: true, Skills: skillsAvailable, ContextUsage: true, SendMode: true,
			PermissionMode: len(permissionModes) > 1,
		},
		Slots:         []string{},
		ContextScopes: []string{},
	}
	features := AgentFeaturesView{}
	budgets := AgentBudgetsView{
		Credits: AgentCreditsBudgetView{DefaultMax: 20, Min: 1, Max: 200},
		Steps:   AgentStepsBudgetView{DefaultMax: 12, Max: 24},
	}
	switch scope.Type {
	case "canvas":
		panel.Title, panel.Placeholder = "画布助手", "输入消息，用 @ 引用节点，用 / 引用技能"
		panel.Welcome, panel.Docking = "从一个想法开始，和助手一起完成画布创作。", "floating-and-docked"
		panel.Slots = []string{"canvas-context", "canvas-undo"}
		panel.ContextScopes = []string{"canvas"}
		features.WebSearch.Supported = true
		if enabled, err := s.WebSearchEnabled(); err == nil && enabled {
			features.WebSearch.Available = true
		}
		budgets.Credits = AgentCreditsBudgetView{DefaultMax: 200, Min: 1, Max: 2000}
		budgets.Steps = AgentStepsBudgetView{DefaultMax: 0, Max: 60}
		budgets.Generation = AgentGenerationBudgetView{MaxTasksDefault: 4, MaxTasksCeiling: 20, MaxVideoSecondsDefault: 60, MaxVideoSecondsCeiling: 300}
	case "drama":
		panel.Title, panel.Placeholder = "短剧 Agent", "讨论剧情、人物与镜头；正式拆分仍在工作台触发"
		panel.Welcome = "先讨论本集内容。每轮发送时会冻结当前剧集作为分析目标。"
		panel.Slots = []string{"episode-target"}
		budgets.Credits = AgentCreditsBudgetView{DefaultMax: 20, Min: 1, Max: 200}
	case "platform":
		panel.Title, panel.Placeholder = "平台对话", "说明你想完成的工作…"
		panel.Welcome = "这里提供当前账号已授权的平台对话能力。"
	}
	if definition.ReadOnly {
		budgets.DefaultPermissionMode = "request_approval"
	} else {
		budgets.DefaultPermissionMode = "auto"
	}
	return panel, features, budgets
}

type CapabilitySet struct {
	Version, Hash string
	Nodes         []string
}
type Service struct {
	PublicScope         func(agentruntime.BusinessScope) agentruntime.BusinessScope
	NormalizeScope      func(string, agentruntime.BusinessScope) (agentruntime.BusinessScope, error)
	ResolveDefinition   func(string, string) (agentprofiles.Definition, error)
	AuthorizeDefinition func(string, string, agentruntime.CloudAgentRequest) error
	CompileDirectory    func(string, agentruntime.CloudAgentRequest, bool) (capability.Snapshot, []json.RawMessage, error)
	DefaultSkills       func(string, string, string) (*defaults.AgentSkillDefaultsSummary, error)
	Availability        func() (agentscheduler.AgentAvailability, error)
	WebSearchEnabled    func() (bool, error)
	CapabilitySet       func() CapabilitySet
}

func (s *Service) Ready() error {
	if s == nil || s.NormalizeScope == nil || s.ResolveDefinition == nil || s.AuthorizeDefinition == nil || s.CompileDirectory == nil || s.DefaultSkills == nil || s.Availability == nil || s.WebSearchEnabled == nil || s.CapabilitySet == nil {
		return kernel.Forbidden("Agent capabilities unavailable")
	}
	return nil
}
func DefaultProfiles() *agentprofiles.Registry {
	return defaultAgentProfiles()
}
func ProfilePromptSource(business string, req agentruntime.CloudAgentRequest) (PromptSource, bool) {
	return profilePromptSource(business, req)
}

type PromptSource = agentProfilePromptSource

func PanelSurface(s *Service, d agentprofiles.Definition, scope agentruntime.BusinessScope, modes []string) (AgentPanelCapabilitiesView, AgentFeaturesView, AgentBudgetsView) {
	return agentPanelSurface(s, d, scope, modes)
}
func PanelFromProfile(s *Service, p agentprofiles.Profile) (AgentPanelCapabilitiesView, AgentFeaturesView, AgentBudgetsView) {
	return agentPanelSurfaceFromProfile(s, p)
}
func PanelFromDefinition(s *Service, d agentprofiles.Definition, scope agentruntime.BusinessScope, modes []string) (AgentPanelCapabilitiesView, AgentFeaturesView, AgentBudgetsView) {
	return agentPanelSurfaceFromDefinition(s, d, scope, modes)
}

// toolNames decodes the compiled schema boundary and returns stable UI ordering.
func toolNames(tools []json.RawMessage) ([]string, error) {
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		var schema struct {
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		}
		if err := json.Unmarshal(tool, &schema); err != nil {
			return nil, err
		}
		if schema.Function.Name != "" {
			names = append(names, schema.Function.Name)
		}
	}
	slices.Sort(names)
	return names, nil
}

// defaultSkillsSummary resolves only definitions that declare skill sources.
func (s *Service) defaultSkillsSummary(userID, business string, definition agentprofiles.Definition) (defaults.AgentSkillDefaultsSummary, error) {
	defaultSkills := defaults.AgentSkillDefaultsSummary{Skills: []defaults.AgentSkillDefaultsSummaryItem{}}
	if len(definition.DefaultSkillScopes)+len(definition.SkillIDs) > 0 {
		summary, err := s.DefaultSkills(userID, business, definition.ID)
		if err != nil {
			return defaults.AgentSkillDefaultsSummary{}, err
		}
		if summary == nil {
			return defaults.AgentSkillDefaultsSummary{}, kernel.Forbidden("Agent default skills unavailable")
		}
		defaultSkills = *summary
	}
	return defaultSkills, nil
}
