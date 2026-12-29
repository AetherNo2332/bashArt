package assembly

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"testing"

	identityapi "bashart/backend/capability/identity/api"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/toolapi"
	"bashart/backend/foundation/toolcatalog"
)

// TestStoredModelStepResult_HasNoReasoningField pins the frozen B02 model-step
// contract: the Node ModelStepResult / PlatformModelStepResponse and the Go
// agentWorkerModelStepResponse carry text and tool calls only. Provider
// reasoning is intentionally not persisted; a reasoning key must not reappear in
// the durable Task result without a matching contract change on both sides.
func TestStoredModelStepResult_HasNoReasoningField(t *testing.T) {
	stored := storedModelStepResult{
		StepID: "ms_1", Text: "answer", StopReason: "tool_use",
		ToolCalls: []map[string]any{{"call_id": "c1", "name": "t1", "args": map[string]any{}}},
	}
	stored.Usage.InputTokens = 11
	stored.Usage.OutputTokens = 7
	body, err := json.Marshal(stored)
	if err != nil {
		t.Fatalf("marshal stored result: %v", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatalf("unmarshal stored result: %v", err)
	}
	if _, ok := raw["reasoning"]; ok {
		t.Fatalf("stored model-step result unexpectedly carries reasoning: %s", body)
	}
	wantKeys := []string{"step_id", "stop_reason", "text", "tool_calls", "usage"}
	gotKeys := make([]string, 0, len(raw))
	for key := range raw {
		gotKeys = append(gotKeys, key)
	}
	sort.Strings(gotKeys)
	if !reflect.DeepEqual(gotKeys, wantKeys) {
		t.Fatalf("stored result keys = %v, want %v", gotKeys, wantKeys)
	}
	if _, ok := reflect.TypeOf(agentWorkerModelStepOutput{}).FieldByName("Reasoning"); ok {
		t.Fatal("agentWorkerModelStepOutput must not carry reasoning: frozen model-step frames cannot carry it")
	}

	snap := taskapi.TaskSnapshot{Result: body, Billing: taskapi.Billing{Charged: 42}}
	out, err := modelStepOutputFromTask(snap, "ms_1")
	if err != nil {
		t.Fatalf("modelStepOutputFromTask: %v", err)
	}
	if out.StepID != "ms_1" || out.Text != "answer" || out.StopReason != "tool_use" ||
		len(out.ToolCalls) != 1 || out.Usage.InputTokens != 11 || out.Usage.OutputTokens != 7 || out.CostMicrocredits != 42 {
		t.Fatalf("model-step output = %+v", out)
	}

	// A durable result that still contains a reasoning key (written before the
	// dead field was removed) decodes exactly like one without it: the output
	// has no field for it and text/stop reason/usage are unchanged.
	legacy := taskapi.TaskSnapshot{
		Result:  json.RawMessage(`{"step_id":"ms_1","text":"answer","reasoning":"hidden","stop_reason":"stop","usage":{"input_tokens":3,"output_tokens":2}}`),
		Billing: taskapi.Billing{Charged: 5},
	}
	legacyOut, err := modelStepOutputFromTask(legacy, "ms_1")
	if err != nil {
		t.Fatalf("legacy result decode: %v", err)
	}
	if legacyOut.Text != "answer" || legacyOut.StopReason != "stop" ||
		legacyOut.Usage.InputTokens != 3 || legacyOut.Usage.OutputTokens != 2 || legacyOut.CostMicrocredits != 5 {
		t.Fatalf("legacy model-step output = %+v", legacyOut)
	}
}

func TestAgentModelStepReasoningCanonicalVocabulary(t *testing.T) {
	for _, valid := range []string{"", "off", "minimal", "low", "medium", "high", "xhigh", "max"} {
		if !agentModelStepReasoningCanonical(valid) {
			t.Errorf("canonical reasoning level %q rejected", valid)
		}
	}
	for _, invalid := range []string{"balanced", "HIGH", "none", "on", "auto"} {
		if agentModelStepReasoningCanonical(invalid) {
			t.Errorf("non-canonical reasoning level %q accepted", invalid)
		}
	}
}

func TestResolveClaimOwnerPrincipal_CrossUser(t *testing.T) {
	caller := taskapi.Principal{OwnerKind: "user", UserID: "user-a", Role: "user"}

	// Same owner: reuse caller without invoking lookup.
	lookedUp := false
	got, err := resolveClaimOwnerPrincipal(context.Background(), caller, "user-a", func(context.Context, string) (identityapi.Principal, error) {
		lookedUp = true
		return identityapi.Principal{}, errors.New("should not be called")
	})
	if err != nil || got.UserID != "user-a" || lookedUp {
		t.Fatalf("same-owner = (%+v, %v, lookedUp=%v), want user-a without lookup", got, err, lookedUp)
	}

	// Cross-user claim: return the claimed task's owner principal, not caller.
	got, err = resolveClaimOwnerPrincipal(context.Background(), caller, "user-b", func(_ context.Context, userID string) (identityapi.Principal, error) {
		if userID != "user-b" {
			t.Fatalf("lookup userID = %q, want user-b", userID)
		}
		return identityapi.Principal{OwnerKind: "user", UserID: "user-b", Role: "user", Status: "active"}, nil
	})
	if err != nil || got.UserID != "user-b" || got.OwnerKind != "user" {
		t.Fatalf("cross-owner = (%+v, %v), want user-b", got, err)
	}

	// Missing/mismatched/erroring owner lookup fails closed.
	if _, err := resolveClaimOwnerPrincipal(context.Background(), caller, "user-b", func(context.Context, string) (identityapi.Principal, error) {
		return identityapi.Principal{UserID: "wrong-user"}, nil
	}); err == nil {
		t.Fatal("mismatched owner unexpectedly succeeded")
	}
	if _, err := resolveClaimOwnerPrincipal(context.Background(), caller, "user-b", func(context.Context, string) (identityapi.Principal, error) {
		return identityapi.Principal{}, errors.New("boom")
	}); err == nil {
		t.Fatal("lookup error unexpectedly succeeded")
	}
	if _, err := resolveClaimOwnerPrincipal(context.Background(), caller, "", nil); err == nil {
		t.Fatal("empty claimed user id unexpectedly succeeded")
	}
}

type stubToolProvider struct {
	specs []toolapi.Spec
}

func (s stubToolProvider) Tools() []toolapi.Spec { return s.specs }
func (s stubToolProvider) Invoke(context.Context, toolapi.Call) (toolapi.Result, error) {
	return toolapi.Result{}, nil
}

func TestResolveModelStepTools(t *testing.T) {
	if got, err := resolveModelStepTools(nil, nil); err != nil || len(got) != 0 {
		t.Fatalf("empty tools = (%v, %v), want empty nil error", got, err)
	}
	if _, err := resolveModelStepTools(nil, []string{"skill.file.read"}); err == nil {
		t.Fatal("expected error when catalog is nil for non-empty tools")
	}
	cat, err := toolcatalog.New(toolcatalog.Deps{
		Providers: []toolapi.Provider{
			stubToolProvider{specs: []toolapi.Spec{{
				Name:        "skill.file.read",
				Version:     1,
				InputSchema: json.RawMessage(`{"type":"object","required":["skill_id","path"]}`),
			}}},
		},
	})
	if err != nil {
		t.Fatalf("toolcatalog.New: %v", err)
	}
	resolved, err := resolveModelStepTools(cat, []string{"skill.file.read", "skill.file.read"})
	if err != nil {
		t.Fatalf("resolveModelStepTools: %v", err)
	}
	if len(resolved) != 1 || resolved[0]["name"] != "skill.file.read" {
		t.Fatalf("resolved = %#v, want single skill.file.read", resolved)
	}
	if _, err := resolveModelStepTools(cat, []string{"missing.tool"}); err == nil {
		t.Fatal("expected error for unknown tool")
	}
}

func int64Ptr(value int64) *int64 { return &value }

// usageJSONMap decodes the "usage" object of a serialized Task result or
// model-step response. Key presence is part of the assertion: an omitted key
// is absent from the map while an explicit zero is present as 0.
func usageJSONMap(t *testing.T, body []byte) map[string]int64 {
	t.Helper()
	var top map[string]json.RawMessage
	if err := json.Unmarshal(body, &top); err != nil {
		t.Fatalf("decode payload JSON: %v; body=%s", err, body)
	}
	raw, ok := top["usage"]
	if !ok {
		t.Fatalf("payload has no usage: %s", body)
	}
	var usage map[string]int64
	if err := json.Unmarshal(raw, &usage); err != nil {
		t.Fatalf("decode usage JSON: %v; usage=%s", err, raw)
	}
	return usage
}

func requireUsagePointers(t *testing.T, label string, gotCached, gotCacheWrite, wantCached, wantCacheWrite *int64) {
	t.Helper()
	requirePointer := func(field string, got, want *int64) {
		t.Helper()
		if want == nil {
			if got != nil {
				t.Fatalf("%s %s = %d (present), want omitted", label, field, *got)
			}
			return
		}
		if got == nil {
			t.Fatalf("%s %s omitted, want %d", label, field, *want)
		}
		if *got != *want {
			t.Fatalf("%s %s = %d, want %d", label, field, *got, *want)
		}
	}
	requirePointer("cached_tokens", gotCached, wantCached)
	requirePointer("cache_write_tokens", gotCacheWrite, wantCacheWrite)
}

func usageTestRequest(t *testing.T) modelStepRequestObject {
	t.Helper()
	var request modelStepRequestObject
	if err := json.Unmarshal([]byte(`{"system":"sys","messages":[{"role":"user","content":"hello"}],"max_output_tokens":64}`), &request); err != nil {
		t.Fatalf("decode model-step request: %v", err)
	}
	return request
}

// TestAgentBilling_ProviderUsagePresence pins how the raw provider usage map is
// mapped onto the settlement counters and the presence-aware worker usage.
// Only existing known keys are exercised here (cached_tokens,
// cache_write_tokens, cache_read_input_tokens, cache_creation_input_tokens,
// prompt_tokens_details.cached_tokens, input_tokens_details.cached_tokens);
// no provider alias is added.
func TestAgentBilling_ProviderUsagePresence(t *testing.T) {
	base := func(extra map[string]any) map[string]any {
		raw := map[string]any{"input_tokens": float64(100), "output_tokens": float64(20)}
		for key, value := range extra {
			raw[key] = value
		}
		return raw
	}
	cases := []struct {
		name           string
		raw            map[string]any
		wantSettlement taskapi.Usage
		wantCached     *int64
		wantCacheWrite *int64
	}{
		{
			name:           "missing_cache_keys_stay_absent",
			raw:            base(nil),
			wantSettlement: taskapi.Usage{InputTokens: 100, OutputTokens: 20},
		},
		{
			name:           "cached_tokens_explicit_zero",
			raw:            base(map[string]any{"cached_tokens": float64(0)}),
			wantSettlement: taskapi.Usage{InputTokens: 100, OutputTokens: 20},
			wantCached:     int64Ptr(0),
		},
		{
			name:           "cache_write_tokens_explicit_zero",
			raw:            base(map[string]any{"cache_write_tokens": float64(0)}),
			wantSettlement: taskapi.Usage{InputTokens: 100, OutputTokens: 20},
			wantCacheWrite: int64Ptr(0),
		},
		{
			name:           "both_cache_counters_explicit_zero",
			raw:            base(map[string]any{"cached_tokens": float64(0), "cache_write_tokens": float64(0)}),
			wantSettlement: taskapi.Usage{InputTokens: 100, OutputTokens: 20},
			wantCached:     int64Ptr(0),
			wantCacheWrite: int64Ptr(0),
		},
		{
			name:           "positive_cache_counters",
			raw:            base(map[string]any{"cached_tokens": float64(25), "cache_write_tokens": float64(10)}),
			wantSettlement: taskapi.Usage{InputTokens: 100, OutputTokens: 20, CachedTokens: 25, CacheWriteTokens: 10},
			wantCached:     int64Ptr(25),
			wantCacheWrite: int64Ptr(10),
		},
		{
			name: "explicit_zero_cached_tokens_blocks_nested_fallback",
			raw: base(map[string]any{
				"cached_tokens":         float64(0),
				"prompt_tokens_details": map[string]any{"cached_tokens": float64(42)},
			}),
			wantSettlement: taskapi.Usage{InputTokens: 100, OutputTokens: 20},
			wantCached:     int64Ptr(0),
		},
		{
			name: "explicit_zero_cache_write_tokens_blocks_cache_creation_alias",
			raw: base(map[string]any{
				"cache_write_tokens":          float64(0),
				"cache_creation_input_tokens": float64(42),
			}),
			wantSettlement: taskapi.Usage{InputTokens: 100, OutputTokens: 20},
			wantCacheWrite: int64Ptr(0),
		},
		{
			name: "direct_cached_tokens_wins_over_cache_read_input_tokens",
			raw: base(map[string]any{
				"cached_tokens":           float64(20),
				"cache_read_input_tokens": float64(30),
			}),
			wantSettlement: taskapi.Usage{InputTokens: 100, OutputTokens: 20, CachedTokens: 20},
			wantCached:     int64Ptr(20),
		},
		{
			name: "explicit_zero_cached_tokens_wins_over_cache_read_input_tokens",
			raw: base(map[string]any{
				"cached_tokens":           float64(0),
				"cache_read_input_tokens": float64(30),
			}),
			wantSettlement: taskapi.Usage{InputTokens: 100, OutputTokens: 20},
			wantCached:     int64Ptr(0),
		},
		{
			name:           "only_cache_read_input_tokens_adds_to_cached_and_input",
			raw:            base(map[string]any{"cache_read_input_tokens": float64(30)}),
			wantSettlement: taskapi.Usage{InputTokens: 130, OutputTokens: 20, CachedTokens: 30},
			wantCached:     int64Ptr(30),
		},
		{
			name: "cache_read_input_tokens_wins_over_nested_fallback",
			raw: base(map[string]any{
				"cache_read_input_tokens": float64(30),
				"prompt_tokens_details":   map[string]any{"cached_tokens": float64(99)},
			}),
			wantSettlement: taskapi.Usage{InputTokens: 130, OutputTokens: 20, CachedTokens: 30},
			wantCached:     int64Ptr(30),
		},
		{
			name: "explicit_zero_cache_read_input_tokens_blocks_nested_fallback",
			raw: base(map[string]any{
				"cache_read_input_tokens": float64(0),
				"prompt_tokens_details":   map[string]any{"cached_tokens": float64(42)},
			}),
			wantSettlement: taskapi.Usage{InputTokens: 100, OutputTokens: 20},
			wantCached:     int64Ptr(0),
		},
		{
			name:           "only_cache_creation_input_tokens_adds_to_cache_write_and_input",
			raw:            base(map[string]any{"cache_creation_input_tokens": float64(12)}),
			wantSettlement: taskapi.Usage{InputTokens: 112, OutputTokens: 20, CacheWriteTokens: 12},
			wantCacheWrite: int64Ptr(12),
		},
		{
			name: "direct_cache_write_tokens_wins_over_cache_creation_alias",
			raw: base(map[string]any{
				"cache_write_tokens":          float64(7),
				"cache_creation_input_tokens": float64(12),
			}),
			wantSettlement: taskapi.Usage{InputTokens: 100, OutputTokens: 20, CacheWriteTokens: 7},
			wantCacheWrite: int64Ptr(7),
		},
		{
			name: "nested_prompt_tokens_details_fallback",
			raw: base(map[string]any{
				"prompt_tokens_details": map[string]any{"cached_tokens": float64(42)},
			}),
			wantSettlement: taskapi.Usage{InputTokens: 100, OutputTokens: 20, CachedTokens: 42},
			wantCached:     int64Ptr(42),
		},
		{
			name: "nested_input_tokens_details_fallback",
			raw: base(map[string]any{
				"input_tokens_details": map[string]any{"cached_tokens": float64(7)},
			}),
			wantSettlement: taskapi.Usage{InputTokens: 100, OutputTokens: 20, CachedTokens: 7},
			wantCached:     int64Ptr(7),
		},
		{
			name: "prompt_tokens_details_takes_precedence_over_input_tokens_details",
			raw: base(map[string]any{
				"prompt_tokens_details": map[string]any{"cached_tokens": float64(7)},
				"input_tokens_details":  map[string]any{"cached_tokens": float64(9)},
			}),
			wantSettlement: taskapi.Usage{InputTokens: 100, OutputTokens: 20, CachedTokens: 7},
			wantCached:     int64Ptr(7),
		},
		{
			name: "nested_explicit_zero_is_preserved",
			raw: base(map[string]any{
				"prompt_tokens_details": map[string]any{"cached_tokens": float64(0)},
			}),
			wantSettlement: taskapi.Usage{InputTokens: 100, OutputTokens: 20},
			wantCached:     int64Ptr(0),
		},
		{
			name:           "non_numeric_direct_key_falls_back_to_cache_read_alias",
			raw:            base(map[string]any{"cached_tokens": nil, "cache_read_input_tokens": float64(30)}),
			wantSettlement: taskapi.Usage{InputTokens: 130, OutputTokens: 20, CachedTokens: 30},
			wantCached:     int64Ptr(30),
		},
		{
			name:           "prompt_and_completion_token_aliases_still_read",
			raw:            map[string]any{"prompt_tokens": float64(80), "completion_tokens": float64(9)},
			wantSettlement: taskapi.Usage{InputTokens: 80, OutputTokens: 9},
		},
		{
			name:           "cache_without_input_output_still_uses_quoted_estimate",
			raw:            map[string]any{"cached_tokens": float64(5)},
			wantSettlement: taskapi.Usage{InputTokens: 3, OutputTokens: 64, CachedTokens: 5},
			wantCached:     int64Ptr(5),
		},
		{
			name:           "missing_usage_still_uses_quoted_estimate",
			raw:            nil,
			wantSettlement: taskapi.Usage{InputTokens: 3, OutputTokens: 64},
		},
	}
	request := usageTestRequest(t)
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			reading := providerUsage(tc.raw, request, "model-a")
			if reading.Settlement != tc.wantSettlement {
				t.Fatalf("settlement = %+v, want %+v", reading.Settlement, tc.wantSettlement)
			}
			requireUsagePointers(t, "reported", reading.Reported.CachedTokens, reading.Reported.CacheWriteTokens, tc.wantCached, tc.wantCacheWrite)
			if reading.Reported.InputTokens != reading.Settlement.InputTokens || reading.Reported.OutputTokens != reading.Settlement.OutputTokens {
				t.Fatalf("reported input/output = (%d, %d), want settlement (%d, %d)",
					reading.Reported.InputTokens, reading.Reported.OutputTokens,
					reading.Settlement.InputTokens, reading.Settlement.OutputTokens)
			}
		})
	}
}

// TestStoredModelStepResult_PreservesUsagePresence covers the durable Task
// result and its decoding back into the worker output for missing, explicit
// zero and positive cache counters (the two cache fields are independent).
func TestStoredModelStepResult_PreservesUsagePresence(t *testing.T) {
	cases := []struct {
		name       string
		cached     *int64
		cacheWrite *int64
		wantUsage  map[string]int64
	}{
		{
			name:      "both_missing_are_omitted",
			wantUsage: map[string]int64{"input_tokens": 15, "output_tokens": 7},
		},
		{
			name:      "cached_tokens_explicit_zero",
			cached:    int64Ptr(0),
			wantUsage: map[string]int64{"input_tokens": 15, "output_tokens": 7, "cached_tokens": 0},
		},
		{
			name:       "cache_write_tokens_explicit_zero",
			cacheWrite: int64Ptr(0),
			wantUsage:  map[string]int64{"input_tokens": 15, "output_tokens": 7, "cache_write_tokens": 0},
		},
		{
			name:       "both_cache_counters_explicit_zero",
			cached:     int64Ptr(0),
			cacheWrite: int64Ptr(0),
			wantUsage:  map[string]int64{"input_tokens": 15, "output_tokens": 7, "cached_tokens": 0, "cache_write_tokens": 0},
		},
		{
			name:       "positive_cache_counters",
			cached:     int64Ptr(9),
			cacheWrite: int64Ptr(4),
			wantUsage:  map[string]int64{"input_tokens": 15, "output_tokens": 7, "cached_tokens": 9, "cache_write_tokens": 4},
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			stored := storedModelStepResult{
				StepID: "ms_1", Text: "answer", StopReason: "stop",
				Usage: agentWorkerModelUsage{
					InputTokens: 15, OutputTokens: 7, CachedTokens: tc.cached, CacheWriteTokens: tc.cacheWrite,
				},
			}
			body, err := json.Marshal(stored)
			if err != nil {
				t.Fatalf("marshal stored result: %v", err)
			}
			if got := usageJSONMap(t, body); !reflect.DeepEqual(got, tc.wantUsage) {
				t.Fatalf("stored usage JSON = %v, want %v; body=%s", got, tc.wantUsage, body)
			}
			out, err := modelStepOutputFromTask(taskapi.TaskSnapshot{Result: body, Billing: taskapi.Billing{Charged: 3}}, "ms_1")
			if err != nil {
				t.Fatalf("modelStepOutputFromTask: %v", err)
			}
			if out.Usage.InputTokens != 15 || out.Usage.OutputTokens != 7 {
				t.Fatalf("decoded input/output = (%d, %d), want (15, 7)", out.Usage.InputTokens, out.Usage.OutputTokens)
			}
			requireUsagePointers(t, "decoded output", out.Usage.CachedTokens, out.Usage.CacheWriteTokens, tc.cached, tc.cacheWrite)

			resp, err := agentWorkerModelStepResponseFromOutput("ms_1", out)
			if err != nil {
				t.Fatalf("agentWorkerModelStepResponseFromOutput: %v", err)
			}
			respBody, err := json.Marshal(resp)
			if err != nil {
				t.Fatalf("marshal response: %v", err)
			}
			if got := usageJSONMap(t, respBody); !reflect.DeepEqual(got, tc.wantUsage) {
				t.Fatalf("response usage JSON = %v, want %v; body=%s", got, tc.wantUsage, respBody)
			}
			requireUsagePointers(t, "response usage", resp.Usage.CachedTokens, resp.Usage.CacheWriteTokens, tc.cached, tc.cacheWrite)
		})
	}
}

// TestStoredModelStepResult_UsageRoundTrip walks the whole Go path from the
// raw provider usage map through settlement, the durable Task result, the
// worker output and the model-step response JSON. It pins that direct and
// alias cache counters are not double counted and that wire presence matches
// what the provider actually reported.
func TestStoredModelStepResult_UsageRoundTrip(t *testing.T) {
	base := func(extra map[string]any) map[string]any {
		raw := map[string]any{"input_tokens": float64(100), "output_tokens": float64(20)}
		for key, value := range extra {
			raw[key] = value
		}
		return raw
	}
	cases := []struct {
		name           string
		raw            map[string]any
		wantSettlement taskapi.Usage
		wantUsage      map[string]int64
	}{
		{
			name:           "missing_cache_keys_omitted_on_wire",
			raw:            base(nil),
			wantSettlement: taskapi.Usage{InputTokens: 100, OutputTokens: 20},
			wantUsage:      map[string]int64{"input_tokens": 100, "output_tokens": 20},
		},
		{
			name:           "explicit_zero_cached_tokens_survives_wire",
			raw:            base(map[string]any{"cached_tokens": float64(0)}),
			wantSettlement: taskapi.Usage{InputTokens: 100, OutputTokens: 20},
			wantUsage:      map[string]int64{"input_tokens": 100, "output_tokens": 20, "cached_tokens": 0},
		},
		{
			name:           "explicit_zero_cache_write_tokens_survives_wire",
			raw:            base(map[string]any{"cache_write_tokens": float64(0)}),
			wantSettlement: taskapi.Usage{InputTokens: 100, OutputTokens: 20},
			wantUsage:      map[string]int64{"input_tokens": 100, "output_tokens": 20, "cache_write_tokens": 0},
		},
		{
			name:           "positive_cache_counters_survive_wire",
			raw:            base(map[string]any{"cached_tokens": float64(25), "cache_write_tokens": float64(10)}),
			wantSettlement: taskapi.Usage{InputTokens: 100, OutputTokens: 20, CachedTokens: 25, CacheWriteTokens: 10},
			wantUsage:      map[string]int64{"input_tokens": 100, "output_tokens": 20, "cached_tokens": 25, "cache_write_tokens": 10},
		},
		{
			name: "nested_fallback_reports_cached_tokens_without_double_counting",
			raw: base(map[string]any{
				"prompt_tokens_details": map[string]any{"cached_tokens": float64(42)},
			}),
			wantSettlement: taskapi.Usage{InputTokens: 100, OutputTokens: 20, CachedTokens: 42},
			wantUsage:      map[string]int64{"input_tokens": 100, "output_tokens": 20, "cached_tokens": 42},
		},
		{
			name: "cache_read_alias_only_adds_to_cached_and_input",
			raw: base(map[string]any{
				"cache_read_input_tokens": float64(30),
			}),
			wantSettlement: taskapi.Usage{InputTokens: 130, OutputTokens: 20, CachedTokens: 30},
			wantUsage:      map[string]int64{"input_tokens": 130, "output_tokens": 20, "cached_tokens": 30},
		},
		{
			name: "direct_and_alias_present_takes_direct_only",
			raw: base(map[string]any{
				"cached_tokens":           float64(20),
				"cache_read_input_tokens": float64(30),
			}),
			wantSettlement: taskapi.Usage{InputTokens: 100, OutputTokens: 20, CachedTokens: 20},
			wantUsage:      map[string]int64{"input_tokens": 100, "output_tokens": 20, "cached_tokens": 20},
		},
		{
			name: "cache_creation_alias_only_adds_to_cache_write_and_input",
			raw: base(map[string]any{
				"cache_creation_input_tokens": float64(12),
			}),
			wantSettlement: taskapi.Usage{InputTokens: 112, OutputTokens: 20, CacheWriteTokens: 12},
			wantUsage:      map[string]int64{"input_tokens": 112, "output_tokens": 20, "cache_write_tokens": 12},
		},
	}
	request := usageTestRequest(t)
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			reading := providerUsage(tc.raw, request, "model-a")
			if reading.Settlement != tc.wantSettlement {
				t.Fatalf("settlement = %+v, want %+v", reading.Settlement, tc.wantSettlement)
			}
			stored := storedModelStepResult{
				StepID: "ms_1", Text: "answer", StopReason: "stop", Usage: reading.Reported,
			}
			body, err := json.Marshal(stored)
			if err != nil {
				t.Fatalf("marshal stored result: %v", err)
			}
			if got := usageJSONMap(t, body); !reflect.DeepEqual(got, tc.wantUsage) {
				t.Fatalf("stored usage JSON = %v, want %v; body=%s", got, tc.wantUsage, body)
			}
			out, err := modelStepOutputFromTask(taskapi.TaskSnapshot{Result: body, Billing: taskapi.Billing{Charged: 9}}, "ms_1")
			if err != nil {
				t.Fatalf("modelStepOutputFromTask: %v", err)
			}
			requireUsagePointers(t, "decoded output", out.Usage.CachedTokens, out.Usage.CacheWriteTokens,
				reading.Reported.CachedTokens, reading.Reported.CacheWriteTokens)
			resp, err := agentWorkerModelStepResponseFromOutput("ms_1", out)
			if err != nil {
				t.Fatalf("agentWorkerModelStepResponseFromOutput: %v", err)
			}
			respBody, err := json.Marshal(resp)
			if err != nil {
				t.Fatalf("marshal response: %v", err)
			}
			if got := usageJSONMap(t, respBody); !reflect.DeepEqual(got, tc.wantUsage) {
				t.Fatalf("response usage JSON = %v, want %v; body=%s", got, tc.wantUsage, respBody)
			}
		})
	}

	// A durable result written before the cache counters were presence-aware
	// has no cache keys at all: it decodes to "not reported" (nil, omitted on
	// the wire) rather than inventing an explicit zero.
	legacy := taskapi.TaskSnapshot{
		Result:  json.RawMessage(`{"step_id":"ms_1","text":"answer","stop_reason":"stop","usage":{"input_tokens":3,"output_tokens":2}}`),
		Billing: taskapi.Billing{Charged: 5},
	}
	legacyOut, err := modelStepOutputFromTask(legacy, "ms_1")
	if err != nil {
		t.Fatalf("legacy modelStepOutputFromTask: %v", err)
	}
	requireUsagePointers(t, "legacy decoded output", legacyOut.Usage.CachedTokens, legacyOut.Usage.CacheWriteTokens, nil, nil)
	legacyResp, err := agentWorkerModelStepResponseFromOutput("ms_1", legacyOut)
	if err != nil {
		t.Fatalf("legacy agentWorkerModelStepResponseFromOutput: %v", err)
	}
	legacyBody, err := json.Marshal(legacyResp)
	if err != nil {
		t.Fatalf("marshal legacy response: %v", err)
	}
	if got, want := usageJSONMap(t, legacyBody), map[string]int64{"input_tokens": 3, "output_tokens": 2}; !reflect.DeepEqual(got, want) {
		t.Fatalf("legacy response usage JSON = %v, want %v", got, want)
	}
}
