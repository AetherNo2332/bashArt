package runops

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
)

func VideoSemanticValues(raw json.RawMessage) (json.RawMessage, error) {
	var spec map[string]any
	if err := json.Unmarshal(raw, &spec); err != nil {
		return nil, err
	}
	return json.Marshal(videoSemanticValues(spec))
}
func videoSemanticValues(spec map[string]any) map[string]any {
	if spec == nil {
		return nil
	}
	video, _ := spec["video"].(map[string]any)
	input := canvasruntime.VideoSemanticInput{Present: true, Wrapped: video != nil}
	var duration, audio map[string]any
	if video != nil {
		input.Ratios = canvasruntime.CanvasVideoStringValues(video["ratios"])
		input.Resolutions = canvasruntime.CanvasVideoStringValues(video["resolutions"])
		duration, _ = video["duration"].(map[string]any)
		audio, _ = video["generateAudio"].(map[string]any)
	} else {
		options, _ := spec["options"].(map[string]any)
		if options == nil {
			options = spec
		}
		size, _ := options["size"].(map[string]any)
		quality, _ := options["vquality"].(map[string]any)
		input.Ratios = canvasruntime.CanvasVideoStringValues(size["values"])
		input.Resolutions = canvasruntime.CanvasVideoStringValues(quality["values"])
		duration, _ = options["videoSeconds"].(map[string]any)
		audio, _ = options["videoGenerateAudio"].(map[string]any)
	}
	input.DurationValues = canvasruntime.CanvasVideoIntValues(duration["values"])
	if value, ok := canvasruntime.CanvasVideoNumber(duration["min"]); ok {
		input.Min = &value
	}
	if value, ok := canvasruntime.CanvasVideoNumber(duration["max"]); ok {
		input.Max = &value
	}
	if value, ok := canvasruntime.CanvasVideoNumber(duration["step"]); ok {
		input.Step = &value
	}
	input.Audio = canvasruntime.CanvasVideoBoolValues(audio["values"])
	input.AudioSupported, _ = audio["supported"].(bool)
	out := canvasruntime.ProjectVideoSemanticValues(input)
	values := map[string]any{}
	if len(out.Ratios) > 0 {
		values["aspectRatio"] = out.Ratios
	}
	if len(out.Resolutions) > 0 {
		values["vquality"] = out.Resolutions
	}
	if len(out.DurationValues) > 0 {
		values["seconds"] = out.DurationValues
	} else if out.Min != nil {
		seconds := map[string]any{"min": *out.Min}
		if out.Max != nil {
			seconds["max"] = *out.Max
		}
		if out.Step != nil {
			seconds["step"] = *out.Step
		}
		values["seconds"] = seconds
	}
	if out.Audio != nil {
		values["generateAudio"] = out.Audio
	}
	return values
}
