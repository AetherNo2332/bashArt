package policy

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/policysettings/api"
)

func newPolicy(t *testing.T) *Policy {
	t.Helper()
	p, err := New(Deps{})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return p
}

func TestValidateFeatureAvailability(t *testing.T) {
	p := newPolicy(t)
	valid := json.RawMessage(`{"welcomeEnabled":true,"imageWorkbenchEnabled":false}`)
	if err := p.ValidateFeatureAvailability(valid); err != nil {
		t.Fatalf("valid switches rejected: %v", err)
	}
	for _, raw := range []string{
		`{"welcomeEnabled":"yes"}`,
		`{"surprise":true}`,
		`["welcomeEnabled"]`,
		`"welcomeEnabled"`,
	} {
		if err := p.ValidateFeatureAvailability(json.RawMessage(raw)); !errors.Is(err, api.ErrInvalidValue) {
			t.Fatalf("%q: want ErrInvalidValue, got %v", raw, err)
		}
	}
}

func TestValidateDrawingEngine(t *testing.T) {
	p := newPolicy(t)
	for _, engine := range []string{EngineTldraw, EngineExcalidraw} {
		raw := json.RawMessage(`{"defaultEngine":"` + engine + `"}`)
		if err := p.ValidateDrawingEngine(raw); err != nil {
			t.Fatalf("engine %s rejected: %v", engine, err)
		}
	}
	for _, raw := range []string{
		`{"defaultEngine":"figma"}`,
		`{"defaultEngine":42}`,
		`{"defaultEngine":"excalidraw","tldrawLicenseKey":"leaked"}`,
	} {
		if err := p.ValidateDrawingEngine(json.RawMessage(raw)); !errors.Is(err, api.ErrInvalidValue) {
			t.Fatalf("%q: want ErrInvalidValue, got %v", raw, err)
		}
	}
}

func TestValidateInterception(t *testing.T) {
	p := newPolicy(t)
	valid := json.RawMessage(`{"enabled":true,"rules":[{"contains":"timeout","replace":"service busy"}]}`)
	if err := p.ValidateInterception(valid); err != nil {
		t.Fatalf("valid rule rejected: %v", err)
	}
	rules := make([]InterceptionRule, MaxInterceptionRules+1)
	for i := range rules {
		rules[i] = InterceptionRule{Contains: "x", Replace: "y"}
	}
	encoded, _ := json.Marshal(InterceptionSetting{Enabled: false, Rules: rules})
	if err := p.ValidateInterception(encoded); !errors.Is(err, api.ErrInvalidValue) {
		t.Fatalf("too many rules: want ErrInvalidValue, got %v", err)
	}
	bad := []string{
		`{"enabled":false,"rules":[{"contains":"","replace":"y"}]}`,
		`{"enabled":false,"rules":[{"contains":"x","replace":""}]}`,
		`{"enabled":false,"rules":[{"contains":"` + strings.Repeat("字", MaxInterceptionContainsRunes+1) + `","replace":"y"}]}`,
		`{"enabled":"yes"}`,
	}
	for _, raw := range bad {
		if err := p.ValidateInterception(json.RawMessage(raw)); !errors.Is(err, api.ErrInvalidValue) {
			t.Fatalf("%q: want ErrInvalidValue, got %v", raw, err)
		}
	}
}

func TestValidateRuntimePolicy(t *testing.T) {
	p := newPolicy(t)
	valid := json.RawMessage(`{
		"resource":{"uploadMB":10,"assetCount":5},
		"storage":{"ttlSeconds":3600},
		"task":{"concurrency":8},
		"request":{"ratePerMinute":60}
	}`)
	if err := p.ValidateRuntimePolicy(valid); err != nil {
		t.Fatalf("valid runtime policy rejected: %v", err)
	}
	bad := []string{
		`{"resource":{},"storage":{},"task":{},"request":null}`,
		`{"resource":{"uploadMB":-1},"storage":{},"task":{},"request":{}}`,
		`{"resource":{},"storage":{},"task":{},"request":{},"surprise":{}}`,
		`["resource"]`,
	}
	for _, raw := range bad {
		if err := p.ValidateRuntimePolicy(json.RawMessage(raw)); !errors.Is(err, api.ErrInvalidValue) {
			t.Fatalf("%q: want ErrInvalidValue, got %v", raw, err)
		}
	}
}

func TestDefaultsPassTheirOwnValidator(t *testing.T) {
	p := newPolicy(t)
	defaults := map[string]json.RawMessage{
		api.KeyFeatureAvailability:  p.DefaultFeatureAvailability(),
		api.KeyDrawingEngine:        p.DefaultDrawingEngine(),
		api.KeyResponseInterception: p.DefaultInterception(),
		api.KeyRuntimePolicy:        p.DefaultRuntimePolicy(),
	}
	validators := map[string]func(json.RawMessage) error{
		api.KeyFeatureAvailability:  p.ValidateFeatureAvailability,
		api.KeyDrawingEngine:        p.ValidateDrawingEngine,
		api.KeyResponseInterception: p.ValidateInterception,
		api.KeyRuntimePolicy:        p.ValidateRuntimePolicy,
	}
	for key, raw := range defaults {
		if err := validators[key](raw); err != nil {
			t.Fatalf("default %s rejected: %v", key, err)
		}
	}
	// The seeded availability baseline keeps the old deployment stance.
	feat, err := p.DecodeFeatureAvailability(p.DefaultFeatureAvailability())
	if err != nil {
		t.Fatalf("decode default: %v", err)
	}
	if feat.FrontendModelsEnabled || feat.ImageWorkbenchEnabled || feat.VideoWorkbenchEnabled {
		t.Fatalf("default workbench/model switches leaked open: %+v", feat)
	}
	if !feat.WelcomeEnabled {
		t.Fatal("welcome surface must default to open")
	}
	if string(defaults[api.KeyRuntimePolicy]) != `{"resource":{},"storage":{},"task":{},"request":{}}` {
		t.Fatalf("runtime policy default = %s, want four empty groups", defaults[api.KeyRuntimePolicy])
	}
	if view, err := p.DecodeRuntimePolicy(defaults[api.KeyRuntimePolicy]); err != nil || view.UpstreamRequestTimeoutSeconds != DefaultUpstreamRequestTimeoutSeconds {
		t.Fatalf("runtime policy default decodes to (%+v, %v), want the fail-closed default view", view, err)
	}
}

func TestProjectMapsPublicFeatures(t *testing.T) {
	p := newPolicy(t)
	feat := FeatureAvailability{WelcomeEnabled: true, EcommerceEnabled: true}
	public := p.Project(feat)
	if !public.WelcomeEnabled || !public.EcommerceEnabled {
		t.Fatalf("projection dropped a flag: %+v", public)
	}
	if public.EcommerceVideoEnabled {
		t.Fatal("projection carried a zero value as true")
	}
}

func TestApplyInterception_DisabledAndNoMatchLeaveRaw(t *testing.T) {
	disabled := InterceptionSetting{Enabled: false, Rules: []InterceptionRule{{Contains: "error", Replace: "busy"}}}
	if got := ApplyInterception(disabled, "upstream error 500"); got != "upstream error 500" {
		t.Fatalf("disabled switch must not rewrite: %q", got)
	}
	enabled := InterceptionSetting{Enabled: true, Rules: []InterceptionRule{
		{Contains: "TIMEOUT", Replace: "service busy, please retry"},
		{Contains: "error", Replace: "generic failure"},
	}}
	if got := ApplyInterception(enabled, "everything ok"); got != "everything ok" {
		t.Fatalf("no match: %q", got)
	}
	if got := ApplyInterception(enabled, ""); got != "" {
		t.Fatalf("empty text: %q", got)
	}
}

func TestApplyInterception_FirstMatchWinsCaseInsensitiveWholeReplacement(t *testing.T) {
	enabled := InterceptionSetting{Enabled: true, Rules: []InterceptionRule{
		{Contains: "TIMEOUT", Replace: "service busy, please retry"},
		{Contains: "error", Replace: "generic failure"},
	}}
	// First rule wins; match is case-insensitive on the raw text.
	if got := ApplyInterception(enabled, "upstream TIMEOUT while waiting"); got != "service busy, please retry" {
		t.Fatalf("first match case-insensitive: %q", got)
	}
	// Second rule matches when the first does not.
	if got := ApplyInterception(enabled, "upstream error: 400"); got != "generic failure" {
		t.Fatalf("second rule: %q", got)
	}
	// Whole replacement: the matched substring is not spliced back into the text.
	if got := ApplyInterception(enabled, "system error: detail"); got != "generic failure" {
		t.Fatalf("whole replacement: %q", got)
	}
}

func TestDecodeRuntimePolicy_ClampsAndDefaults(t *testing.T) {
	p := newPolicy(t)

	// Out-of-bound low value falls back to the minimum.
	view, err := p.DecodeRuntimePolicy(json.RawMessage(`{"request":{"upstream_request_timeout_seconds":2}}`))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if view.UpstreamRequestTimeoutSeconds != MinUpstreamRequestTimeoutSeconds {
		t.Fatalf("floored timeout = %d, want %d", view.UpstreamRequestTimeoutSeconds, MinUpstreamRequestTimeoutSeconds)
	}

	// Out-of-bound high value falls back to the maximum.
	view, err = p.DecodeRuntimePolicy(json.RawMessage(`{"request":{"upstream_request_timeout_seconds":99999}}`))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if view.UpstreamRequestTimeoutSeconds != MaxUpstreamRequestTimeoutSeconds {
		t.Fatalf("capped timeout = %d, want %d", view.UpstreamRequestTimeoutSeconds, MaxUpstreamRequestTimeoutSeconds)
	}

	// In-bound value translates to a duration.
	view, err = p.DecodeRuntimePolicy(json.RawMessage(`{"request":{"upstream_request_timeout_seconds":120}}`))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if view.UpstreamRequestTimeout() != 120*time.Second {
		t.Fatalf("duration = %s, want 120s", view.UpstreamRequestTimeout())
	}

	// Corrupt shape fails closed as ErrInvalidValue.
	if _, err := p.DecodeRuntimePolicy(json.RawMessage(`"yes"`)); !errors.Is(err, api.ErrInvalidValue) {
		t.Fatalf("corrupt = %v, want ErrInvalidValue", err)
	}
}
