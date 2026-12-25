package internal

import (
	"fmt"
	"math"
	"strings"

	"bashart/backend/capability/protocol/api"
)

// Control values are the closed set of front-end control types a declaration
// may request. Adding a value is a contract change, not a per-protocol knob.
const (
	controlSelect      = "select"
	controlMultiselect = "multiselect"
	controlSwitch      = "switch"
	controlNumber      = "number"
	controlText        = "text"
)

// Kind values are the closed set of semantic meanings the front-end may use to
// derive labels and behavior without a key comparison table.
const (
	kindRatio           = "ratio"
	kindResolution      = "resolution"
	kindVoice           = "voice"
	kindQuality         = "quality"
	kindDuration        = "duration"
	kindReference       = "reference"
	kindCount           = "count"
	kindParameter       = "parameter"
	kindContextWindow   = "context_window"
	kindMaxOutputTokens = "max_output_tokens"
)

// capabilities is the protocol-level capability specification carried by a
// manifest document. It is the single source of truth for selector value
// domains and defaults; it never carries credentials, billing or polling
// leases, which stay in the trusted host.
type capabilities struct {
	Text  *capabilitySpec `json:"text,omitempty"`
	Image *capabilitySpec `json:"image,omitempty"`
	Video *capabilitySpec `json:"video,omitempty"`
	Audio *capabilitySpec `json:"audio,omitempty"`
}

// capabilitySpec is one generation category's selector specification. A
// protocol declares only the axes it actually serves. Every field is a
// fieldSpec so the front-end can derive a control from the declaration alone.
type capabilitySpec struct {
	Ratios          *fieldSpec            `json:"ratios,omitempty"`
	Resolutions     *fieldSpec            `json:"resolutions,omitempty"`
	Durations       *fieldSpec            `json:"durations,omitempty"`
	Voices          *fieldSpec            `json:"voices,omitempty"`
	Quality         *fieldSpec            `json:"quality,omitempty"`
	MaxOutputs      *fieldSpec            `json:"maxOutputs,omitempty"`
	ContextWindow   *fieldSpec            `json:"context_window,omitempty"`
	MaxOutputTokens *fieldSpec            `json:"max_output_tokens,omitempty"`
	References      map[string]*fieldSpec `json:"references,omitempty"`
	Parameters      map[string]*fieldSpec `json:"parameters,omitempty"`
}

// fieldSpec declares one selector: its control, semantic kind, value domain,
// numeric bounds, integer constraint and default. Default is validated against
// that domain so a malformed declaration fails closed at parse time.
type fieldSpec struct {
	Control  string   `json:"control"`
	Kind     string   `json:"kind"`
	Values   []string `json:"values,omitempty"`
	Default  any      `json:"default,omitempty"`
	Min      *float64 `json:"min,omitempty"`
	Max      *float64 `json:"max,omitempty"`
	Step     *float64 `json:"step,omitempty"`
	Integer  bool     `json:"integer,omitempty"`
	Required bool     `json:"required,omitempty"`
}

func validateCapabilities(caps *capabilities) error {
	if caps == nil {
		return nil
	}
	specs := []struct {
		category string
		spec     *capabilitySpec
	}{
		{"text", caps.Text}, {"image", caps.Image},
		{"video", caps.Video}, {"audio", caps.Audio},
	}
	for _, entry := range specs {
		if entry.spec == nil {
			continue
		}
		if err := validateCapabilitySpec(entry.category, entry.spec); err != nil {
			return err
		}
	}
	return nil
}

func validateCapabilitySpec(category string, spec *capabilitySpec) error {
	fields := []struct {
		name  string
		field *fieldSpec
	}{
		{"ratios", spec.Ratios}, {"resolutions", spec.Resolutions},
		{"durations", spec.Durations}, {"voices", spec.Voices},
		{"quality", spec.Quality}, {"maxOutputs", spec.MaxOutputs},
		{"context_window", spec.ContextWindow}, {"max_output_tokens", spec.MaxOutputTokens},
	}
	for _, field := range fields {
		if field.field == nil {
			continue
		}
		if err := validateFieldSpec(category+"."+field.name, field.field); err != nil {
			return err
		}
	}
	for name, field := range spec.References {
		if err := validateFieldSpec(category+".references."+name, field); err != nil {
			return err
		}
	}
	for name, field := range spec.Parameters {
		if err := validateFieldSpec(category+".parameters."+name, field); err != nil {
			return err
		}
	}
	return nil
}

func validateFieldSpec(path string, field *fieldSpec) error {
	if field == nil {
		return fmt.Errorf("%w: capabilities.%s is null", api.ErrInvalidManifest, path)
	}
	if !validControl(field.Control) {
		return fmt.Errorf("%w: capabilities.%s has unsupported control %q", api.ErrInvalidManifest, path, field.Control)
	}
	if !validKind(field.Kind) {
		return fmt.Errorf("%w: capabilities.%s has unsupported kind %q", api.ErrInvalidManifest, path, field.Kind)
	}
	if field.Integer && field.Control != controlNumber {
		return fmt.Errorf("%w: capabilities.%s declares integer on a non-number control", api.ErrInvalidManifest, path)
	}
	switch field.Control {
	case controlSelect, controlMultiselect:
		if len(field.Values) == 0 {
			return fmt.Errorf("%w: capabilities.%s requires values", api.ErrInvalidManifest, path)
		}
		allowed := make(map[string]bool, len(field.Values))
		for _, value := range field.Values {
			if strings.TrimSpace(value) == "" || allowed[value] {
				return fmt.Errorf("%w: capabilities.%s has empty or duplicate value", api.ErrInvalidManifest, path)
			}
			allowed[value] = true
		}
		if field.Default != nil {
			value, ok := field.Default.(string)
			if !ok || !allowed[value] {
				return fmt.Errorf("%w: capabilities.%s default %v is outside values", api.ErrInvalidManifest, path, field.Default)
			}
		}
	case controlNumber:
		if field.Min != nil && field.Max != nil && *field.Max < *field.Min {
			return fmt.Errorf("%w: capabilities.%s has max below min", api.ErrInvalidManifest, path)
		}
		if field.Step != nil && *field.Step <= 0 {
			return fmt.Errorf("%w: capabilities.%s has non-positive step", api.ErrInvalidManifest, path)
		}
		if field.Default != nil {
			value, ok := numericValue(field.Default)
			if !ok {
				return fmt.Errorf("%w: capabilities.%s default is not numeric", api.ErrInvalidManifest, path)
			}
			if field.Integer && value != math.Trunc(value) {
				return fmt.Errorf("%w: capabilities.%s default is not an integer", api.ErrInvalidManifest, path)
			}
			if field.Min != nil && value < *field.Min {
				return fmt.Errorf("%w: capabilities.%s default is below min", api.ErrInvalidManifest, path)
			}
			if field.Max != nil && value > *field.Max {
				return fmt.Errorf("%w: capabilities.%s default is above max", api.ErrInvalidManifest, path)
			}
		}
	case controlSwitch:
		if field.Default != nil {
			if _, ok := field.Default.(bool); !ok {
				return fmt.Errorf("%w: capabilities.%s default is not boolean", api.ErrInvalidManifest, path)
			}
		}
	case controlText:
		if field.Default != nil {
			if _, ok := field.Default.(string); !ok {
				return fmt.Errorf("%w: capabilities.%s default is not text", api.ErrInvalidManifest, path)
			}
		}
	}
	return nil
}

func validControl(value string) bool {
	switch value {
	case controlSelect, controlMultiselect, controlSwitch, controlNumber, controlText:
		return true
	}
	return false
}

func validKind(value string) bool {
	switch value {
	case kindRatio, kindResolution, kindVoice, kindQuality,
		kindDuration, kindReference, kindCount, kindParameter,
		kindContextWindow, kindMaxOutputTokens:
		return true
	}
	return false
}

func numericValue(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	default:
		return 0, false
	}
}
