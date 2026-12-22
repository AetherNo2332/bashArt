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
	if view, err := p.DecodeRuntimePolicy(defaults[api.KeyRuntimePolicy]); err != nil || view != DefaultRuntimePolicyView() {
		t.Fatalf("runtime policy default decodes to (%+v, %v), want %+v", view, err, DefaultRuntimePolicyView())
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

func TestRuntimePolicy_TypedFieldsValidateAndClamp(t *testing.T) {
	p := newPolicy(t)

	// DefaultRuntimePolicyView matches the expected operational defaults.
	wantDefault := RuntimePolicyView{
		UpstreamRequestTimeoutSeconds: 300,
		RequestMaxErrorBodyKB:         64,
		TaskExecutionTimeoutSeconds:   300,
		TaskMaxConcurrency:            8,
		AgentMaxStepsPerTurn:          12,
		AgentMaxToolCallsPerStep:      8,
		AgentMaxQueuePerSession:       10,
		AgentMaxQueuePerUser:          20,
	}
	if got := DefaultRuntimePolicyView(); got != wantDefault {
		t.Fatalf("DefaultRuntimePolicyView() = %+v, want %+v", got, wantDefault)
	}

	// Valid in-bound payload passes validation and decodes all typed fields while
	// leaving unknown leaves (including storage leaves owned elsewhere) allowed.
	valid := json.RawMessage(`{
		"resource":{"uploadMB":10},
		"storage":{"custom_flag":true},
		"task":{
			"concurrency":4,
			"execution_timeout_seconds":600,
			"max_concurrency":32,
			"agent_max_steps_per_turn":24,
			"agent_max_tool_calls_per_step":16,
			"agent_max_queue_per_session":25,
			"agent_max_queue_per_user":50
		},
		"request":{
			"upstream_request_timeout_seconds":180,
			"max_error_body_kb":128
		}
	}`)
	if err := p.ValidateRuntimePolicy(valid); err != nil {
		t.Fatalf("valid typed runtime policy rejected: %v", err)
	}
	view, err := p.DecodeRuntimePolicy(valid)
	if err != nil {
		t.Fatalf("decode valid typed runtime policy: %v", err)
	}
	wantDecoded := RuntimePolicyView{
		UpstreamRequestTimeoutSeconds: 180,
		RequestMaxErrorBodyKB:         128,
		TaskExecutionTimeoutSeconds:   600,
		TaskMaxConcurrency:            32,
		AgentMaxStepsPerTurn:          24,
		AgentMaxToolCallsPerStep:      16,
		AgentMaxQueuePerSession:       25,
		AgentMaxQueuePerUser:          50,
	}
	if view != wantDecoded {
		t.Fatalf("decoded view = %+v, want %+v", view, wantDecoded)
	}
	if view.TaskExecutionTimeout() != 600*time.Second {
		t.Fatalf("TaskExecutionTimeout() = %s, want 600s", view.TaskExecutionTimeout())
	}

	// Low out-of-bound values clamp to minimums on decode and fail validation.
	low := json.RawMessage(`{
		"resource":{},
		"storage":{},
		"task":{
			"execution_timeout_seconds":0,
			"max_concurrency":0,
			"agent_max_steps_per_turn":0,
			"agent_max_tool_calls_per_step":0,
			"agent_max_queue_per_session":0,
			"agent_max_queue_per_user":0
		},
		"request":{
			"upstream_request_timeout_seconds":0,
			"max_error_body_kb":0
		}
	}`)
	gotLow, err := p.DecodeRuntimePolicy(low)
	if err != nil {
		t.Fatalf("decode low: %v", err)
	}
	wantMin := RuntimePolicyView{
		UpstreamRequestTimeoutSeconds: MinUpstreamRequestTimeoutSeconds,
		RequestMaxErrorBodyKB:         MinRequestMaxErrorBodyKB,
		TaskExecutionTimeoutSeconds:   MinTaskExecutionTimeoutSeconds,
		TaskMaxConcurrency:            MinTaskMaxConcurrency,
		AgentMaxStepsPerTurn:          MinAgentMaxStepsPerTurn,
		AgentMaxToolCallsPerStep:      MinAgentMaxToolCallsPerStep,
		AgentMaxQueuePerSession:       MinAgentMaxQueuePerSession,
		AgentMaxQueuePerUser:          MinAgentMaxQueuePerUser,
	}
	if gotLow != wantMin {
		t.Fatalf("low clamped view = %+v, want %+v", gotLow, wantMin)
	}
	if gotLow.TaskExecutionTimeout() != time.Duration(MinTaskExecutionTimeoutSeconds)*time.Second {
		t.Fatalf("low TaskExecutionTimeout() = %s", gotLow.TaskExecutionTimeout())
	}

	// High out-of-bound values (including overflow-sized float64) clamp to maximums.
	high := json.RawMessage(`{
		"resource":{},
		"storage":{},
		"task":{
			"execution_timeout_seconds":1e30,
			"max_concurrency":99999,
			"agent_max_steps_per_turn":999,
			"agent_max_tool_calls_per_step":999,
			"agent_max_queue_per_session":999,
			"agent_max_queue_per_user":999
		},
		"request":{
			"upstream_request_timeout_seconds":99999,
			"max_error_body_kb":99999
		}
	}`)
	gotHigh, err := p.DecodeRuntimePolicy(high)
	if err != nil {
		t.Fatalf("decode high: %v", err)
	}
	wantMax := RuntimePolicyView{
		UpstreamRequestTimeoutSeconds: MaxUpstreamRequestTimeoutSeconds,
		RequestMaxErrorBodyKB:         MaxRequestMaxErrorBodyKB,
		TaskExecutionTimeoutSeconds:   MaxTaskExecutionTimeoutSeconds,
		TaskMaxConcurrency:            MaxTaskMaxConcurrency,
		AgentMaxStepsPerTurn:          MaxAgentMaxStepsPerTurn,
		AgentMaxToolCallsPerStep:      MaxAgentMaxToolCallsPerStep,
		AgentMaxQueuePerSession:       MaxAgentMaxQueuePerSession,
		AgentMaxQueuePerUser:          MaxAgentMaxQueuePerUser,
	}
	if gotHigh != wantMax {
		t.Fatalf("high clamped view = %+v, want %+v", gotHigh, wantMax)
	}

	// Non-numeric, fractional, or out-of-range typed leaves fail validation.
	invalid := []string{
		`{"resource":{},"storage":{},"task":{},"request":{"upstream_request_timeout_seconds":9}}`,
		`{"resource":{},"storage":{},"task":{},"request":{"upstream_request_timeout_seconds":601}}`,
		`{"resource":{},"storage":{},"task":{},"request":{"max_error_body_kb":3}}`,
		`{"resource":{},"storage":{},"task":{},"request":{"max_error_body_kb":1025}}`,
		`{"resource":{},"storage":{},"task":{"execution_timeout_seconds":9},"request":{}}`,
		`{"resource":{},"storage":{},"task":{"execution_timeout_seconds":3601},"request":{}}`,
		`{"resource":{},"storage":{},"task":{"max_concurrency":0},"request":{}}`,
		`{"resource":{},"storage":{},"task":{"max_concurrency":1000},"request":{}}`,
		`{"resource":{},"storage":{},"task":{"agent_max_steps_per_turn":0},"request":{}}`,
		`{"resource":{},"storage":{},"task":{"agent_max_steps_per_turn":101},"request":{}}`,
		`{"resource":{},"storage":{},"task":{"agent_max_tool_calls_per_step":0},"request":{}}`,
		`{"resource":{},"storage":{},"task":{"agent_max_tool_calls_per_step":65},"request":{}}`,
		`{"resource":{},"storage":{},"task":{"agent_max_queue_per_session":0},"request":{}}`,
		`{"resource":{},"storage":{},"task":{"agent_max_queue_per_session":101},"request":{}}`,
		`{"resource":{},"storage":{},"task":{"agent_max_queue_per_user":0},"request":{}}`,
		`{"resource":{},"storage":{},"task":{"agent_max_queue_per_user":201},"request":{}}`,
		`{"resource":{},"storage":{},"task":{"max_concurrency":2.5},"request":{}}`,
		`{"resource":{},"storage":{},"task":{"max_concurrency":"8"},"request":{}}`,
		`{"resource":{},"storage":{},"task":{"max_concurrency":null},"request":{}}`,
		`{"resource":{},"storage":{},"task":{},"request":{"max_error_body_kb":true}}`,
	}
	for _, raw := range invalid {
		if err := p.ValidateRuntimePolicy(json.RawMessage(raw)); !errors.Is(err, api.ErrInvalidValue) {
			t.Fatalf("ValidateRuntimePolicy(%s) = %v, want ErrInvalidValue", raw, err)
		}
	}
}
