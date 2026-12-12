package generation

// TextStreamingOptions exposes only the facts needed by the text publisher
// policy; the canonical request and arbitrary input maps remain private to Input.
type TextStreamingOptions struct {
	Present, Agent bool
	Mode           string
	Requested      *bool
	Supported      *bool
}

func (input *Input) TextStreamingOptions() TextStreamingOptions {
	if input == nil {
		return TextStreamingOptions{}
	}
	options := TextStreamingOptions{Present: true, Agent: input.AgentRequests != nil, Mode: input.Mode, Requested: input.TextOptions.Stream}
	if input.Config.CapabilityConfig != nil && input.Config.CapabilityConfig.Text != nil {
		options.Supported = input.Config.CapabilityConfig.Text.Streaming
	}
	return options
}

func (input *Input) SetTextStreaming(enabled bool) { input.StreamText = enabled }

func (input *Input) SetTextStreamCallbacks(output, reasoning func(string)) {
	input.OnTextDelta = output
	if reasoning != nil {
		input.OnReasoningDelta = reasoning
	}
}
