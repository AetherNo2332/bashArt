package text

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"yingce/backend/internal/generation"
)

func streamingBool(value bool) *bool { return &value }

func TestGenerationStreamingDefaultsAndAvailability(t *testing.T) {
	unavailable := errors.New("original replay identity")
	for _, test := range []struct {
		name      string
		mode      string
		taskType  string
		requested *bool
		supported *bool
		active    bool
	}{
		{name: "defaults", mode: "text", taskType: "canvas_text", active: true},
		{name: "prefix", mode: "text", taskType: "canvas_text_agent", active: true},
		{name: "request disabled", mode: "text", taskType: "canvas_text", requested: streamingBool(false)},
		{name: "unsupported", mode: "text", taskType: "canvas_text", supported: streamingBool(false)},
		{name: "explicit", mode: "text", taskType: "canvas_text", requested: streamingBool(true), supported: streamingBool(true), active: true},
		{name: "other mode", mode: "image", taskType: "canvas_text"},
		{name: "other task", mode: "text", taskType: "text"},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := generation.Input{Mode: test.mode, TextOptions: generation.TextOptions{Stream: test.requested}}
			if test.supported != nil {
				input.Config.CapabilityConfig = &generation.ModelCapabilityConfig{Text: &generation.TextCapabilityConfig{Streaming: test.supported}}
			}
			close, err := ConfigureGenerationStreaming(context.Background(), test.taskType, "u", &input, GenerationStreamingPorts{Unavailable: unavailable})
			if close != nil || (test.active && err != unavailable) || (!test.active && err != nil) || input.StreamText != test.active {
				t.Fatalf("active=%v close=%v err=%v", input.StreamText, close != nil, err)
			}
		})
	}
	if close, err := ConfigureGenerationStreaming(nil, "canvas_text", "u", nil, GenerationStreamingPorts{}); close != nil || err != nil {
		t.Fatalf("nil input = %v, %v", close != nil, err)
	}
	var input *generation.Input
	if close, err := ConfigureGenerationStreaming(nil, "canvas_text", "u", input, GenerationStreamingPorts{}); close != nil || err != nil {
		t.Fatalf("typed nil input = %v, %v", close != nil, err)
	}
}

func TestGenerationStreamingInactivePreservesInput(t *testing.T) {
	for _, taskType := range []string{"text", "canvas_image"} {
		input := generation.Input{Mode: "text", StreamText: true}
		close, err := ConfigureGenerationStreaming(nil, taskType, "u", &input, GenerationStreamingPorts{})
		if close != nil || err != nil || !input.StreamText {
			t.Fatalf("inactive input mutated for %s", taskType)
		}
	}
	for _, capability := range []*generation.ModelCapabilityConfig{nil, {}} {
		input := generation.Input{Mode: "text", Config: generation.Config{CapabilityConfig: capability}}
		cause := errors.New("replay unavailable")
		_, err := ConfigureGenerationStreaming(nil, "canvas_text", "u", &input, GenerationStreamingPorts{Unavailable: cause})
		if !input.StreamText || err != cause || input.OnTextDelta != nil {
			t.Fatalf("nil capability default/error changed: %+v, %v", capability, err)
		}
	}
}

func TestGenerationStreamingAgentCloseOrderAndCallbacks(t *testing.T) {
	ctx := generation.WithExecutionMetadata(context.Background(), generation.ExecutionMetadata{TaskID: "task"})
	var order []string
	input := generation.Input{Mode: "text", AgentRequests: &generation.AgentToolRequests{}}
	close, err := ConfigureGenerationStreaming(ctx, "canvas_text", "user", &input, GenerationStreamingPorts{
		AgentAvailable: true,
		AppendAgent: func(user, task, kind, delta string) error {
			if user != "user" || task != "task" {
				t.Fatalf("publisher binding = %s/%s", user, task)
			}
			order = append(order, kind+":"+delta)
			return nil
		},
	})
	if err != nil || close == nil || input.OnReasoningDelta == nil || input.OnTextDelta == nil {
		t.Fatalf("missing callbacks: %v", err)
	}
	input.OnTextDelta("output")
	input.OnReasoningDelta("reasoning")
	close()
	close()
	input.OnTextDelta("after close")
	if !reflect.DeepEqual(order, []string{"reasoning_delta:reasoning", "assistant_delta:output"}) {
		t.Fatalf("close order/replay = %v", order)
	}
}

func TestGenerationStreamingReplayPreservesReasoningAndWarns(t *testing.T) {
	cause := errors.New("append failed")
	warnings, appends, oldReasoning := 0, 0, 0
	input := generation.Input{Mode: "text", OnReasoningDelta: func(string) { oldReasoning++ }}
	close, err := ConfigureGenerationStreaming(context.Background(), "canvas_text", "user", &input, GenerationStreamingPorts{
		ReplayAvailable: true,
		AppendTask: func(user, task, delta string) error {
			appends++
			if user != "user" || task != "" || delta != "output" {
				t.Fatalf("replay binding = %s/%s/%s", user, task, delta)
			}
			return cause
		},
		Warn: func(user, task string, err error) {
			warnings++
			if err != cause {
				t.Fatalf("append cause lost: %v", err)
			}
		},
	})
	if err != nil || close == nil {
		t.Fatalf("replay configuration = %v", err)
	}
	input.OnReasoningDelta("keep old callback")
	input.OnTextDelta("output")
	close()
	if warnings != 1 || appends != 1 || oldReasoning != 1 {
		t.Fatalf("warn/append/reasoning = %d/%d/%d", warnings, appends, oldReasoning)
	}
}
