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
