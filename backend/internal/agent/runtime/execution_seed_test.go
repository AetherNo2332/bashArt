package runtime

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
)

func TestExecutionSeedOwnsDisclosureAndKeepsActualEnvelope(t *testing.T) {
	input := json.RawMessage(`{"agentEngine":"pi","config":{"model":" model ","channelId":" c "},"agentRequests":{"canonical":{"systemPrompt":"policy+plan","messages":[{"role":"user","content":"hello"}],"tools":[{"function":{"name":"category"}}],"opaque":{"large":9007199254740993}}}}`)
	seed, err := PlanExecutionSeed(input, 7, ExecutionSeedPorts{
		StripSystem:   func(string) string { return "policy" },
		StripMessages: func(raw json.RawMessage) (json.RawMessage, error) { return raw, nil },
		EligibleTools: func() (json.RawMessage, error) {
			return json.RawMessage(`[{"function":{"name":"complete-catalog"}}]`), nil
		},
		ToolNames: func(json.RawMessage) ([]string, error) { return []string{"category"}, nil },
		Category:  func(name string) bool { return name == "category" },
	})
	if err != nil {
		t.Fatal(err)
	}
	if seed.Engine != "pi" || seed.Model != "model" || seed.ChannelID != "c" || seed.DisclosureVersion != 7 || len(seed.AdvertisedNames) != 1 {
		t.Fatalf("seed = %+v", seed)
	}
	var canonical, actual map[string]json.RawMessage
	if err := json.Unmarshal(seed.Canonical, &canonical); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(seed.ActualCanonical, &actual); err != nil {
		t.Fatal(err)
	}
	if string(canonical["opaque"]) != `{"large":9007199254740993}` || string(canonical["tools"]) == string(actual["tools"]) || string(actual["systemPrompt"]) != `"policy+plan"` {
		t.Fatal("actual envelope or opaque canonical data changed")
	}
	plan := PlanExecutionFirstStep(ExecutionFirstStepFacts{TaskID: "root", WindowTokens: 123, WindowConfigured: false, EstimatedTokens: 42}, []string{"skill"})
	if plan.Step != 1 || plan.ActiveTaskID != "root" || plan.LastTaskID != "root" || plan.WindowTokens != 0 || plan.WindowKnown || len(plan.SkillsEvent) == 0 {
		t.Fatalf("first step = %+v", plan)
	}
	if _, err := PlanExecutionSeed(input, 1, ExecutionSeedPorts{}); !errors.Is(err, ErrSeedPort) {
		t.Fatalf("missing port = %v", err)
	}
}

func TestHoldingIdentityAndAdmissionClassificationKeepWrappedCauses(t *testing.T) {
	missing := errors.New("missing row")
	err := RequireHoldingTask("run", "task", HoldingTaskPorts{Read: func(string) (HoldingTaskIdentity, error) {
		return HoldingTaskIdentity{}, fmt.Errorf("read: %w", missing)
	}, Missing: func(err error) bool { return errors.Is(err, missing) }})
	if !errors.Is(err, ErrHoldingMissing) || !errors.Is(err, missing) {
		t.Fatalf("holding error chain = %v", err)
	}
	err = RequireHoldingTask("run", "task", HoldingTaskPorts{Read: func(string) (HoldingTaskIdentity, error) {
		return HoldingTaskIdentity{ID: "other", Operation: HoldingOperation}, nil
	}, Missing: func(error) bool { return false }})
	if !errors.Is(err, ErrHoldingIdentity) {
		t.Fatalf("identity error = %v", err)
	}
	credits := errors.New("credits")
	message := FirstStepAdmissionMessage(fmt.Errorf("admit: %w", credits), AdmissionCauses{InsufficientCredits: credits}, func(error) string { t.Fatal("mapped error fell through"); return "" })
	if message != "积分不足，请先使用兑换码充值" {
		t.Fatalf("message = %q", message)
	}
}
