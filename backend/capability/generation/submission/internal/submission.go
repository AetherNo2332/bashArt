package internal

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"bashart/backend/capability/generation/api"
)

// Deps is the empty dependency statement.
type Deps struct{}

// T freezes submission profiles.
type T struct{}

// New builds the freeze rule.
func New(deps Deps) (*T, error) { return &T{}, nil }

// Freeze validates and deep-copies one submission.
func (t *T) Freeze(spec *api.CapabilitySpec, request api.SubmissionRequest, capabilityVersion int64) (api.FrozenSubmission, error) {
	if spec == nil {
		return api.FrozenSubmission{}, api.ErrCapabilityUnavailable
	}
	capability := strings.ToLower(strings.TrimSpace(request.Capability))
	if capability == "" {
		capability = strings.ToLower(strings.TrimSpace(spec.Capability))
	}
	if strings.ToLower(strings.TrimSpace(spec.Capability)) != capability || capability == "" {
		return api.FrozenSubmission{}, fmt.Errorf("%w: request=%q profile=%q", api.ErrCapabilityUnsupported, capability, spec.Capability)
	}
	if strings.TrimSpace(request.Model) == "" {
		return api.FrozenSubmission{}, fmt.Errorf("%w: model is required", api.ErrInvalidRequest)
	}
	if len(spec.Operations) == 0 {
		return api.FrozenSubmission{}, fmt.Errorf("%w: profile has no operation declaration", api.ErrCapabilityUnsupported)
	}
	operation := strings.TrimSpace(request.Operation)
	if operation == "" {
		operation = deriveOperation(capability, request.References)
	}
	if !contains(spec.Operations, operation) {
		return api.FrozenSubmission{}, fmt.Errorf("%w: operation %q", api.ErrOperationUnsupported, operation)
	}
	if err := validateReferences(spec, request.References); err != nil {
		return api.FrozenSubmission{}, err
	}
	if err := validateOptions(spec.Options, request.Options); err != nil {
		return api.FrozenSubmission{}, err
	}
	width, height, resolution, err := matchResolution(spec.Resolutions, request)
	if err != nil {
		return api.FrozenSubmission{}, err
	}
	version := capabilityVersion
	if version == 0 {
		version = int64(spec.Version)
	}
	if version < 0 {
		return api.FrozenSubmission{}, fmt.Errorf("%w: capability version cannot be negative", api.ErrInvalidRequest)
	}
	frozen := api.FrozenSubmission{
		Capability: capability, Model: strings.TrimSpace(request.Model), Operation: operation,
		Resolution: resolution, Width: width, Height: height, PixelCount: int64(width) * int64(height),
		References: append([]api.ReferenceInput(nil), request.References...),
		Options:    cloneMap(request.Options), Spec: cloneSpec(*spec), CapabilityVersion: version,
	}
	fingerprintValue := struct {
		Capability, Model, Operation, Resolution string
		Width, Height, Version                   int
		References                               []api.ReferenceInput
		Options                                  map[string]any
		Spec                                     api.CapabilitySpec
	}{frozen.Capability, frozen.Model, frozen.Operation, frozen.Resolution, frozen.Width, frozen.Height,
		int(frozen.CapabilityVersion), frozen.References, frozen.Options, frozen.Spec}
	encoded, err := json.Marshal(fingerprintValue)
	if err != nil {
		return api.FrozenSubmission{}, fmt.Errorf("%w: fingerprint: %v", api.ErrInvalidRequest, err)
	}
	sum := sha256.Sum256(encoded)
	frozen.Fingerprint = hex.EncodeToString(sum[:])
	return frozen, nil
}

func deriveOperation(capability string, refs []api.ReferenceInput) string {
	switch capability {
	case "text":
		return "text"
	case "image":
		for _, ref := range refs {
			if strings.ToLower(strings.TrimSpace(ref.Kind)) == "image" {
				return "image_to_image"
			}
		}
		return "text_to_image"
	case "audio":
		return "text_to_audio"
	case "video":
		hasFrame, hasAudio := false, false
		for _, ref := range refs {
			kind := strings.ToLower(strings.TrimSpace(ref.Kind))
			role := normalizeRole(ref.Role)
			switch kind {
			case "video":
				return "reference_to_video"
			case "image":
				if role != "first_frame" && role != "last_frame" {
					return "reference_to_video"
				}
				hasFrame = true
			case "audio":
				hasAudio = true
			}
		}
		if hasFrame {
			return "image_to_video"
		}
		if hasAudio {
			return "audio_to_video"
		}
		return "text_to_video"
	default:
		return ""
	}
}

func normalizeRole(role string) string {
	trimmed := strings.TrimSpace(role)
	switch strings.ToLower(trimmed) {
	case "first-frame", "first_frame":
		return "first_frame"
	case "last-frame", "last_frame":
		return "last_frame"
	default:
		return trimmed
	}
}

func validateReferences(spec *api.CapabilitySpec, refs []api.ReferenceInput) error {
	counts := map[string]int{}
	for _, ref := range refs {
		kind := strings.ToLower(strings.TrimSpace(ref.Kind))
		if kind != "image" && kind != "video" && kind != "audio" {
			return fmt.Errorf("%w: kind %q", api.ErrInvalidReferences, ref.Kind)
		}
		if strings.TrimSpace(ref.ID) == "" {
			return fmt.Errorf("%w: empty reference id", api.ErrInvalidReferences)
		}
		counts[kind]++
	}
	for kind, count := range counts {
		constraint, ok := spec.Inputs[kind]
		if !ok {
			return fmt.Errorf("%w: profile has no %s input declaration", api.ErrCapabilityUnsupported, kind)
		}
		if count < constraint.Min || (constraint.Max > 0 && count > constraint.Max) {
			return fmt.Errorf("%w: %s count %d outside [%d,%d]", api.ErrInvalidReferences, kind, count, constraint.Min, constraint.Max)
		}
	}
	for kind, constraint := range spec.Inputs {
		count := counts[kind]
		if count == 0 && constraint.Min > 0 {
			return fmt.Errorf("%w: %s requires at least %d", api.ErrInvalidReferences, kind, constraint.Min)
		}
	}
	return nil
}

func validateOptions(constraints map[string]api.OptionConstraint, options map[string]any) error {
	for key, value := range options {
		constraint, ok := constraints[key]
		if !ok {
			return fmt.Errorf("%w: unknown option %q", api.ErrCapabilityUnsupported, key)
		}
		if len(constraint.Values) > 0 {
			matched := false
			for _, candidate := range constraint.Values {
				if normalizedScalar(candidate) == normalizedScalar(value) {
					matched = true
					break
				}
			}
			if !matched {
				return fmt.Errorf("%w: option %q value %v is not declared", api.ErrInvalidRequest, key, value)
			}
			continue
		}
		number, ok := numeric(value)
		if !ok {
			return fmt.Errorf("%w: option %q must be numeric", api.ErrInvalidRequest, key)
		}
		if constraint.Min != nil && number < *constraint.Min {
			return fmt.Errorf("%w: option %q below minimum", api.ErrInvalidRequest, key)
		}
		if constraint.Max != nil && number > *constraint.Max {
			return fmt.Errorf("%w: option %q above maximum", api.ErrInvalidRequest, key)
		}
		if constraint.Step != nil && *constraint.Step > 0 && constraint.Min != nil {
			steps := (number - *constraint.Min) / *constraint.Step
			if math.Abs(steps-math.Round(steps)) > 1e-9 {
				return fmt.Errorf("%w: option %q is not on step", api.ErrInvalidRequest, key)
			}
		}
	}
	return nil
}

func matchResolution(presets []api.ResolutionPreset, request api.SubmissionRequest) (int, int, string, error) {
	name := strings.TrimSpace(request.Resolution)
	width, height := request.Width, request.Height
	if name == "" && width == 0 && height == 0 {
		return 0, 0, "", nil
	}
	if (width == 0) != (height == 0) {
		return 0, 0, "", fmt.Errorf("%w: width and height must be supplied together", api.ErrInvalidRequest)
	}
	if len(presets) == 0 {
		return 0, 0, "", fmt.Errorf("%w: profile declares no resolutions", api.ErrCapabilityUnsupported)
	}
	if name != "" {
		var selected *api.ResolutionPreset
		for i := range presets {
			if strings.EqualFold(strings.TrimSpace(presets[i].Name), name) {
				selected = &presets[i]
				break
			}
		}
		if selected == nil {
			return 0, 0, "", fmt.Errorf("%w: unknown resolution %q", api.ErrResolutionMismatch, name)
		}
		if width == 0 {
			return selected.Width, selected.Height, selected.Name, nil
		}
		if !withinTolerance(width, height, selected.Width, selected.Height) {
			return 0, 0, "", fmt.Errorf("%w: %dx%d drifts from %s", api.ErrResolutionMismatch, width, height, selected.Name)
		}
		return width, height, selected.Name, nil
	}
	for _, preset := range presets {
		if withinTolerance(width, height, preset.Width, preset.Height) {
			return width, height, preset.Name, nil
		}
	}
	return 0, 0, "", fmt.Errorf("%w: %dx%d matches no declared resolution", api.ErrResolutionMismatch, width, height)
}

func withinTolerance(width, height, presetWidth, presetHeight int) bool {
	if width <= 0 || height <= 0 || presetWidth <= 0 || presetHeight <= 0 {
		return false
	}
	dw := math.Abs(float64(width-presetWidth)) / float64(presetWidth)
	dh := math.Abs(float64(height-presetHeight)) / float64(presetHeight)
	da := math.Abs(float64(int64(width)*int64(height)-int64(presetWidth)*int64(presetHeight))) / float64(int64(presetWidth)*int64(presetHeight))
	return math.Max(dw, math.Max(dh, da)) <= 0.025+1e-12
}

func contains(values []string, want string) bool {
	for _, raw := range values {
		if strings.TrimSpace(raw) == want {
			return true
		}
	}
	return false
}

func normalizedScalar(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.ToLower(strings.TrimSpace(typed))
	case float64:
		return fmt.Sprintf("%g", typed)
	case float32:
		return fmt.Sprintf("%g", typed)
	case int:
		return fmt.Sprintf("%d", typed)
	case int64:
		return fmt.Sprintf("%d", typed)
	case bool:
		return fmt.Sprintf("%t", typed)
	default:
		encoded, _ := json.Marshal(value)
		return strings.ToLower(string(encoded))
	}
}

func numeric(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil
	default:
		return 0, false
	}
}

func cloneMap(input map[string]any) map[string]any {
	if input == nil {
		return nil
	}
	out := make(map[string]any, len(input))
	for k, v := range input {
		out[k] = cloneValue(v)
	}
	return out
}

func cloneValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for k, v := range typed {
			out[k] = cloneValue(v)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i := range typed {
			out[i] = cloneValue(typed[i])
		}
		return out
	default:
		return value
	}
}

func cloneSpec(spec api.CapabilitySpec) api.CapabilitySpec {
	out := spec
	out.Operations = append([]string(nil), spec.Operations...)
	out.Resolutions = append([]api.ResolutionPreset(nil), spec.Resolutions...)
	if spec.Inputs != nil {
		out.Inputs = make(map[string]api.InputConstraint, len(spec.Inputs))
		for k, v := range spec.Inputs {
			out.Inputs[k] = v
		}
	}
	if spec.Options != nil {
		out.Options = make(map[string]api.OptionConstraint, len(spec.Options))
		for k, v := range spec.Options {
			copy := v
			copy.Values = append([]any(nil), v.Values...)
			out.Options[k] = copy
		}
	}
	return out
}
