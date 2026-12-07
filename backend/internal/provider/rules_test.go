package provider

import (
	"testing"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
)

func TestResolvePriceTierProviderModel(t *testing.T) {
	tiers := []model.ChannelModelPriceTier{
		{ID: "tier-1", Enabled: true, PriceConfigured: true, ProviderModelKey: "upstream-1"},
		{ID: "tier-off", Enabled: false, PriceConfigured: true, ProviderModelKey: "upstream-2"},
	}
	if got, err := ResolvePriceTierProviderModel("cfg-model", "tier-1", "", "", tiers); err != nil || got != "cfg-model" {
		t.Fatalf("resolved = %q, %v", got, err)
	}
	if _, err := ResolvePriceTierProviderModel("", "tier-off", "", "", tiers); err == nil {
		t.Fatal("disabled tier must fail closed")
	}
	if _, err := ResolvePriceTierProviderModel("", "", "a", "b", tiers); err == nil {
		t.Fatal("model key mismatch must fail closed")
	}
}

func TestSubmissionKeyStablePerAttempt(t *testing.T) {
	first := SubmissionKey("task-1", "attempt-1")
	if first == "" {
		t.Fatal("submission key must not be empty")
	}
	if again := SubmissionKey("task-1", "attempt-1"); again != first {
		t.Fatal("submission key must be stable for one attempt")
	}
	if other := SubmissionKey("task-1", "attempt-2"); other == first {
		t.Fatal("different attempts must not share a submission key")
	}
	if SubmissionKey("", "attempt-1") != "" {
		t.Fatal("empty task must not produce a submission key")
	}
}

func TestCancellationActionMapping(t *testing.T) {
	cases := map[generation.CancellationOutcome]CancellationAction{
		generation.CancellationConfirmed:          CancellationRefund,
		generation.CancellationFailed:             CancellationRefund,
		generation.CancellationSucceeded:          CancellationSettle,
		generation.CancellationPending:            CancellationWait,
		generation.CancellationOutcome("unknown"): CancellationWait,
	}
	for outcome, want := range cases {
		if got := CancellationActionFor(outcome); got != want {
			t.Fatalf("CancellationActionFor(%q) = %v, want %v", outcome, got, want)
		}
	}
}
