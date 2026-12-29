package assembly

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"testing"

	"bashart/backend/capability/agentgateway"
	agentgatewayapi "bashart/backend/capability/agentgateway/api"
	"bashart/backend/capability/agentgateway/operations"
	identityapi "bashart/backend/capability/identity/api"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	"bashart/backend/foundation/toolapi"
	route "bashart/backend/foundation/toolcatalog"
	agentcontextapi "bashart/backend/foundation/turncontext"
	dramaapi "bashart/backend/modules/drama/api"
)

type agentWorkerFakeDramaReader struct{}

func (agentWorkerFakeDramaReader) ListWorks(context.Context, dramaapi.Caller) ([]dramaapi.Work, error) {
	return nil, nil
}
func (agentWorkerFakeDramaReader) ListEpisodes(context.Context, dramaapi.Caller, string) ([]dramaapi.Episode, error) {
	return nil, nil
}
func (agentWorkerFakeDramaReader) EpisodeContext(context.Context, dramaapi.Caller, string, string) (dramaapi.EpisodeContext, error) {
	return dramaapi.EpisodeContext{}, nil
}

// agentWorkerRealCatalog builds the live 5-tool catalog from the real Drama
// and skills agent providers, independent of the offline export helper.
func agentWorkerRealCatalog(t *testing.T) *route.T {
	t.Helper()
	providers, err := newAgentToolProviders(agentWorkerFakeDramaReader{}, withWorkbenchSchema,
		withAgentSkillsProvider(&agentWorkerFakeSkills{}, newAgentWorkerTestOwners()))
	if err != nil {
		t.Fatalf("agent tool providers: %v", err)
	}
	catalog, err := route.New(route.Deps{Providers: providers})
	if err != nil {
		t.Fatalf("route.New: %v", err)
	}
	return catalog
}

type agentWorkerProfileWire struct {
	OwnerActive  bool `json:"owner_active"`
	ScopeEnabled bool `json:"scope_enabled"`
	Models       []struct {
		ID              string `json:"id"`
		Capability      string `json:"capability"`
		ContextWindow   int    `json:"context_window"`
		MaxOutputTokens int    `json:"max_output_tokens"`
		Reasoning       *struct {
			Supported bool     `json:"supported"`
			Levels    []string `json:"levels"`
			Default   string   `json:"default"`
		} `json:"reasoning"`
	} `json:"models"`
	Limits AgentWorkerLimits `json:"limits"`
	Tools  []struct {
		Name         string           `json:"name"`
		Version      int              `json:"version"`
		Description  string           `json:"description"`
		InputSchema  json.RawMessage  `json:"input_schema"`
		OutputSchema json.RawMessage  `json:"output_schema"`
		Write        bool             `json:"write"`
		Approval     string           `json:"approval"`
		Cost         toolapi.CostHint `json:"cost"`
		Surfaces     []string         `json:"surfaces"`
		Scopes       []string         `json:"scopes"`
	} `json:"tools"`
}

func TestAgentWorkerProfile_ProjectsModelReasoningCapability(t *testing.T) {
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{
		models: []logicalmodelapi.LogicalModel{
			{ID: "lm-a", Code: "model-a", Capability: "text", Enabled: true, ActiveRevisionID: "rev-a"},
			{ID: "lm-plain", Code: "model-plain", Capability: "text", Enabled: true},
		},
	})
	env.models.revisions = map[string]logicalmodelapi.Revision{
		"rev-a": {ID: "rev-a", CapabilitySpec: json.RawMessage(`{"reasoning":{"supported":true,"levels":["low","medium","high"],"default":"medium"}}`)},
	}
	wire := env.profile(agentWorkerTestOwner, "drama", "work-1")
	if len(wire.Models) != 2 {
		t.Fatalf("models = %+v", wire.Models)
	}
	byID := map[string]int{}
	for i, m := range wire.Models {
		byID[m.ID] = i
	}
	reasoning := wire.Models[byID["model-a"]].Reasoning
	if reasoning == nil || !reasoning.Supported || reasoning.Default != "medium" ||
		!reflect.DeepEqual(reasoning.Levels, []string{"low", "medium", "high"}) {
		t.Fatalf("model-a reasoning = %+v", reasoning)
	}
	if wire.Models[byID["model-plain"]].Reasoning != nil {
		t.Fatalf("model-plain unexpectedly carries reasoning: %+v", wire.Models[byID["model-plain"]].Reasoning)
	}
}

func (e *agentWorkerTestEnv) profile(owner string, scopeType, scopeID string) *agentWorkerProfileWire {
	e.t.Helper()
	body := map[string]any{"owner_user_id": owner, "scope": map[string]any{"type": scopeType, "id": scopeID}}
	rec := e.do(agentgateway.PlatformBasePath+"/profile", e.headers(owner), body)
	if rec.Code != http.StatusOK {
		e.t.Fatalf("profile status=%d body=%s", rec.Code, rec.Body.String())
	}
	assertNoAgentWorkerSecrets(e.t, rec.Body.String())
	var wire agentWorkerProfileWire
	if err := json.Unmarshal(rec.Body.Bytes(), &wire); err != nil {
		e.t.Fatalf("decode profile %q: %v", rec.Body.String(), err)
	}
	return &wire
}

func normalizeAgentWorkerJSON(t *testing.T, raw json.RawMessage) any {
	t.Helper()
	trimmed := string(raw)
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatalf("normalize json %q: %v", trimmed, err)
	}
	return value
}

func TestAgentWorkerProfile_ToolCatalogParityWithOfflineSchema(t *testing.T) {
	offlineBody, offlineCount, err := ExportAgentToolSchema()
	if err != nil {
		t.Fatalf("ExportAgentToolSchema: %v", err)
	}
	var offline struct {
		Tools []struct {
			Description  string           `json:"description"`
			Name         string           `json:"name"`
			Version      int              `json:"version"`
			InputSchema  json.RawMessage  `json:"input_schema"`
			OutputSchema json.RawMessage  `json:"output_schema"`
			Write        bool             `json:"write"`
			Approval     string           `json:"approval"`
			Cost         toolapi.CostHint `json:"cost"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(offlineBody, &offline); err != nil {
		t.Fatalf("decode offline schema: %v", err)
	}
	if offlineCount != 11 || len(offline.Tools) != 11 {
		t.Fatalf("offline schema tools = %d/%d, want 11", offlineCount, len(offline.Tools))
	}
	offlineByName := map[string]int{}
	for i, tool := range offline.Tools {
		if _, dup := offlineByName[tool.Name]; dup {
			t.Fatalf("offline schema duplicates %s", tool.Name)
		}
		offlineByName[tool.Name] = i
	}

	catalog := agentWorkerRealCatalog(t)
	if got := len(catalog.Catalog()); got != 11 {
		t.Fatalf("live catalog size = %d, want 11", got)
	}
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{catalog: catalog})

	checkTools := func(t *testing.T, scope string, wantNames []string) *agentWorkerProfileWire {
		t.Helper()
		scopeID := "target-1"
		if scope == "platform" || scope == "home" {
			scopeID = "self"
		}
		wire := env.profile(agentWorkerTestOwner, scope, scopeID)
		if !wire.OwnerActive || !wire.ScopeEnabled {
			t.Fatalf("scope %s: owner_active=%v scope_enabled=%v", scope, wire.OwnerActive, wire.ScopeEnabled)
		}
		if len(wire.Tools) != len(wantNames) {
			t.Fatalf("scope %s: tools = %d, want %d", scope, len(wire.Tools), len(wantNames))
		}
		last := ""
		for i, tool := range wire.Tools {
			if tool.Name != wantNames[i] {
				t.Fatalf("scope %s tool[%d] = %q, want %q (deterministic name order)", scope, i, tool.Name, wantNames[i])
			}
			if last != "" && tool.Name <= last {
				t.Fatalf("scope %s tool order is not strictly ascending: %q then %q", scope, last, tool.Name)
			}
			last = tool.Name
			idx, ok := offlineByName[tool.Name]
			if !ok {
				t.Fatalf("scope %s disclosed unregistered tool %q", scope, tool.Name)
			}
			off := offline.Tools[idx]
			if tool.Version != off.Version || tool.Write != off.Write || tool.Approval != off.Approval || tool.Cost != off.Cost {
				t.Fatalf("tool %s metadata drift vs offline schema: profile=%+v offline=%+v", tool.Name, tool, off)
			}
			resolved, err := resolveModelStepTools(catalog, []string{tool.Name})
			if err != nil || len(resolved) != 1 || (tool.Description != "" && resolved[0]["description"] != tool.Description) {
				t.Fatalf("model-step description drift for %s: %v", tool.Name, err)
			}
			if tool.Description != off.Description || (scope == "home" && strings.HasPrefix(tool.Name, "workbench.") && tool.Description == "") {
				t.Fatalf("tool %s description missing or differs from schema: %q", tool.Name, tool.Description)
			}
			if !reflect.DeepEqual(normalizeAgentWorkerJSON(t, tool.InputSchema), normalizeAgentWorkerJSON(t, off.InputSchema)) {
				t.Fatalf("tool %s input_schema drift:\nprofile=%s\noffline=%s", tool.Name, tool.InputSchema, off.InputSchema)
			}
			if !reflect.DeepEqual(normalizeAgentWorkerJSON(t, tool.OutputSchema), normalizeAgentWorkerJSON(t, off.OutputSchema)) {
				t.Fatalf("tool %s output_schema drift:\nprofile=%s\noffline=%s", tool.Name, tool.OutputSchema, off.OutputSchema)
			}
			if !reflect.DeepEqual(tool.Surfaces, []string{"agent"}) {
				t.Fatalf("tool %s surfaces = %v, want [agent]", tool.Name, tool.Surfaces)
			}
			if len(tool.Scopes) == 0 {
				t.Fatalf("tool %s effective scopes are empty", tool.Name)
			}
			scopeAllowed := false
			for _, declared := range tool.Scopes {
				if declared == scope {
					scopeAllowed = true
				}
			}
			if !scopeAllowed {
				t.Fatalf("tool %s scopes %v do not include requested scope %q", tool.Name, tool.Scopes, scope)
			}
			if tool.Name == "skill.file.read" || tool.Name == "skill.file.list" {
				if !reflect.DeepEqual(tool.Scopes, []string{"canvas", "drama", "drama_episode", "home", "platform"}) {
					t.Fatalf("%s scopes = %v, want explicit [canvas drama drama_episode platform]", tool.Name, tool.Scopes)
				}
			} else if scope == "home" {
				if !reflect.DeepEqual(tool.Scopes, []string{"home"}) {
					t.Fatalf("media scopes %v", tool.Scopes)
				}
			} else if !reflect.DeepEqual(tool.Scopes, []string{"drama", "drama_episode"}) {
				t.Fatalf("drama tool %s scopes = %v, want [drama drama_episode]", tool.Name, tool.Scopes)
			}
		}
		return wire
	}

	checkTools(t, "home", []string{"skill.file.list", "skill.file.read", "workbench.generation.models", "workbench.generation.quote", "workbench.generation.status", "workbench.image.generate", "workbench.video.generate"})
	dramaNames := []string{"drama.episode.list", "drama.episode.read", "drama.shot.list", "drama.work.list"}
	dramaScopeNames := append(append([]string(nil), dramaNames...), "skill.file.list", "skill.file.read")
	sort.Strings(dramaNames)
	sort.Strings(dramaScopeNames)

	t.Run("asset_scope_discloses_no_drama_tools", func(t *testing.T) {
		checkTools(t, "asset", nil)
	})
	t.Run("canvas_scope_discloses_only_skill_file_tools", func(t *testing.T) {
		checkTools(t, "canvas", []string{"skill.file.list", "skill.file.read"})
	})
	t.Run("platform_self_discloses_only_read_only_skill_file_tools", func(t *testing.T) {
		wire := checkTools(t, "platform", []string{"skill.file.list", "skill.file.read"})
		for _, tool := range wire.Tools {
			if tool.Write {
				t.Fatalf("platform disclosed a write tool: %+v", tool)
			}
		}
	})
	t.Run("drama_scope_is_exactly_all_four_tools", func(t *testing.T) {
		checkTools(t, "drama", dramaScopeNames)
	})
	t.Run("drama_episode_scope_is_exactly_all_four_tools", func(t *testing.T) {
		checkTools(t, "drama_episode", dramaScopeNames)
	})
	t.Run("profile_is_deterministic_and_has_only_the_five_registered_tools", func(t *testing.T) {
		firstBody := env.do(agentgateway.PlatformBasePath+"/profile", env.headers(agentWorkerTestOwner),
			map[string]any{"owner_user_id": agentWorkerTestOwner, "scope": map[string]any{"type": "drama", "id": "work-1"}})
		secondBody := env.do(agentgateway.PlatformBasePath+"/profile", env.headers(agentWorkerTestOwner),
			map[string]any{"owner_user_id": agentWorkerTestOwner, "scope": map[string]any{"type": "drama", "id": "work-1"}})
		if firstBody.Body.String() != secondBody.Body.String() {
			t.Fatalf("profile output is not deterministic:\nfirst=%s\nsecond=%s", firstBody.Body.String(), secondBody.Body.String())
		}
		assertNoAgentWorkerSecrets(t, firstBody.Body.String())
	})
}

func TestAgentWorkerProfile_ModelsLimitsAndOwnerState(t *testing.T) {
	t.Run("defaults_and_enabled_text_models_sorted", func(t *testing.T) {
		env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{})
		wire := env.profile(agentWorkerTestOwner, "asset", "asset-1")
		if !wire.OwnerActive || !wire.ScopeEnabled {
			t.Fatalf("owner_active=%v scope_enabled=%v", wire.OwnerActive, wire.ScopeEnabled)
		}
		if want := (AgentWorkerLimits{MaxSteps: 12, MaxTokensPerStep: 16384, MaxCostMicrocredits: 50000, ContextWindow: 131072, MaxToolCallsPerStep: 8, MaxQueuePerSession: 10, MaxQueuePerUser: 20, MaxReadCallsPerRun: 20}); wire.Limits != want {
			t.Fatalf("default limits = %+v, want %+v", wire.Limits, want)
		}
		if len(wire.Models) != 2 || wire.Models[0].ID != "model-a" || wire.Models[1].ID != "model-b" {
			t.Fatalf("models = %+v, want sorted enabled text codes model-a, model-b", wire.Models)
		}
		for _, model := range wire.Models {
			if model.Capability != "text" || model.ContextWindow != 0 || model.MaxOutputTokens != 0 {
				t.Fatalf("model view = %+v", model)
			}
		}
	})
	t.Run("configured_limits_apply", func(t *testing.T) {
		env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{limits: AgentWorkerLimits{
			MaxSteps: 5, MaxTokensPerStep: 512, MaxCostMicrocredits: 999, ContextWindow: 8192,
		}})
		wire := env.profile(agentWorkerTestOwner, "drama", "work-1")
		if want := (AgentWorkerLimits{MaxSteps: 5, MaxTokensPerStep: 512, MaxCostMicrocredits: 999, ContextWindow: 8192, MaxToolCallsPerStep: 8, MaxQueuePerSession: 10, MaxQueuePerUser: 20, MaxReadCallsPerRun: 20}); wire.Limits != want {
			t.Fatalf("configured limits = %+v, want %+v", wire.Limits, want)
		}
		if wire.Models[0].ContextWindow != 0 || wire.Models[0].MaxOutputTokens != 0 {
			t.Fatalf("undeclared model window = %d/%d, want omitted (not derived from platform limit 8192)",
				wire.Models[0].ContextWindow, wire.Models[0].MaxOutputTokens)
		}
	})
	t.Run("agent_policy_overrides_effective_limits", func(t *testing.T) {
		env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{})
		env.handler.policy = func(context.Context) agentgatewayapi.AgentPolicy {
			return agentgatewayapi.AgentPolicy{
				MaxStepsPerTurn:     20,
				MaxToolCallsPerStep: 4,
				MaxQueuePerSession:  3,
				MaxQueuePerUser:     7,
				MaxTokensPerStep:    2048,
				MaxCostMicrocredits: 123456,
				ContextWindow:       262144,
				MaxReadCallsPerRun:  37,
			}
		}
		wire := env.profile(agentWorkerTestOwner, "asset", "asset-1")
		want := AgentWorkerLimits{
			MaxSteps: 20, MaxTokensPerStep: 2048, MaxCostMicrocredits: 123456, ContextWindow: 262144,
			MaxToolCallsPerStep: 4, MaxQueuePerSession: 3, MaxQueuePerUser: 7, MaxReadCallsPerRun: 37,
		}
		if wire.Limits != want {
			t.Fatalf("policy-overridden limits = %+v, want %+v", wire.Limits, want)
		}
		for _, model := range wire.Models {
			if model.ContextWindow != 0 || model.MaxOutputTokens != 0 {
				t.Fatalf("policy context_window leaked into undeclared model view: %+v", model)
			}
		}
	})
	t.Run("agent_policy_zero_and_out_of_range_fields_are_ignored", func(t *testing.T) {
		env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{})
		baseWant := AgentWorkerLimits{
			MaxSteps: 12, MaxTokensPerStep: 16384, MaxCostMicrocredits: 50000, ContextWindow: 131072,
			MaxToolCallsPerStep: 8, MaxQueuePerSession: 10, MaxQueuePerUser: 20, MaxReadCallsPerRun: 20,
		}
		cases := []struct {
			name   string
			policy agentgatewayapi.AgentPolicy
			want   AgentWorkerLimits
		}{
			{"zero_absent", agentgatewayapi.AgentPolicy{}, baseWant},
			{"above_ceiling", agentgatewayapi.AgentPolicy{
				MaxStepsPerTurn: 101, MaxToolCallsPerStep: 65, MaxQueuePerSession: 101, MaxQueuePerUser: 201,
				MaxTokensPerStep: 131073, MaxCostMicrocredits: 1_000_000_001, ContextWindow: 4_194_305,
				MaxReadCallsPerRun: 201,
			}, baseWant},
			{"below_floor", agentgatewayapi.AgentPolicy{
				MaxStepsPerTurn: -1, MaxToolCallsPerStep: -1, MaxQueuePerSession: -1, MaxQueuePerUser: -1,
				MaxTokensPerStep: -1, MaxCostMicrocredits: -1, ContextWindow: -1, MaxReadCallsPerRun: -1,
			}, baseWant},
			{"valid_mixed_with_ignored", agentgatewayapi.AgentPolicy{
				MaxStepsPerTurn: 15, MaxToolCallsPerStep: 65, MaxTokensPerStep: 1000,
				MaxCostMicrocredits: -1, ContextWindow: 32768, MaxReadCallsPerRun: 55,
			}, AgentWorkerLimits{
				MaxSteps: 15, MaxTokensPerStep: 1000, MaxCostMicrocredits: 50000, ContextWindow: 32768,
				MaxToolCallsPerStep: 8, MaxQueuePerSession: 10, MaxQueuePerUser: 20, MaxReadCallsPerRun: 55,
			}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				env.handler.policy = func(context.Context) agentgatewayapi.AgentPolicy { return tc.policy }
				wire := env.profile(agentWorkerTestOwner, "asset", "asset-1")
				if wire.Limits != tc.want {
					t.Fatalf("limits = %+v, want %+v", wire.Limits, tc.want)
				}
			})
		}
	})
	t.Run("read_call_limits_bounds_and_fallback", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			limits AgentWorkerLimits
			policy agentgatewayapi.AgentPolicy
			want   int
		}{
			{"default_zero_limits", AgentWorkerLimits{}, agentgatewayapi.AgentPolicy{}, 20},
			{"negative_configured_defaults", AgentWorkerLimits{MaxReadCallsPerRun: -5}, agentgatewayapi.AgentPolicy{}, 20},
			{"configured_override_without_policy", AgentWorkerLimits{MaxReadCallsPerRun: 45}, agentgatewayapi.AgentPolicy{}, 45},
			{"configured_override_zero_policy_keeps", AgentWorkerLimits{MaxReadCallsPerRun: 45}, agentgatewayapi.AgentPolicy{MaxReadCallsPerRun: 0}, 45},
			{"old_policy_row_missing_field_keeps_default", AgentWorkerLimits{}, agentgatewayapi.AgentPolicy{}, 20},
			{"policy_lower_bound", AgentWorkerLimits{}, agentgatewayapi.AgentPolicy{MaxReadCallsPerRun: 1}, 1},
			{"policy_upper_bound", AgentWorkerLimits{}, agentgatewayapi.AgentPolicy{MaxReadCallsPerRun: 200}, 200},
			{"policy_above_range_ignored", AgentWorkerLimits{}, agentgatewayapi.AgentPolicy{MaxReadCallsPerRun: 201}, 20},
			{"policy_negative_ignored", AgentWorkerLimits{}, agentgatewayapi.AgentPolicy{MaxReadCallsPerRun: -1}, 20},
		} {
			t.Run(tc.name, func(t *testing.T) {
				env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{limits: tc.limits})
				env.handler.policy = func(context.Context) agentgatewayapi.AgentPolicy { return tc.policy }
				wire := env.profile(agentWorkerTestOwner, "asset", "asset-1")
				if wire.Limits.MaxReadCallsPerRun != tc.want {
					t.Fatalf("max_read_calls_per_run = %d, want %d", wire.Limits.MaxReadCallsPerRun, tc.want)
				}
				raw, err := json.Marshal(wire.Limits)
				if err != nil {
					t.Fatal(err)
				}
				var decoded map[string]json.RawMessage
				if err := json.Unmarshal(raw, &decoded); err != nil {
					t.Fatal(err)
				}
				if _, ok := decoded["max_read_calls_per_run"]; !ok {
					t.Fatalf("limits JSON omitted max_read_calls_per_run: %s", raw)
				}
			})
		}
	})
	t.Run("unknown_scope_type_returns_scope_disabled_and_no_tools", func(t *testing.T) {
		env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{})
		wire := env.profile(agentWorkerTestOwner, "workbench", "wb-1")
		if !wire.OwnerActive || wire.ScopeEnabled {
			t.Fatalf("owner_active=%v scope_enabled=%v, want true/false", wire.OwnerActive, wire.ScopeEnabled)
		}
		if len(wire.Tools) != 0 {
			t.Fatalf("disabled scope returned tools: %+v", wire.Tools)
		}
		if len(wire.Models) != 2 {
			t.Fatalf("disabled scope returned models = %+v", wire.Models)
		}
		rec := env.do(agentgateway.PlatformBasePath+"/profile", env.headers(agentWorkerTestOwner),
			map[string]any{"owner_user_id": agentWorkerTestOwner, "scope": map[string]any{"type": "workbench", "id": "wb-1"}})
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
			t.Fatal(err)
		}
		if string(raw["tools"]) != "[]" {
			t.Fatalf("disabled scope tools JSON = %s, want []", raw["tools"])
		}
	})
	t.Run("suspended_and_unknown_owner_return_owner_inactive_without_disclosure", func(t *testing.T) {
		env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{catalog: agentWorkerRealCatalog(t)})
		for _, owner := range []string{"suspended", "ghost"} {
			body := map[string]any{"owner_user_id": owner, "scope": map[string]any{"type": "drama", "id": "work-1"}}
			rec := env.do(agentgateway.PlatformBasePath+"/profile", env.headers(owner), body)
			if rec.Code != http.StatusOK {
				t.Fatalf("owner %s profile status=%d body=%s", owner, rec.Code, rec.Body.String())
			}
			var wire agentWorkerProfileWire
			if err := json.Unmarshal(rec.Body.Bytes(), &wire); err != nil {
				t.Fatal(err)
			}
			if wire.OwnerActive || wire.ScopeEnabled || len(wire.Models) != 0 || len(wire.Tools) != 0 {
				t.Fatalf("inactive owner %s profile leaked state: %+v", owner, wire)
			}
		}
	})
	t.Run("model_catalog_failure_is_unavailable", func(t *testing.T) {
		env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{modelsErr: errors.New("model store down")})
		rec := env.do(agentgateway.PlatformBasePath+"/profile", env.headers(agentWorkerTestOwner),
			map[string]any{"owner_user_id": agentWorkerTestOwner, "scope": map[string]any{"type": "asset", "id": "asset-1"}})
		requireAgentWorkerError(t, rec, http.StatusServiceUnavailable, "unavailable")
	})
	t.Run("invalid_requests_and_auth", func(t *testing.T) {
		env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{})
		path := agentgateway.PlatformBasePath + "/profile"
		requireAgentWorkerError(t, env.do(path, env.headers(agentWorkerTestOwner),
			map[string]any{"owner_user_id": agentWorkerTestOwner, "scope": map[string]any{"type": "asset"}}), http.StatusBadRequest, "invalid")
		requireAgentWorkerError(t, env.do(path, env.headers(agentWorkerTestOwner),
			map[string]any{"owner_user_id": agentWorkerTestOwner}), http.StatusBadRequest, "invalid")
		requireAgentWorkerError(t, env.do(path, env.headers(agentWorkerTestOwner),
			map[string]any{"owner_user_id": "bob", "scope": map[string]any{"type": "asset", "id": "asset-1"}}), http.StatusForbidden, "forbidden")
		headers := env.headers(agentWorkerTestOwner)
		delete(headers, agentgateway.DelegationHeader)
		requireAgentWorkerError(t, env.do(path, headers, map[string]any{"owner_user_id": agentWorkerTestOwner, "scope": map[string]any{"type": "asset", "id": "asset-1"}}), http.StatusUnauthorized, "unauthorized")
		headers = env.headers(agentWorkerTestOwner)
		headers[agentgateway.ContractVersionHeader] = "9"
		requireAgentWorkerError(t, env.do(path, headers, map[string]any{"owner_user_id": agentWorkerTestOwner, "scope": map[string]any{"type": "asset", "id": "asset-1"}}), http.StatusUpgradeRequired, "contract_version_unsupported")
	})
	t.Run("profile_reads_only_the_live_catalog", func(t *testing.T) {
		// A catalog with one registered read tool explicitly scoped to drama
		// must disclose exactly that tool; the profile never injects a
		// hardcoded catalog of its own.
		onlyRead := []toolapi.Spec{{Name: "test.tool.read", Version: 1, Surfaces: []string{"agent"}, Scopes: []string{"drama"}, InputSchema: agentWorkerTestInputSchema(),
			Write: false, Approval: toolapi.ApprovalNone, Cost: toolapi.CostHint{Unit: "none"}}}
		env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{toolSpecs: onlyRead})
		wire := env.profile(agentWorkerTestOwner, "drama", "work-1")
		if len(wire.Tools) != 1 || wire.Tools[0].Name != "test.tool.read" {
			t.Fatalf("profile tools = %+v, want only the live test.tool.read", wire.Tools)
		}
		// The same no-longer-declared tool is not exposed to another scope.
		other := env.profile(agentWorkerTestOwner, "canvas", "canvas-1")
		if len(other.Tools) != 0 {
			t.Fatalf("explicit drama tool leaked into canvas profile: %+v", other.Tools)
		}
	})
}

func TestNewAgentWorkerPlatform_ValidatesDeps(t *testing.T) {
	catalog := agentWorkerRealCatalog(t)
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{})
	base := AgentWorkerPlatformDeps{
		ServiceToken: "svc", DelegationKey: "del", ApprovalKey: "app", Catalog: catalog,
		Models: env.models, Owners: env.owners, Journal: env.journal,
		VerifyControl: func(context.Context, string, string, agentWorkerScopeRef, AgentWorkerControlRef) error { return nil },
	}
	cases := []struct {
		name   string
		mutate func(*AgentWorkerPlatformDeps)
	}{
		{"service_token", func(d *AgentWorkerPlatformDeps) { d.ServiceToken = "" }},
		{"delegation_key", func(d *AgentWorkerPlatformDeps) { d.DelegationKey = "" }},
		{"approval_key", func(d *AgentWorkerPlatformDeps) { d.ApprovalKey = "" }},
		{"catalog", func(d *AgentWorkerPlatformDeps) { d.Catalog = nil }},
		{"models", func(d *AgentWorkerPlatformDeps) { d.Models = nil }},
		{"owners", func(d *AgentWorkerPlatformDeps) { d.Owners = nil }},
		{"journal", func(d *AgentWorkerPlatformDeps) { d.Journal = nil }},
		{"verify_control", func(d *AgentWorkerPlatformDeps) { d.VerifyControl = nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			deps := base
			tc.mutate(&deps)
			if handler, err := NewAgentWorkerPlatform(deps); err == nil || handler != nil {
				t.Fatalf("NewAgentWorkerPlatform with missing %s = (%v, %v), want error", tc.name, handler, err)
			}
		})
	}
	handler, err := NewAgentWorkerPlatform(base)
	if err != nil || handler == nil {
		t.Fatalf("NewAgentWorkerPlatform valid: handler=%v err=%v", handler, err)
	}
	if handler.limits != (AgentWorkerLimits{MaxSteps: 12, MaxTokensPerStep: 16384, MaxCostMicrocredits: 50000, ContextWindow: 131072, MaxToolCallsPerStep: 8, MaxQueuePerSession: 10, MaxQueuePerUser: 20, MaxReadCallsPerRun: 20}) {
		t.Fatalf("default limits = %+v", handler.limits)
	}
	if handler.definitionID != "platform.agent" || handler.definitionVersion != 1 {
		t.Fatalf("default definition = %s@%d", handler.definitionID, handler.definitionVersion)
	}
	var _ AgentWorkerModelCatalog = env.models
	var _ AgentWorkerOwnerDirectory = env.owners
	var _ = agentcontextapi.Optional
	var _ = identityapi.Principal{}
	var _ = operations.StatusIntent
}

func TestAgentWorkerProfile_PlatformSelfExposesOnlyExplicitReadOnlyTools(t *testing.T) {
	specs := []toolapi.Spec{
		{Name: "test.platform.read", Version: 1, Surfaces: []string{"agent"}, Scopes: []string{"platform"},
			InputSchema: agentWorkerTestInputSchema(), Write: false, Approval: toolapi.ApprovalNone, Cost: toolapi.CostHint{Unit: "none"}},
		{Name: "test.platform.write", Version: 1, Surfaces: []string{"agent"}, Scopes: []string{"platform"},
			InputSchema: agentWorkerTestInputSchema(), Write: true, Approval: toolapi.ApprovalAlways, Cost: toolapi.CostHint{Unit: "none"}},
		{Name: "test.tool.cross", Version: 1, Surfaces: []string{"agent"},
			InputSchema: agentWorkerTestInputSchema(), Write: false, Approval: toolapi.ApprovalNone, Cost: toolapi.CostHint{Unit: "none"}},
		{Name: "test.canvas.only", Version: 1, Surfaces: []string{"agent"}, Scopes: []string{"canvas"},
			InputSchema: agentWorkerTestInputSchema(), Write: false, Approval: toolapi.ApprovalNone, Cost: toolapi.CostHint{Unit: "none"}},
	}
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{toolSpecs: specs})

	wire := env.profile(agentWorkerTestOwner, "platform", "self")
	if !wire.OwnerActive || !wire.ScopeEnabled {
		t.Fatalf("platform/self owner_active=%v scope_enabled=%v, want true/true", wire.OwnerActive, wire.ScopeEnabled)
	}
	if len(wire.Tools) != 1 || wire.Tools[0].Name != "test.platform.read" {
		t.Fatalf("platform/self tools = %+v, want only explicit read-only test.platform.read", wire.Tools)
	}
	if wire.Tools[0].Write || !reflect.DeepEqual(wire.Tools[0].Scopes, []string{"platform"}) {
		t.Fatalf("platform/self tool view = %+v", wire.Tools[0])
	}
	if len(wire.Models) != 2 {
		t.Fatalf("platform/self models = %+v, want 2 text models", wire.Models)
	}

	wrong := env.profile(agentWorkerTestOwner, "platform", "other")
	if !wrong.OwnerActive || wrong.ScopeEnabled || len(wrong.Tools) != 0 {
		t.Fatalf("platform/other owner_active=%v scope_enabled=%v tools=%d, want true/false/0", wrong.OwnerActive, wrong.ScopeEnabled, len(wrong.Tools))
	}

	// Explicit canvas tools appear under canvas, never under platform.
	canvasWire := env.profile(agentWorkerTestOwner, "canvas", "canvas-1")
	if !canvasWire.ScopeEnabled || len(canvasWire.Tools) != 1 || canvasWire.Tools[0].Name != "test.canvas.only" {
		t.Fatalf("canvas tools = %+v, want only test.canvas.only", canvasWire.Tools)
	}
}

func TestAgentWorkerProfile_ProjectsDeclaredTokenWindows(t *testing.T) {
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{
		models: []logicalmodelapi.LogicalModel{
			{ID: "lm-context", Code: "model-context", Capability: "text", Enabled: true, ActiveRevisionID: "rev-context"},
			{ID: "lm-full", Code: "model-full", Capability: "text", Enabled: true, ActiveRevisionID: "rev-full"},
			{ID: "lm-none", Code: "model-none", Capability: "text", Enabled: true, ActiveRevisionID: "rev-none"},
			{ID: "lm-null", Code: "model-null", Capability: "text", Enabled: true, ActiveRevisionID: "rev-null"},
			{ID: "lm-output", Code: "model-output", Capability: "text", Enabled: true, ActiveRevisionID: "rev-output"},
			{ID: "lm-plain", Code: "model-plain", Capability: "text", Enabled: true},
		},
		limits: AgentWorkerLimits{MaxSteps: 12, MaxTokensPerStep: 4096, MaxCostMicrocredits: 50000, ContextWindow: 8192},
	})
	env.models.revisions = map[string]logicalmodelapi.Revision{
		"rev-full":    {ID: "rev-full", CapabilitySpec: json.RawMessage(`{"version":1,"capability":"text","context_window":200000,"max_output_tokens":16384,"reasoning":{"supported":true,"levels":["low","high"],"default":"low"},"custom_block":{"ignored":true}}`)},
		"rev-context": {ID: "rev-context", CapabilitySpec: json.RawMessage(`{"capability":"text","context_window":65536}`)},
		"rev-output":  {ID: "rev-output", CapabilitySpec: json.RawMessage(`{"capability":"text","max_output_tokens":2048}`)},
		"rev-none":    {ID: "rev-none", CapabilitySpec: json.RawMessage(`{}`)},
		"rev-null":    {ID: "rev-null", CapabilitySpec: json.RawMessage(`{"context_window":null,"max_output_tokens":null}`)},
	}

	rec := env.do(agentgateway.PlatformBasePath+"/profile", env.headers(agentWorkerTestOwner),
		map[string]any{"owner_user_id": agentWorkerTestOwner, "scope": map[string]any{"type": "asset", "id": "asset-1"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("profile status=%d body=%s", rec.Code, rec.Body.String())
	}
	assertNoAgentWorkerSecrets(t, rec.Body.String())
	var wire struct {
		Models []struct {
			ID              string `json:"id"`
			ContextWindow   *int   `json:"context_window"`
			MaxOutputTokens *int   `json:"max_output_tokens"`
			Reasoning       *struct {
				Supported bool     `json:"supported"`
				Levels    []string `json:"levels"`
				Default   string   `json:"default"`
			} `json:"reasoning"`
		} `json:"models"`
		Limits AgentWorkerLimits `json:"limits"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &wire); err != nil {
		t.Fatalf("decode profile: %v", err)
	}
	if wire.Limits.ContextWindow != 8192 {
		t.Fatalf("platform limits context_window = %d, want configured 8192", wire.Limits.ContextWindow)
	}
	if len(wire.Models) != 6 {
		t.Fatalf("models = %+v, want 6 declared text models", wire.Models)
	}
	byID := map[string]int{}
	for i, model := range wire.Models {
		byID[model.ID] = i
	}

	full := wire.Models[byID["model-full"]]
	if full.ContextWindow == nil || *full.ContextWindow != 200000 {
		t.Fatalf("model-full context_window = %v, want declared 200000 (not capped to platform 8192)", full.ContextWindow)
	}
	if full.MaxOutputTokens == nil || *full.MaxOutputTokens != 16384 {
		t.Fatalf("model-full max_output_tokens = %v, want declared 16384", full.MaxOutputTokens)
	}
	if full.Reasoning == nil || !full.Reasoning.Supported || full.Reasoning.Default != "low" ||
		!reflect.DeepEqual(full.Reasoning.Levels, []string{"low", "high"}) {
		t.Fatalf("model-full reasoning = %+v", full.Reasoning)
	}

	contextOnly := wire.Models[byID["model-context"]]
	if contextOnly.ContextWindow == nil || *contextOnly.ContextWindow != 65536 {
		t.Fatalf("model-context context_window = %v, want declared 65536", contextOnly.ContextWindow)
	}
	if contextOnly.MaxOutputTokens != nil || contextOnly.Reasoning != nil {
		t.Fatalf("model-context unexpectedly carries max_output_tokens/reasoning: %+v", contextOnly)
	}

	outputOnly := wire.Models[byID["model-output"]]
	if outputOnly.ContextWindow != nil || outputOnly.Reasoning != nil {
		t.Fatalf("model-output unexpectedly carries context_window/reasoning: %+v", outputOnly)
	}
	if outputOnly.MaxOutputTokens == nil || *outputOnly.MaxOutputTokens != 2048 {
		t.Fatalf("model-output max_output_tokens = %v, want declared 2048", outputOnly.MaxOutputTokens)
	}

	for _, id := range []string{"model-none", "model-null", "model-plain"} {
		model := wire.Models[byID[id]]
		if model.ContextWindow != nil || model.MaxOutputTokens != nil {
			t.Fatalf("%s window = %v/%v, want both omitted when undeclared", id, model.ContextWindow, model.MaxOutputTokens)
		}
	}
}

func TestAgentPolicySettingSpec_DefaultAndRangeValidation(t *testing.T) {
	found := false
	for _, spec := range capabilityPolicySettingSpecs() {
		if spec.Key != agentgatewayapi.KeyAgentPolicy {
			continue
		}
		found = true
		if spec.Kind != "json" || spec.Owner != "agentgateway" {
			t.Fatalf("agent policy key spec = kind %q owner %q, want json/agentgateway", spec.Kind, spec.Owner)
		}
		if len(spec.Default) == 0 || spec.Validate == nil {
			t.Fatal("agent policy key spec must declare a default JSON document and validator")
		}
		wantDefault := agentgatewayapi.AgentPolicy{
			MaxStepsPerTurn:     agentgatewayapi.DefaultMaxStepsPerTurn,
			MaxToolCallsPerStep: agentgatewayapi.DefaultMaxToolCallsPerStep,
			MaxQueuePerSession:  agentgatewayapi.DefaultMaxQueuePerSession,
			MaxQueuePerUser:     agentgatewayapi.DefaultMaxQueuePerUser,
			MaxTokensPerStep:    agentgatewayapi.DefaultMaxTokensPerStep,
			MaxCostMicrocredits: agentgatewayapi.DefaultMaxCostMicrocredits,
			ContextWindow:       agentgatewayapi.DefaultContextWindow,
			MaxReadCallsPerRun:  agentgatewayapi.DefaultMaxReadCallsPerRun,
		}
		var decoded agentgatewayapi.AgentPolicy
		if err := json.Unmarshal(spec.Default, &decoded); err != nil {
			t.Fatalf("decode agent policy default: %v", err)
		}
		if decoded != wantDefault {
			t.Fatalf("agent policy default = %+v, want %+v", decoded, wantDefault)
		}
		if err := spec.Validate(spec.Default); err != nil {
			t.Fatalf("agent policy default fails its own validator: %v", err)
		}

		fields := []struct {
			name     string
			min, max int64
		}{
			{"max_steps_per_turn", agentgatewayapi.MinMaxStepsPerTurn, agentgatewayapi.MaxMaxStepsPerTurn},
			{"max_tool_calls_per_step", agentgatewayapi.MinMaxToolCallsPerStep, agentgatewayapi.MaxMaxToolCallsPerStep},
			{"max_queue_per_session", agentgatewayapi.MinMaxQueuePerSession, agentgatewayapi.MaxMaxQueuePerSession},
			{"max_queue_per_user", agentgatewayapi.MinMaxQueuePerUser, agentgatewayapi.MaxMaxQueuePerUser},
			{"max_tokens_per_step", agentgatewayapi.MinMaxTokensPerStep, agentgatewayapi.MaxMaxTokensPerStep},
			{"max_cost_microcredits", agentgatewayapi.MinMaxCostMicrocredits, agentgatewayapi.MaxMaxCostMicrocredits},
			{"context_window", agentgatewayapi.MinContextWindow, agentgatewayapi.MaxContextWindow},
			{"max_read_calls_per_run", agentgatewayapi.MinMaxReadCallsPerRun, agentgatewayapi.MaxMaxReadCallsPerRun},
		}
		for _, field := range fields {
			for _, valid := range []int64{field.min, field.max} {
				raw, err := json.Marshal(map[string]int64{field.name: valid})
				if err != nil {
					t.Fatal(err)
				}
				if err := spec.Validate(raw); err != nil {
					t.Errorf("%s=%d rejected: %v", field.name, valid, err)
				}
			}
			zero, err := json.Marshal(map[string]int64{field.name: 0})
			if err != nil {
				t.Fatal(err)
			}
			if err := spec.Validate(zero); err != nil {
				t.Errorf("%s=0 (absent) rejected: %v", field.name, err)
			}
			for _, invalid := range []int64{-1, field.max + 1} {
				raw, err := json.Marshal(map[string]int64{field.name: invalid})
				if err != nil {
					t.Fatal(err)
				}
				if err := spec.Validate(raw); err == nil {
					t.Errorf("%s=%d accepted, want out-of-range rejection", field.name, invalid)
				}
			}
		}
		for _, raw := range []string{
			``,
			`null`,
			`[]`,
			`"text"`,
			`{"context_window":"131072"}`,
			`{"context_window":1.5}`,
			`{"max_tokens_per_step":4096.5}`,
			`{"max_cost_microcredits":50000.5}`,
			`{"max_cost_microcredits":"50000"}`,
			`{"max_read_calls_per_run":"20"}`,
			`{"max_read_calls_per_run":20.5}`,
			`{"max_read_calls_per_run":-1}`,
			`{"max_read_calls_per_run":201}`,
			`{"max_steps_per_turn":12`,
		} {
			if err := spec.Validate(json.RawMessage(raw)); err == nil {
				t.Errorf("malformed agent policy %q accepted", raw)
			}
		}
	}
	if !found {
		t.Fatal("capabilityPolicySettingSpecs is missing agent.policy")
	}
}
