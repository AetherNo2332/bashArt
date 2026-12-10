package bootstrap

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestStep16AgentStreamUsesCurrentDraftBudget(t *testing.T) {
	for _, tc := range []struct {
		name, delta, suffix string
	}{
		{name: "whole rune", delta: "好", suffix: "你"},
		{name: "remaining byte", delta: "ab好", suffix: "你a"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, run := piAgentTestLeasedFixture(t)
			snapshot, err := s.PiAgentSnapshot("user", run.ID, run.LeaseOwner)
			if err != nil {
				t.Fatal(err)
			}
			step, err := s.PiModelStep("user", run.ID, run.LeaseOwner, PiModelStepRequest{Canonical: piCanonicalRawForTest(t, piSnapshotCanonicalForTest(t, snapshot))})
			if err != nil {
				t.Fatal(err)
			}
			first := newCloudAgentStreamPublisher(s, "user", step.TaskID, "assistant_delta")
			defer first.Close()
			prefix := strings.Repeat("x", 31996)
			first.Publish(prefix) // Flush immediately; retain the first publisher.
			second := newCloudAgentStreamPublisher(s, "user", step.TaskID, "assistant_delta")
			second.Publish("你")
			second.Close()
			current, err := s.repo.CloudAgent("user", run.ID)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.repo.MutateCloudAgent("user", run.ID, current.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
				state, err := cloudAgentDecode(current)
				if err != nil {
					return err
				}
				state.ForceThinkingOff = true
				return cloudAgentSave(current, &state)
			}); err != nil {
				t.Fatal(err)
			}
			first.Publish(tc.delta)
			first.Close()
			current, err = s.repo.CloudAgent("user", run.ID)
			if err != nil {
				t.Fatal(err)
			}
			state, err := cloudAgentDecode(current)
			if err != nil {
				t.Fatal(err)
			}
			if state.ActiveTextDraft != prefix+tc.suffix || !utf8.ValidString(state.ActiveTextDraft) || len(state.ActiveTextDraft) > 32000 {
				t.Fatalf("draft did not respect durable UTF-8 byte budget: bytes=%d suffix=%q", len(state.ActiveTextDraft), strings.TrimPrefix(state.ActiveTextDraft, prefix))
			}
			if !state.ForceThinkingOff {
				t.Fatal("stream overwrote the scheduler checkpoint")
			}
		})
	}
}

func TestStep16StreamingRequiresReplayOnlyWhenUsed(t *testing.T) {
	disabled := false
	for _, input := range []generation.Input{
		{Mode: "image"},
		{Mode: "text", TextOptions: generation.TextOptions{Stream: &disabled}},
	} {
		s := &Host{}
		cleanup, err := s.ConfigureGenerationTextStreaming(context.Background(), "canvas_text", "user", &input)
		if err != nil || cleanup != nil || input.OnTextDelta != nil {
			t.Fatalf("inactive stream required replay: cleanup=%v err=%v", cleanup != nil, err)
		}
	}
	input := generation.Input{Mode: "text"}
	if _, err := (&Host{}).ConfigureGenerationTextStreaming(context.Background(), "canvas_text", "user", &input); err == nil {
		t.Fatal("active task stream accepted a missing replay owner")
	}
	input = generation.Input{Mode: "text", AgentRequests: &generation.AgentToolRequests{}}
	if _, err := (&Host{}).ConfigureGenerationTextStreaming(context.Background(), "canvas_text", "user", &input); err == nil {
		t.Fatal("active Agent stream accepted a missing transcript owner")
	}
	s, _, _, _ := creationTestService(t)
	s.TextReplayApplication = nil
	cleanup, err := s.ConfigureGenerationTextStreaming(context.Background(), "canvas_text", "user", &input)
	if err != nil {
		t.Fatal(err)
	}
	if cleanup == nil || input.OnTextDelta == nil || input.OnReasoningDelta == nil {
		t.Fatal("Agent stream did not install its durable transcript publishers")
	}
	cleanup()
}
