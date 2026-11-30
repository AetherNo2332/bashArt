package agentprofiles

// SchemaVersionV1 is the only supported Business Agent Profile schema version.
const SchemaVersionV1 = "agent-profile/v1"

// Profile is the declarative, server-owned definition of a business Agent.
// Runtime user consent (such as per-canvas subagent enablement) is intentionally
// excluded here because consent is mutable per-scope state, not static config.
type Profile struct {
	SchemaVersion     string                `yaml:"schemaVersion" json:"schemaVersion"`
	ID                string                `yaml:"id" json:"id"`
	Version           int                   `yaml:"version" json:"version"`
	BusinessType      string                `yaml:"businessType" json:"businessType"`
	IsDefault         bool                  `yaml:"isDefault" json:"isDefault"`
	Authorizer        string                `yaml:"authorizer" json:"authorizer"`
	Tools             ToolsSpec             `yaml:"tools" json:"tools"`
	Prompts           PromptsSpec           `yaml:"prompts" json:"prompts"`
	Permissions       PermissionsSpec       `yaml:"permissions" json:"permissions"`
	Budgets           BudgetsSpec           `yaml:"budgets" json:"budgets"`
	Skills            SkillsSpec            `yaml:"skills" json:"skills"`
	ModelRequirements ModelRequirementsSpec `yaml:"modelRequirements" json:"modelRequirements"`
	PanelCapabilities PanelCapabilitiesSpec `yaml:"panelCapabilities" json:"panelCapabilities"`
}

// ToolsSpec declares tool eligibility and runtime feature gates for a Profile.
type ToolsSpec struct {
	ReadOnly      bool            `yaml:"readOnly" json:"readOnly"`
	BusinessTools []string        `yaml:"businessTools" json:"businessTools"`
	SystemTools   SystemToolsSpec `yaml:"systemTools" json:"systemTools"`
	Features      FeaturesSpec    `yaml:"features" json:"features"`
}

// SystemToolsSpec controls platform-level control tools disclosed to the model.
type SystemToolsSpec struct {
	PlanUpdate bool `yaml:"planUpdate" json:"planUpdate"`
	FinishRun  bool `yaml:"finishRun" json:"finishRun"`
	AskUser    bool `yaml:"askUser" json:"askUser"`
	SkillRead  bool `yaml:"skillRead" json:"skillRead"`
}

// FeaturesSpec declares which business features and conditional tools are supported.
type FeaturesSpec struct {
	VisionFromModel     bool                  `yaml:"visionFromModel" json:"visionFromModel"`
	WebSearch           bool                  `yaml:"webSearch" json:"webSearch"`
	ShortplayFromCanvas bool                  `yaml:"shortplayFromCanvas" json:"shortplayFromCanvas"`
	Storyboard          StoryboardFeatureSpec `yaml:"storyboard" json:"storyboard"`
	Subagents           SubagentsFeatureSpec  `yaml:"subagents" json:"subagents"`
}

// StoryboardFeatureSpec declares per-conversation storyboard toggle support.
type StoryboardFeatureSpec struct {
	Supported      bool   `yaml:"supported" json:"supported"`
	DefaultEnabled bool   `yaml:"defaultEnabled" json:"defaultEnabled"`
	ToggleScope    string `yaml:"toggleScope" json:"toggleScope"`
}

// SubagentsFeatureSpec declares whether a business supports dynamic subagents.
type SubagentsFeatureSpec struct {
	Supported  bool `yaml:"supported" json:"supported"`
	AllowWrite bool `yaml:"allowWrite" json:"allowWrite"`
}

// PromptsSpec declares ordered cacheable system fragments and dynamic context builders.
type PromptsSpec struct {
	CompilerVersion string              `yaml:"compilerVersion" json:"compilerVersion"`
	SystemFragments []PromptFragmentRef `yaml:"systemFragments" json:"systemFragments"`
	DynamicContext  DynamicContextSpec  `yaml:"dynamicContext" json:"dynamicContext"`
}

// PromptFragmentRef points to one embedded markdown fragment under fragments/.
type PromptFragmentRef struct {
	ID    string                   `yaml:"id" json:"id"`
	Label string                   `yaml:"label" json:"label"`
	Path  string                   `yaml:"path" json:"path"`
	When  *PromptFragmentCondition `yaml:"when,omitempty" json:"when,omitempty"`
}

// PromptFragmentCondition restricts when a fragment enters the compiled prefix.
type PromptFragmentCondition struct {
	PermissionModeIn    []string `yaml:"permissionModeIn,omitempty" json:"permissionModeIn,omitempty"`
	PermissionModeNotIn []string `yaml:"permissionModeNotIn,omitempty" json:"permissionModeNotIn,omitempty"`
	FeatureEnabled      string   `yaml:"featureEnabled,omitempty" json:"featureEnabled,omitempty"`
}

// DynamicContextSpec declares non-cacheable runtime data injectors.
type DynamicContextSpec struct {
	Builders                 []string `yaml:"builders" json:"builders"`
	IncludeSharedPreferences bool     `yaml:"includeSharedPreferences" json:"includeSharedPreferences"`
	IncludeExecutionSnapshot bool     `yaml:"includeExecutionSnapshot" json:"includeExecutionSnapshot"`
}

// PermissionsSpec declares allowed permission modes and memory/interaction policies.
type PermissionsSpec struct {
	Modes             []string `yaml:"modes" json:"modes"`
	DefaultMode       string   `yaml:"defaultMode" json:"defaultMode"`
	MemoryPolicy      string   `yaml:"memoryPolicy" json:"memoryPolicy"`
	InteractionPolicy string   `yaml:"interactionPolicy" json:"interactionPolicy"`
}

// BudgetsSpec declares default values and server-enforced ceilings.
type BudgetsSpec struct {
	Credits    CreditBudgetSpec     `yaml:"credits" json:"credits"`
	Steps      StepBudgetSpec       `yaml:"steps" json:"steps"`
	Generation GenerationBudgetSpec `yaml:"generation" json:"generation"`
}

// CreditBudgetSpec defines per-run credit defaults and bounds.
type CreditBudgetSpec struct {
	DefaultMax float64 `yaml:"defaultMax" json:"defaultMax"`
	Min        float64 `yaml:"min" json:"min"`
	Max        float64 `yaml:"max" json:"max"`
}

// StepBudgetSpec defines per-run model step defaults and ceiling.
type StepBudgetSpec struct {
	DefaultMax int `yaml:"defaultMax" json:"defaultMax"`
	Max        int `yaml:"max" json:"max"`
}

// GenerationBudgetSpec defines media generation task and duration limits.
type GenerationBudgetSpec struct {
	MaxTasksDefault        int `yaml:"maxTasksDefault" json:"maxTasksDefault"`
	MaxTasksCeiling        int `yaml:"maxTasksCeiling" json:"maxTasksCeiling"`
	MaxVideoSecondsDefault int `yaml:"maxVideoSecondsDefault" json:"maxVideoSecondsDefault"`
	MaxVideoSecondsCeiling int `yaml:"maxVideoSecondsCeiling" json:"maxVideoSecondsCeiling"`
}

// SkillsSpec declares skill admission boundaries for a Profile.
type SkillsSpec struct {
	AllowUserSkills bool     `yaml:"allowUserSkills" json:"allowUserSkills"`
	DefaultScopes   []string `yaml:"defaultScopes" json:"defaultScopes"`
	PinnedSkillIDs  []string `yaml:"pinnedSkillIds" json:"pinnedSkillIds"`
}

// ModelRequirementsSpec declares model capability filters for the UI and admission.
type ModelRequirementsSpec struct {
	Text                   bool `yaml:"text" json:"text"`
	ToolCalling            bool `yaml:"toolCalling" json:"toolCalling"`
	Vision                 bool `yaml:"vision" json:"vision"`
	StreamOutput           bool `yaml:"streamOutput" json:"streamOutput"`
	MinContextWindowTokens int  `yaml:"minContextWindowTokens" json:"minContextWindowTokens"`
}

// PanelCapabilitiesSpec declares UI panel chrome, controls, and active extension slots.
type PanelCapabilitiesSpec struct {
	Title         string            `yaml:"title" json:"title"`
	Placeholder   string            `yaml:"placeholder" json:"placeholder"`
	Welcome       string            `yaml:"welcome" json:"welcome"`
	Docking       string            `yaml:"docking" json:"docking"`
	Controls      PanelControlsSpec `yaml:"controls" json:"controls"`
	Slots         []string          `yaml:"slots" json:"slots"`
	ContextScopes []string          `yaml:"contextScopes" json:"contextScopes"`
}

// PanelControlsSpec toggles built-in controls in the shared AgentPanel.
type PanelControlsSpec struct {
	Model          bool `yaml:"model" json:"model"`
	Reasoning      bool `yaml:"reasoning" json:"reasoning"`
	Skills         bool `yaml:"skills" json:"skills"`
	ContextUsage   bool `yaml:"contextUsage" json:"contextUsage"`
	SendMode       bool `yaml:"sendMode" json:"sendMode"`
	PermissionMode bool `yaml:"permissionMode" json:"permissionMode"`
	Budget         bool `yaml:"budget" json:"budget"`
}

// CompiledFragment holds one embedded markdown fragment and its stable SHA-256 digest.
type CompiledFragment struct {
	Ref  PromptFragmentRef `json:"ref"`
	Text string            `json:"text"`
	Hash string            `json:"hash"`
}

// CompiledProfile pairs a validated Profile with its resolved fragments and stable digest.
type CompiledProfile struct {
	Profile       Profile            `json:"profile"`
	Fragments     []CompiledFragment `json:"fragments"`
	FragmentsHash string             `json:"fragmentsHash"`
	ProfileHash   string             `json:"profileHash"`
}

type profileVersionKey struct {
	ID      string
	Version int
}

// Registry is an immutable, validated collection of compiled Business Agent Profiles.
type Registry struct {
	defaults map[string]string
	latest   map[string]CompiledProfile
	versions map[profileVersionKey]CompiledProfile
	ordered  []CompiledProfile
}
