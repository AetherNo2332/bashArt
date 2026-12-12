package agentprofiles

import (
	"slices"
	"strings"
	"testing"
)

func TestFragmentApplies(t *testing.T) {
	both := &PromptFragmentCondition{PermissionModeIn: []string{"request_approval"}}
	notAuto := &PromptFragmentCondition{PermissionModeNotIn: []string{"auto"}}
	webSearch := &PromptFragmentCondition{FeatureEnabled: "webSearch"}
	vision := &PromptFragmentCondition{FeatureEnabled: "visionFromModel"}
	shortplay := &PromptFragmentCondition{FeatureEnabled: "shortplayFromCanvas"}
	unknown := &PromptFragmentCondition{FeatureEnabled: "unregisteredFeature"}

	cases := []struct {
		name  string
		ref   PromptFragmentRef
		facts FragmentFacts
		want  bool
	}{
		{"unconditional fragment", PromptFragmentRef{}, FragmentFacts{}, true},
		{"empty mode defaults to approval", PromptFragmentRef{When: both}, FragmentFacts{}, true},
		{"mode in match", PromptFragmentRef{When: both}, FragmentFacts{PermissionMode: "request_approval"}, true},
		{"mode in mismatch", PromptFragmentRef{When: both}, FragmentFacts{PermissionMode: "auto"}, false},
		{"mode not in match", PromptFragmentRef{When: notAuto}, FragmentFacts{PermissionMode: "request_approval"}, true},
		{"mode not in mismatch", PromptFragmentRef{When: notAuto}, FragmentFacts{PermissionMode: "auto"}, false},
		{"web search enabled", PromptFragmentRef{When: webSearch}, FragmentFacts{WebSearchEnabled: true}, true},
		{"web search disabled", PromptFragmentRef{When: webSearch}, FragmentFacts{}, false},
		{"vision enabled", PromptFragmentRef{When: vision}, FragmentFacts{VisionEnabled: true}, true},
		{"vision disabled", PromptFragmentRef{When: vision}, FragmentFacts{}, false},
		{"shortplay enabled", PromptFragmentRef{When: shortplay}, FragmentFacts{ShortplayEnabled: true}, true},
		{"unknown feature fails closed", PromptFragmentRef{When: unknown}, FragmentFacts{VisionEnabled: true, WebSearchEnabled: true, ShortplayEnabled: true}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := FragmentApplies(tc.ref, tc.facts); got != tc.want {
				t.Fatalf("FragmentApplies() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestProjectPanelSurface(t *testing.T) {
	profile := Profile{
		Tools: ToolsSpec{ReadOnly: true, Features: FeaturesSpec{WebSearch: true}},
		Permissions: PermissionsSpec{
			DefaultMode: "",
		},
		Budgets: BudgetsSpec{
			Credits:    CreditBudgetSpec{DefaultMax: 20.4, Min: 1.2, Max: 199.6},
			Steps:      StepBudgetSpec{DefaultMax: 12, Max: 24},
			Generation: GenerationBudgetSpec{MaxTasksDefault: 4, MaxTasksCeiling: 20, MaxVideoSecondsDefault: 60, MaxVideoSecondsCeiling: 300},
		},
		PanelCapabilities: PanelCapabilitiesSpec{
			Title: "canvas", Placeholder: "placeholder", Welcome: "welcome", Docking: "floating",
			Controls:      PanelControlsSpec{Model: true, PermissionMode: false},
			Slots:         []string{"canvas-context"},
			ContextScopes: []string{"canvas"},
		},
	}
	panel, features, budgets := ProjectPanelSurface(profile, false)
	if panel.Title != "canvas" || panel.Docking != "floating" || !panel.Controls.Model || panel.Controls.PermissionMode {
		t.Fatalf("panel projection drifted: %+v", panel)
	}
	if features.WebSearch.Supported != true || features.WebSearch.Available != false {
		t.Fatalf("feature projection drifted: %+v", features)
	}
	if budgets.DefaultPermissionMode != "request_approval" {
		t.Fatalf("read-only default permission mode = %q", budgets.DefaultPermissionMode)
	}
	if budgets.Credits != (CreditsBudgetView{DefaultMax: 20, Min: 1, Max: 200}) {
		t.Fatalf("credit rounding drifted: %+v", budgets.Credits)
	}
	if budgets.Steps != (StepsBudgetView{DefaultMax: 12, Max: 24}) || budgets.Generation.MaxVideoSecondsCeiling != 300 {
		t.Fatalf("budget projection drifted: %+v %+v", budgets.Steps, budgets.Generation)
	}

	panel.Slots[0] = "mutated"
	if profile.PanelCapabilities.Slots[0] != "canvas-context" {
		t.Fatal("panel slots aliased profile state")
	}

	_, features, _ = ProjectPanelSurface(profile, true)
	if !features.WebSearch.Available {
		t.Fatal("enabled web search was not projected")
	}
	profile.Tools.Features.WebSearch = false
	if _, features, _ = ProjectPanelSurface(profile, true); features.WebSearch.Available {
		t.Fatal("runtime flag enabled an unsupported feature")
	}
}

func TestSharedPreferencesPrompt(t *testing.T) {
	if got := SharedPreferencesPrompt(SharedPreferences{}); got != "" {
		t.Fatalf("empty preferences rendered %q", got)
	}
	got := SharedPreferencesPrompt(SharedPreferences{Language: "zh-CN", Tone: "casual"})
	if !strings.Contains(got, `"language":"zh-CN"`) || !strings.Contains(got, `"tone":"casual"`) {
		t.Fatalf("preferences prompt lost fields: %q", got)
	}
	if strings.Contains(got, "revision") {
		t.Fatalf("preferences prompt leaked revision: %q", got)
	}
}

func TestContextSnapshotScopeMatchesIsolatedContext(t *testing.T) {
	scope := ContextSnapshotScope{Version: ContextContractVersion, UserID: "user", BusinessType: "canvas", BusinessID: "canvas-1"}
	if !scope.MatchesIsolatedContext("user", "canvas", "canvas-1") {
		t.Fatal("matching scope was rejected")
	}
	for _, stale := range []ContextSnapshotScope{
		{Version: ContextContractVersion - 1, UserID: "user", BusinessType: "canvas", BusinessID: "canvas-1"},
		{Version: ContextContractVersion + 1, UserID: "user", BusinessType: "canvas", BusinessID: "canvas-1"},
		{Version: ContextContractVersion, UserID: "other", BusinessType: "canvas", BusinessID: "canvas-1"},
		{Version: ContextContractVersion, UserID: "user", BusinessType: "drama", BusinessID: "canvas-1"},
		{Version: ContextContractVersion, UserID: "user", BusinessType: "canvas", BusinessID: "canvas-2"},
		{},
	} {
		if stale.MatchesIsolatedContext("user", "canvas", "canvas-1") {
			t.Fatalf("stale context scope was accepted: %+v", stale)
		}
	}
}

func TestPanelSurfaceSlotOrderStable(t *testing.T) {
	profile := Profile{PanelCapabilities: PanelCapabilitiesSpec{Slots: []string{"episode-target", "canvas-context"}}}
	panel, _, _ := ProjectPanelSurface(profile, false)
	if !slices.Equal(panel.Slots, []string{"episode-target", "canvas-context"}) {
		t.Fatalf("panel slots reordered: %v", panel.Slots)
	}
}
