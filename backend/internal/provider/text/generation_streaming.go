package text

import (
	"context"
	"strings"

	"yingce/backend/internal/generation"
)

// GenerationStreamingPorts bind persistence only. Availability is scoped to
// the selected replay path; an inactive stream needs no persistence backend.
type GenerationStreamingPorts struct {
	ReplayAvailable bool
	AgentAvailable  bool
	Unavailable     error
	AppendTask      func(userID, taskID, delta string) error
	AppendAgent     func(userID, taskID, kind, delta string) error
	Warn            func(userID, taskID string, err error)
}

type GenerationStreamInput interface {
	TextStreamingOptions() generation.TextStreamingOptions
	SetTextStreaming(bool)
	SetTextStreamCallbacks(output, reasoning func(string))
}

func ConfigureGenerationStreaming(ctx context.Context, taskType, userID string, input GenerationStreamInput, ports GenerationStreamingPorts) (func(), error) {
	if input == nil {
		return nil, nil
	}
	options := input.TextStreamingOptions()
	if !options.Present || options.Mode != "text" || !strings.HasPrefix(taskType, "canvas_text") {
		return nil, nil
	}
	requested := options.Requested == nil || *options.Requested
	supported := options.Supported == nil || *options.Supported
	input.SetTextStreaming(requested && supported)
	if !requested || !supported {
		return nil, nil
	}
	agent := options.Agent
	if (agent && (!ports.AgentAvailable || ports.AppendAgent == nil)) || (!agent && (!ports.ReplayAvailable || ports.AppendTask == nil)) {
		if ports.Unavailable != nil {
			return nil, ports.Unavailable
		}
		return nil, generation.ErrExecutionUnavailable
	}
	metadata, _, _ := generation.ExecutionFromContext(ctx)
	publisher := func(kind string) *Publisher {
		return NewPublisher(PublisherOptions{Append: func(delta string) error {
			if agent {
				return ports.AppendAgent(userID, metadata.TaskID, kind, delta)
			}
			return ports.AppendTask(userID, metadata.TaskID, delta)
		}, Warn: func(err error) {
			if ports.Warn != nil {
				ports.Warn(userID, metadata.TaskID, err)
			}
		}})
	}
	output := publisher("assistant_delta")
	var reasoning *Publisher
	var onReasoning func(string)
	if agent {
		reasoning = publisher("reasoning_delta")
		onReasoning = reasoning.Publish
	}
	input.SetTextStreamCallbacks(output.Publish, onReasoning)
	return func() {
		if reasoning != nil {
			reasoning.Close()
		}
		output.Close()
	}, nil
}
