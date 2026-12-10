package runtime

import (
	"encoding/json"
	"testing"
)

func TestRecoveryTransitionPreservesCountersAndRestoresEscalation(t *testing.T) {
	state := RecoveryState{Output: RecoveryFacts{EmptyNudges: 2, EmptyEscalations: 1, ForceThinkingOff: true}}
	transition, err := PlanOutputRecovery(state, RecoveryRequest{Kind: RecoveryTruncatedStep})
	if err != nil {
		t.Fatal(err)
	}
	if !transition.ClearCalls || !transition.ClearActiveTask || transition.Next.Stop.TruncatedStepEscalated != 1 {
		t.Fatalf("retry transition = %#v", transition)
	}
	if !transition.Next.Output.BoostOutput || transition.Next.Output.EmptyNudges != 2 {
		t.Fatalf("lost prior recovery: %#v", transition.Next)
	}
	restored := AcceptRecoveredStep(transition.Next)
	if !restored.Output.ForceThinkingOff || restored.Output.BoostOutput || restored.Stop.EscalationRestore != nil {
		t.Fatalf("restore overwrote prior switches: %#v", restored)
	}
	if state.Output.BoostOutput || state.Stop.EscalationRestore != nil {
		t.Fatal("planning mutated input")
	}
}

func TestInvalidOutputCarriesLimitsWithoutResettingRecovery(t *testing.T) {
	state := RecoveryState{Output: RecoveryFacts{EmptyNudges: 1, BoostOutput: true}}
	transition, err := PlanOutputRecovery(state, RecoveryRequest{Kind: RecoveryInvalidOutput, Detail: "oversized", MaxOutputBytes: 128, Limits: CallLimits{ToolCallsPerStep: 3}})
	if err != nil {
		t.Fatal(err)
	}
	if transition.Context.MaxToolCalls != 3 || transition.Context.MaxOutputBytes != 128 || transition.Next.Output != state.Output {
		t.Fatalf("invalid-output transition = %#v", transition)
	}
	if _, err := PlanOutputRecovery(state, RecoveryRequest{Kind: "unknown"}); err == nil {
		t.Fatal("unknown recovery admitted")
	}
}

func TestFinishTransitionDoesNotChargeDuplicateOrInterjection(t *testing.T) {
	state := CompletionNudgeState{Fingerprint: "old", Attempt: 2, Total: 4}
	for _, request := range []FinishRequest{{AlreadyRequested: true}, {Facts: CompletionFacts{PendingInterjection: true}}} {
		result := PlanFinishRequest(state, request)
		if result.Next != state || result.Event != nil || !result.Receipt.CompletionBlocked {
			t.Fatalf("soft/duplicate finish consumed budget: %#v", result)
		}
	}
	result := PlanFinishRequest(state, FinishRequest{Facts: CompletionFacts{PendingImages: true}})
	if result.Next.Total != 5 || result.Receipt.Attempt != 1 || result.Event == nil {
		t.Fatalf("hard blocker not counted: %#v", result)
	}
}

func TestStepTimeoutRetainsCleanupAndFailureIdentity(t *testing.T) {
	transition := PlanStepTimeout("task-1", "timeout", "step_timeout")
	if !transition.ClearApproval || !transition.Decision.CleanupPending || transition.Decision.FailureTaskID != "task-1" || transition.Decision.FailureNudge != "" {
		t.Fatalf("timeout transition = %#v", transition)
	}
	var payload struct {
		TaskID string `json:"taskId"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(transition.Event.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.TaskID != "task-1" || payload.Reason != "step_timeout" {
		t.Fatalf("timeout event = %#v", payload)
	}
}
