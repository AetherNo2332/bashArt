// axis: policysettings.policy | root: Policy

// Package policy holds the composite policy value shapes: the feature
// availability switches, the drawing engine and the response-interception
// rules. It is a pure value package — no IO, no port, no cache — so the caller
// decides when a fresh read happens.
package policy

import (
	"encoding/json"
	"fmt"
	"strings"

	"bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/policysettings/policy/internal"
)

// Drawing engine enum values.
// tsdeclgen:vocab: drawingEngines
const (
	EngineTldraw     = "tldraw"
	EngineExcalidraw = "excalidraw"
)

// Response-interception rule bounds, carried over from the old code base so
// the admin surface cannot accept a rule set the runtime could never apply.
const (
	MaxInterceptionRules         = 100
	MaxInterceptionContainsRunes = 200
	MaxInterceptionReplaceRunes  = 500
)

// Deps is the policy composites' complete dependency statement: no store, no
// clock, no broadcast port. The rules are evaluated per call.
type Deps struct{}

// Policy owns the composite value shapes, their fail-closed validators and
// their seed defaults.
type Policy struct{}

// New freezes the (empty) dependency statement.
func New(_ Deps) (*Policy, error) { return &Policy{}, nil }

// FeatureAvailability is the set of user-facing surface switches. Every field
// is a boolean: a missing or malformed row fails closed at the typed reader.
type FeatureAvailability struct {
	WelcomeEnabled               bool `json:"welcomeEnabled"`
	ShortDramaEnabled            bool `json:"shortDramaEnabled"`
	TaskCenterEnabled            bool `json:"taskCenterEnabled"`
	CreditsEnabled               bool `json:"creditsEnabled"`
	CustomChannelsEnabled        bool `json:"customChannelsEnabled"`
	FrontendModelsEnabled        bool `json:"frontendModelsEnabled"`
	PluginCenterEnabled          bool `json:"pluginCenterEnabled"`
	SystemPluginsVisibleToUsers  bool `json:"systemPluginsVisibleToUsers"`
	InspirationSourcesVisible    bool `json:"inspirationSourcesVisible"`
	TimelineTranscriptionEnabled bool `json:"timelineTranscriptionEnabled"`
	ImageWorkbenchEnabled        bool `json:"imageWorkbenchEnabled"`
	VideoWorkbenchEnabled        bool `json:"videoWorkbenchEnabled"`
	EcommerceEnabled             bool `json:"ecommerceEnabled"`
	EcommerceVideoEnabled        bool `json:"ecommerceVideoEnabled"`
}

// PublicFeatures is the public-safe projection of FeatureAvailability: the
// availability booleans only, with no actor, no timestamp and no
// secret-bearing setting attached.
type PublicFeatures struct {
	WelcomeEnabled               bool `json:"welcomeEnabled"`
	ShortDramaEnabled            bool `json:"shortDramaEnabled"`
	TaskCenterEnabled            bool `json:"taskCenterEnabled"`
	CreditsEnabled               bool `json:"creditsEnabled"`
	CustomChannelsEnabled        bool `json:"customChannelsEnabled"`
	FrontendModelsEnabled        bool `json:"frontendModelsEnabled"`
	PluginCenterEnabled          bool `json:"pluginCenterEnabled"`
	SystemPluginsVisibleToUsers  bool `json:"systemPluginsVisibleToUsers"`
	InspirationSourcesVisible    bool `json:"inspirationSourcesVisible"`
	TimelineTranscriptionEnabled bool `json:"timelineTranscriptionEnabled"`
	ImageWorkbenchEnabled        bool `json:"imageWorkbenchEnabled"`
	VideoWorkbenchEnabled        bool `json:"videoWorkbenchEnabled"`
	EcommerceEnabled             bool `json:"ecommerceEnabled"`
	EcommerceVideoEnabled        bool `json:"ecommerceVideoEnabled"`
}

// DrawingEngine selects the default canvas editor engine. The editor is not
// landed yet, so the tldraw license key is out of this shape: when it arrives
// it reuses the foundation/credential codec plus a HasXxx projection rather
// than a plaintext field.
type DrawingEngine struct {
	DefaultEngine string `json:"defaultEngine"`
}

// InterceptionRule is one response-text replacement: a case-insensitive
// substring match and the user-facing replacement text.
type InterceptionRule struct {
	Contains string `json:"contains"`
	Replace  string `json:"replace"`
}

// InterceptionSetting gates response-text interception and its ordered rules.
type InterceptionSetting struct {
	Enabled bool               `json:"enabled"`
	Rules   []InterceptionRule `json:"rules"`
}

// DefaultFeatureAvailability seeds the surface switches. Frontend models and
// the two workbenches stay closed until an operator opens them; the rest keep
// the old deployment baseline.
func (p *Policy) DefaultFeatureAvailability() json.RawMessage {
	value := FeatureAvailability{
		WelcomeEnabled:               true,
		ShortDramaEnabled:            true,
		TaskCenterEnabled:            true,
		CreditsEnabled:               true,
		CustomChannelsEnabled:        true,
		FrontendModelsEnabled:        false,
		PluginCenterEnabled:          true,
		SystemPluginsVisibleToUsers:  true,
		InspirationSourcesVisible:    true,
		TimelineTranscriptionEnabled: true,
		ImageWorkbenchEnabled:        false,
		VideoWorkbenchEnabled:        false,
		EcommerceEnabled:             false,
		EcommerceVideoEnabled:        false,
	}
	return mustMarshal(value)
}

// DefaultDrawingEngine seeds the open-source editor as the default.
func (p *Policy) DefaultDrawingEngine() json.RawMessage {
	return mustMarshal(DrawingEngine{DefaultEngine: EngineExcalidraw})
}

// DefaultInterception seeds a disabled interception switch with an empty rule
// list.
func (p *Policy) DefaultInterception() json.RawMessage {
	return mustMarshal(InterceptionSetting{Enabled: false, Rules: []InterceptionRule{}})
}

// ValidateFeatureAvailability decodes and checks the switches: every field a
// boolean, no unknown field, no secret-bearing member.
func (p *Policy) ValidateFeatureAvailability(raw json.RawMessage) error {
	_, err := internal.DecodeStrict[FeatureAvailability](raw)
	return err
}

// ValidateDrawingEngine checks the engine enum.
func (p *Policy) ValidateDrawingEngine(raw json.RawMessage) error {
	value, err := internal.DecodeStrict[DrawingEngine](raw)
	if err != nil {
		return err
	}
	switch value.DefaultEngine {
	case EngineTldraw, EngineExcalidraw:
		return nil
	default:
		return fmt.Errorf("%w: defaultEngine must be %q or %q", api.ErrInvalidValue, EngineTldraw, EngineExcalidraw)
	}
}

// ValidateInterception checks the switch, the rule count and every rule's
// non-empty text within its rune bound.
func (p *Policy) ValidateInterception(raw json.RawMessage) error {
	value, err := internal.DecodeStrict[InterceptionSetting](raw)
	if err != nil {
		return err
	}
	if len(value.Rules) > MaxInterceptionRules {
		return fmt.Errorf("%w: at most %d interception rules", api.ErrInvalidValue, MaxInterceptionRules)
	}
	for index, rule := range value.Rules {
		contains := strings.TrimSpace(rule.Contains)
		replace := strings.TrimSpace(rule.Replace)
		if contains == "" {
			return fmt.Errorf("%w: rule %d match text is required", api.ErrInvalidValue, index+1)
		}
		if internal.RuneLength(contains) > MaxInterceptionContainsRunes {
			return fmt.Errorf("%w: rule %d match text exceeds %d runes", api.ErrInvalidValue, index+1, MaxInterceptionContainsRunes)
		}
		if replace == "" {
			return fmt.Errorf("%w: rule %d replacement text is required", api.ErrInvalidValue, index+1)
		}
		if internal.RuneLength(replace) > MaxInterceptionReplaceRunes {
			return fmt.Errorf("%w: rule %d replacement text exceeds %d runes", api.ErrInvalidValue, index+1, MaxInterceptionReplaceRunes)
		}
	}
	return nil
}

// DecodeFeatureAvailability parses one row into the typed switches. A missing
// row is reported by the caller; a corrupt row fails closed here.
func (p *Policy) DecodeFeatureAvailability(raw json.RawMessage) (FeatureAvailability, error) {
	return internal.DecodeStrict[FeatureAvailability](raw)
}

// DecodeDrawingEngine parses one row into the engine enum.
func (p *Policy) DecodeDrawingEngine(raw json.RawMessage) (DrawingEngine, error) {
	return internal.DecodeStrict[DrawingEngine](raw)
}

// DecodeInterception parses one row into the interception setting.
func (p *Policy) DecodeInterception(raw json.RawMessage) (InterceptionSetting, error) {
	return internal.DecodeStrict[InterceptionSetting](raw)
}

// Project maps the persisted switches onto the public-safe wire view.
func (p *Policy) Project(value FeatureAvailability) PublicFeatures {
	return PublicFeatures{
		WelcomeEnabled:               value.WelcomeEnabled,
		ShortDramaEnabled:            value.ShortDramaEnabled,
		TaskCenterEnabled:            value.TaskCenterEnabled,
		CreditsEnabled:               value.CreditsEnabled,
		CustomChannelsEnabled:        value.CustomChannelsEnabled,
		FrontendModelsEnabled:        value.FrontendModelsEnabled,
		PluginCenterEnabled:          value.PluginCenterEnabled,
		SystemPluginsVisibleToUsers:  value.SystemPluginsVisibleToUsers,
		InspirationSourcesVisible:    value.InspirationSourcesVisible,
		TimelineTranscriptionEnabled: value.TimelineTranscriptionEnabled,
		ImageWorkbenchEnabled:        value.ImageWorkbenchEnabled,
		VideoWorkbenchEnabled:        value.VideoWorkbenchEnabled,
		EcommerceEnabled:             value.EcommerceEnabled,
		EcommerceVideoEnabled:        value.EcommerceVideoEnabled,
	}
}

// mustMarshal encodes a seed default. The shapes are structs the package owns,
// so a marshal failure is an internal bug, not a caller error.
func mustMarshal(value any) json.RawMessage {
	encoded, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return encoded
}

// ApplyInterception runs the ordered replacement rules over one user-visible
// text. The switch disabled, an empty rule list, an empty text, or no match
// returns raw unchanged. Rules are evaluated in stored order; the first rule
// whose match text is a case-insensitive substring wins and its whole
// replacement text is returned (the matched substring is not spliced back).
// The pure function never touches an upstream body, a call log or an audit
// record: the caller applies it only to the user-visible projection.
func ApplyInterception(setting InterceptionSetting, raw string) string {
	if !setting.Enabled || len(setting.Rules) == 0 || raw == "" {
		return raw
	}
	haystack := strings.ToLower(raw)
	for _, rule := range setting.Rules {
		contains := strings.TrimSpace(rule.Contains)
		if contains == "" {
			continue
		}
		if strings.Contains(haystack, strings.ToLower(contains)) {
			return rule.Replace
		}
	}
	return raw
}
