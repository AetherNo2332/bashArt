package agentprofiles

import (
	"encoding/json"
	"math"
	"slices"
)

// ContextContractVersion is the only Agent context snapshot contract this
// build accepts. Older or unknown versions must start a new conversation.
const ContextContractVersion = 2

// ModelRequirements is the model capability filter exposed to the panel.
type ModelRequirements struct {
	Text         bool `json:"text"`
	ToolCalling  bool `json:"toolCalling"`
	Vision       bool `json:"vision"`
	StreamOutput bool `json:"streamOutput"`
}

// ContextCompactionAPI advertises the panel's context compaction policy.
type ContextCompactionAPI struct {
	Enabled                  bool   `json:"enabled"`
	Strategy                 string `json:"strategy"`
	ThresholdBytes           int    `json:"thresholdBytes"`
	ThresholdHistoryMessages int    `json:"thresholdHistoryMessages"`
	RetainedRecentPairs      int    `json:"retainedRecentPairs"`
}

// PanelControlsView toggles the built-in controls of the shared Agent panel.
type PanelControlsView struct {
	Model          bool `json:"model"`
	Reasoning      bool `json:"reasoning"`
	Skills         bool `json:"skills"`
	ContextUsage   bool `json:"contextUsage"`
	SendMode       bool `json:"sendMode"`
	PermissionMode bool `json:"permissionMode"`
}

// PanelCapabilitiesView is the server-declared panel chrome, controls and slots.
type PanelCapabilitiesView struct {
	Title         string            `json:"title"`
	Placeholder   string            `json:"placeholder"`
	Welcome       string            `json:"welcome"`
	Docking       string            `json:"docking"`
	Controls      PanelControlsView `json:"controls"`
	Slots         []string          `json:"slots"`
	ContextScopes []string          `json:"contextScopes"`
}

// WebSearchFeatureView separates profile support from runtime availability.
type WebSearchFeatureView struct {
	Supported bool `json:"supported"`
	Available bool `json:"available"`
}

// FeaturesView lists conditional business features of the current profile.
type FeaturesView struct {
	WebSearch WebSearchFeatureView `json:"webSearch"`
}

// CreditsBudgetView is the credit budget shown to the panel.
type CreditsBudgetView struct {
	DefaultMax int `json:"defaultMax"`
	Min        int `json:"min"`
	Max        int `json:"max"`
}

// StepsBudgetView is the model step budget shown to the panel.
type StepsBudgetView struct {
	DefaultMax int `json:"defaultMax"`
	Max        int `json:"max"`
}

// GenerationBudgetView is the media generation budget shown to the panel.
type GenerationBudgetView struct {
	MaxTasksDefault        int `json:"maxTasksDefault"`
	MaxTasksCeiling        int `json:"maxTasksCeiling"`
	MaxVideoSecondsDefault int `json:"maxVideoSecondsDefault"`
	MaxVideoSecondsCeiling int `json:"maxVideoSecondsCeiling"`
}

// BudgetsView groups the effective budgets of the current profile.
type BudgetsView struct {
	DefaultPermissionMode string               `json:"defaultPermissionMode"`
	Credits               CreditsBudgetView    `json:"credits"`
	Steps                 StepsBudgetView      `json:"steps"`
	Generation            GenerationBudgetView `json:"generation"`
}

// ProjectPanelSurface maps a Profile onto the panel, feature and budget wire
// views. Runtime authorization (consent, web search enablement) is not profile
// state, so callers pass the resolved runtime facts they already checked.
func ProjectPanelSurface(profile Profile, webSearchEnabled bool) (PanelCapabilitiesView, FeaturesView, BudgetsView) {
	spec := profile.PanelCapabilities
	panel := PanelCapabilitiesView{
		Title:       spec.Title,
		Placeholder: spec.Placeholder,
		Welcome:     spec.Welcome,
		Docking:     spec.Docking,
		Controls: PanelControlsView{
			Model:          spec.Controls.Model,
			Reasoning:      spec.Controls.Reasoning,
			Skills:         spec.Controls.Skills,
			ContextUsage:   spec.Controls.ContextUsage,
			SendMode:       spec.Controls.SendMode,
			PermissionMode: spec.Controls.PermissionMode,
		},
		Slots:         slices.Clone(spec.Slots),
		ContextScopes: slices.Clone(spec.ContextScopes),
	}
	features := FeaturesView{}
	features.WebSearch.Supported = profile.Tools.Features.WebSearch
	features.WebSearch.Available = profile.Tools.Features.WebSearch && webSearchEnabled
	budgets := BudgetsView{
		DefaultPermissionMode: profile.Permissions.DefaultMode,
		Credits: CreditsBudgetView{
			DefaultMax: int(math.Round(profile.Budgets.Credits.DefaultMax)),
			Min:        int(math.Round(profile.Budgets.Credits.Min)),
			Max:        int(math.Round(profile.Budgets.Credits.Max)),
		},
		Steps: StepsBudgetView{DefaultMax: profile.Budgets.Steps.DefaultMax, Max: profile.Budgets.Steps.Max},
		Generation: GenerationBudgetView{
			MaxTasksDefault:        profile.Budgets.Generation.MaxTasksDefault,
			MaxTasksCeiling:        profile.Budgets.Generation.MaxTasksCeiling,
			MaxVideoSecondsDefault: profile.Budgets.Generation.MaxVideoSecondsDefault,
			MaxVideoSecondsCeiling: profile.Budgets.Generation.MaxVideoSecondsCeiling,
		},
	}
	if budgets.DefaultPermissionMode == "" {
		if profile.Tools.ReadOnly {
			budgets.DefaultPermissionMode = "request_approval"
		} else {
			budgets.DefaultPermissionMode = "auto"
		}
	}
	return panel, features, budgets
}

// FragmentFacts are the frozen runtime facts a Profile fragment condition is
// evaluated against. They are captured once per run and never re-derived.
type FragmentFacts struct {
	PermissionMode   string
	VisionEnabled    bool
	WebSearchEnabled bool
	ShortplayEnabled bool
}

// FragmentApplies reports whether a compiled Profile fragment enters the
// system prefix for the given frozen run facts. An unknown feature condition
// fails closed instead of silently leaking the fragment.
func FragmentApplies(ref PromptFragmentRef, facts FragmentFacts) bool {
	when := ref.When
	if when == nil {
		return true
	}
	mode := facts.PermissionMode
	if mode == "" {
		mode = "request_approval"
	}
	if len(when.PermissionModeIn) > 0 && !slices.Contains(when.PermissionModeIn, mode) {
		return false
	}
	if len(when.PermissionModeNotIn) > 0 && slices.Contains(when.PermissionModeNotIn, mode) {
		return false
	}
	switch when.FeatureEnabled {
	case "":
		return true
	case "vision", "visionFromModel":
		return facts.VisionEnabled
	case "webSearch":
		return facts.WebSearchEnabled
	case "shortplayFromCanvas":
		return facts.ShortplayEnabled
	default:
		return false
	}
}

// SharedPreferences is the account-level output preference subset that enters
// the user instructions. The revision stays in the caller.
type SharedPreferences struct {
	Language  string
	Tone      string
	Verbosity string
	Format    string
}

// SharedPreferencesPrompt renders shared output preferences for the user
// instructions. It never grants business data, tools, permissions or billing.
func SharedPreferencesPrompt(prefs SharedPreferences) string {
	if prefs == (SharedPreferences{}) {
		return ""
	}
	raw, _ := json.Marshal(struct {
		Language  string `json:"language,omitempty"`
		Tone      string `json:"tone,omitempty"`
		Verbosity string `json:"verbosity,omitempty"`
		Format    string `json:"format,omitempty"`
	}{prefs.Language, prefs.Tone, prefs.Verbosity, prefs.Format})
	return "\n\n账户共享输出偏好：" + string(raw) +
		"。本轮用户明确要求的语言和格式优先。输出偏好不授予业务数据、工具、权限或费用授权。\n"
}

// ContextSnapshotScope is the frozen identity a context snapshot is bound to.
type ContextSnapshotScope struct {
	Version      int
	UserID       string
	BusinessType string
	BusinessID   string
}

// MatchesIsolatedContext reports whether a snapshot still belongs to the
// current contract version, user and business scope. Any mismatch is stale and
// must fail closed with a new-conversation requirement.
func (scope ContextSnapshotScope) MatchesIsolatedContext(userID, businessType, businessID string) bool {
	return scope.Version == ContextContractVersion && scope.UserID == userID &&
		scope.BusinessType == businessType && scope.BusinessID == businessID
}
