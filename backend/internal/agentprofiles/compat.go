// Package agentprofiles 是 internal/agent/profiles 的兼容门面。
//
// Business Agent Profile 的声明、加载、校验与注册表实现已迁入
// internal/agent/profiles；本包只保留旧导入面的类型别名、常量与单 return 转发，
// 保证既有调用方编译，不再承载实现。新代码应直接使用 internal/agent/profiles。
package agentprofiles

import (
	"io/fs"

	"yingce/backend/internal/agent/profiles"
)

const (
	// SchemaVersionV1 is the only supported Business Agent Profile schema version.
	SchemaVersionV1 = profiles.SchemaVersionV1
	// ContextContractVersion is the only Agent context snapshot contract this build accepts.
	ContextContractVersion = profiles.ContextContractVersion
)

// Profile is the declarative, server-owned definition of a business Agent.
type Profile = profiles.Profile

// ToolsSpec declares tool eligibility and runtime feature gates for a Profile.
type ToolsSpec = profiles.ToolsSpec

// SystemToolsSpec controls platform-level control tools disclosed to the model.
type SystemToolsSpec = profiles.SystemToolsSpec

// FeaturesSpec declares which business features and conditional tools are supported.
type FeaturesSpec = profiles.FeaturesSpec

// PromptsSpec declares ordered cacheable system fragments and dynamic context builders.
type PromptsSpec = profiles.PromptsSpec

// PromptFragmentRef points to one embedded markdown fragment under fragments/.
type PromptFragmentRef = profiles.PromptFragmentRef

// PromptFragmentCondition restricts when a fragment enters the compiled prefix.
type PromptFragmentCondition = profiles.PromptFragmentCondition

// DynamicContextSpec declares non-cacheable runtime data injectors.
type DynamicContextSpec = profiles.DynamicContextSpec

// PermissionsSpec declares allowed permission modes and memory/interaction policies.
type PermissionsSpec = profiles.PermissionsSpec

// BudgetsSpec declares default values and server-enforced ceilings.
type BudgetsSpec = profiles.BudgetsSpec

// CreditBudgetSpec defines per-run credit defaults and bounds.
type CreditBudgetSpec = profiles.CreditBudgetSpec

// StepBudgetSpec defines per-run model step defaults and ceiling.
type StepBudgetSpec = profiles.StepBudgetSpec

// GenerationBudgetSpec defines media generation task and duration limits.
type GenerationBudgetSpec = profiles.GenerationBudgetSpec

// SkillsSpec declares skill admission boundaries for a Profile.
type SkillsSpec = profiles.SkillsSpec

// ModelRequirementsSpec declares model capability filters for the UI and admission.
type ModelRequirementsSpec = profiles.ModelRequirementsSpec

// PanelCapabilitiesSpec declares UI panel chrome, controls, and active extension slots.
type PanelCapabilitiesSpec = profiles.PanelCapabilitiesSpec

// PanelControlsSpec toggles built-in controls in the shared AgentPanel.
type PanelControlsSpec = profiles.PanelControlsSpec

// CompiledFragment holds one embedded markdown fragment and its stable SHA-256 digest.
type CompiledFragment = profiles.CompiledFragment

// CompiledProfile pairs a validated Profile with its resolved fragments and stable digest.
type CompiledProfile = profiles.CompiledProfile

// Registry is an immutable, validated collection of compiled Business Agent Profiles.
type Registry = profiles.Registry

// ModelRequirements is the model capability filter exposed to the panel.
type ModelRequirements = profiles.ModelRequirements

// ContextCompactionAPI advertises the panel's context compaction policy.
type ContextCompactionAPI = profiles.ContextCompactionAPI

// PanelControlsView toggles the built-in controls of the shared Agent panel.
type PanelControlsView = profiles.PanelControlsView

// PanelCapabilitiesView is the server-declared panel chrome, controls and slots.
type PanelCapabilitiesView = profiles.PanelCapabilitiesView

// WebSearchFeatureView separates profile support from runtime availability.
type WebSearchFeatureView = profiles.WebSearchFeatureView

// FeaturesView lists conditional business features of the current profile.
type FeaturesView = profiles.FeaturesView

// CreditsBudgetView is the credit budget shown to the panel.
type CreditsBudgetView = profiles.CreditsBudgetView

// StepsBudgetView is the model step budget shown to the panel.
type StepsBudgetView = profiles.StepsBudgetView

// GenerationBudgetView is the media generation budget shown to the panel.
type GenerationBudgetView = profiles.GenerationBudgetView

// BudgetsView groups the effective budgets of the current profile.
type BudgetsView = profiles.BudgetsView

// FragmentFacts are the frozen runtime facts a Profile fragment condition is evaluated against.
type FragmentFacts = profiles.FragmentFacts

// SharedPreferences is the account-level output preference subset that enters user instructions.
type SharedPreferences = profiles.SharedPreferences

// ContextSnapshotScope is the frozen identity a context snapshot is bound to.
type ContextSnapshotScope = profiles.ContextSnapshotScope

// DefinitionKey identifies one exact definition version.
type DefinitionKey = profiles.DefinitionKey

// DefinitionMeta is the registry-indexed subset of a business Agent definition.
type DefinitionMeta = profiles.DefinitionMeta

// Definition is the pure-data subset of a registered business Agent definition.
type Definition = profiles.Definition

// DefinitionRegistry is a validated, version-indexed collection of business Agent definitions.
type DefinitionRegistry[V any] = profiles.DefinitionRegistry[V]

// LoadDefault loads, validates, and compiles all embedded Business Agent Profiles.
func LoadDefault() (*Registry, error) {
	return profiles.LoadDefault()
}

// LoadFromFS loads profiles/*.yaml and fragments/*.md from root.
func LoadFromFS(root fs.FS) (*Registry, error) {
	return profiles.LoadFromFS(root)
}

// ValidateProfile performs fail-closed validation on a single Profile and its fragments.
func ValidateProfile(profile Profile, root fs.FS) error {
	return profiles.ValidateProfile(profile, root)
}

// ProjectPanelSurface maps a Profile onto the panel, feature and budget wire views.
func ProjectPanelSurface(profile Profile, webSearchEnabled bool) (PanelCapabilitiesView, FeaturesView, BudgetsView) {
	return profiles.ProjectPanelSurface(profile, webSearchEnabled)
}

// FragmentApplies reports whether a compiled Profile fragment enters the system prefix.
func FragmentApplies(ref PromptFragmentRef, facts FragmentFacts) bool {
	return profiles.FragmentApplies(ref, facts)
}

// SharedPreferencesPrompt renders shared output preferences for the user instructions.
func SharedPreferencesPrompt(prefs SharedPreferences) string {
	return profiles.SharedPreferencesPrompt(prefs)
}

// NewDefinitionRegistry builds and validates a definition registry.
func NewDefinitionRegistry[V any](definitions []V, meta func(V) DefinitionMeta, clone func(V) V) (*DefinitionRegistry[V], error) {
	return profiles.NewDefinitionRegistry(definitions, meta, clone)
}
