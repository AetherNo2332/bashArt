package progress

import (
	"errors"
	"testing"

	"bashart/backend/modules/drama/api"
)

func TestValidateTransitionOnlyMovesForwardOneStep(t *testing.T) {
	if err := ValidateTransition(api.StageScript, api.StagePrompt); err != nil {
		t.Fatalf("script -> prompt must pass: %v", err)
	}
	if err := ValidateTransition(api.StagePrompt, api.StagePrompt); err != nil {
		t.Fatalf("no-op must pass: %v", err)
	}
	if err := ValidateTransition(api.StagePrompt, api.StageScript); !errors.Is(err, api.ErrInvalidTransition) {
		t.Fatalf("backward transition must fail closed, got %v", err)
	}
	if err := ValidateTransition(api.StageScript, api.StageVideo); !errors.Is(err, api.ErrInvalidTransition) {
		t.Fatalf("skipping confirm/video gate must fail, got %v", err)
	}
	if err := ValidateTransition("bogus", api.StagePrompt); !errors.Is(err, api.ErrInvalidTransition) {
		t.Fatalf("unknown stage must fail, got %v", err)
	}
}

func TestConfirmationScopeByMode(t *testing.T) {
	scope, required, err := ConfirmationScope(api.ModeSampleConfirm, 1)
	if err != nil || !required || scope != api.ScopeSample {
		t.Fatalf("sample episode needs sample confirmation: %q %v %v", scope, required, err)
	}
	if _, required, err := ConfirmationScope(api.ModeSampleConfirm, 2); err != nil || required {
		t.Fatalf("later episodes are gated by the sample, not own confirmation: %v %v", required, err)
	}
	if scope, required, err := ConfirmationScope(api.ModeEpisodeConfirm, 3); err != nil || !required || scope != api.ScopeEpisode {
		t.Fatalf("episode mode needs per-episode confirmation: %q %v %v", scope, required, err)
	}
	if _, required, err := ConfirmationScope(api.ModeAuto, 3); err != nil || required {
		t.Fatalf("auto mode needs no confirmation: %v %v", required, err)
	}
	if _, _, err := ConfirmationScope("wild", 1); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("unknown mode must fail, got %v", err)
	}
}

func TestVideoGateBindsConfirmationToFingerprint(t *testing.T) {
	if err := VideoGate(ConfirmCheck{Mode: api.ModeAuto, EpisodeIndex: 2}); err != nil {
		t.Fatalf("auto mode is always open: %v", err)
	}
	ok := ConfirmCheck{Mode: api.ModeEpisodeConfirm, EpisodeIndex: 2, CurrentFingerprint: "fp", HasConfirmation: true, ConfirmedFingerprint: "fp"}
	if err := VideoGate(ok); err != nil {
		t.Fatalf("matching confirmation must pass: %v", err)
	}
	missing := ok
	missing.HasConfirmation = false
	missing.ConfirmedFingerprint = ""
	if err := VideoGate(missing); !errors.Is(err, api.ErrConfirmationRequired) {
		t.Fatalf("missing confirmation must be required, got %v", err)
	}
	stale := ok
	stale.ConfirmedFingerprint = "old"
	if err := VideoGate(stale); !errors.Is(err, api.ErrConfirmationStale) {
		t.Fatalf("an old confirmation must not release a new prompt, got %v", err)
	}
	if err := VideoGate(ConfirmCheck{Mode: api.ModeSampleConfirm, EpisodeIndex: 2, SampleConfirmed: false}); !errors.Is(err, api.ErrConfirmationRequired) {
		t.Fatalf("unconfirmed sample must block later episodes, got %v", err)
	}
	if err := VideoGate(ConfirmCheck{Mode: api.ModeSampleConfirm, EpisodeIndex: 2, SampleConfirmed: true, SampleStale: true}); !errors.Is(err, api.ErrConfirmationStale) {
		t.Fatalf("a changed sample must block later episodes, got %v", err)
	}
	if err := VideoGate(ConfirmCheck{Mode: api.ModeSampleConfirm, EpisodeIndex: 2, SampleConfirmed: true}); err != nil {
		t.Fatalf("a confirmed sample releases later episodes: %v", err)
	}
}

func TestRestartStage(t *testing.T) {
	stage, err := RestartStage(api.StageVideo)
	if err != nil || stage != api.StageVideo {
		t.Fatalf("failed video resumes at video: %q %v", stage, err)
	}
	stage, err = RestartStage(api.StageDone)
	if err != nil || stage != api.StageScript {
		t.Fatalf("a done episode restart starts from script: %q %v", stage, err)
	}
	if _, err := RestartStage("bogus"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("unknown stage must be invalid, got %v", err)
	}
}
