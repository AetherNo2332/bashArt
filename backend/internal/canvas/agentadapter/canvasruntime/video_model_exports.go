package canvasruntime

import (
	"yingce/backend/internal/generation"
)

type VideoModelOption struct {
	Name       string
	Constraint generation.OptionConstraint
	Default    any
}

func VideoCapabilityFromOptions(options []VideoModelOption, profile *generation.VideoCapabilityConfig) VideoNodeCapability {
	spec := generation.CapabilitySpec{Options: make(map[string]generation.OptionConstraint, len(options))}
	defaults := make(map[string]any, len(options))
	for _, option := range options {
		spec.Options[option.Name] = option.Constraint
		defaults[option.Name] = option.Default
	}
	return canvasVideoCapabilityFromSpec(spec, defaults, profile)
}

type VideoSemanticInput struct {
	Present        bool
	Wrapped        bool
	Ratios         []string
	Resolutions    []string
	DurationValues []int
	Min            *float64
	Max            *float64
	Step           *float64
	Audio          []bool
	AudioSupported bool
}
type VideoSemanticProjection struct {
	Present        bool
	Ratios         []string
	Resolutions    []string
	DurationValues []int
	Min            *float64
	Max            *float64
	Step           *float64
	Audio          []string
}

func ProjectVideoSemanticValues(input VideoSemanticInput) VideoSemanticProjection {
	out := VideoSemanticProjection{Present: input.Present, Ratios: CanvasVideoSemanticRatios(input.Ratios), Resolutions: dedupeStrings(input.Resolutions)}
	if len(input.DurationValues) > 0 {
		out.DurationValues = input.DurationValues
	} else if input.Min != nil {
		out.Min, out.Max, out.Step = input.Min, input.Max, input.Step
	}
	if input.AudioSupported {
		out.Audio = []string{"true", "false"}
	} else {
		for _, value := range input.Audio {
			if value {
				out.Audio = []string{"true", "false"}
				break
			}
		}
	}
	return out
}
