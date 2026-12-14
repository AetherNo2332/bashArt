package toolapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func validCall() Call {
	return Call{
		Name:    "canvas.node.patch",
		Run:     RunRef{RunID: "run-1", LeaseID: "lease-1", Surface: "canvas"},
		Caller:  PrincipalView{UserID: "u1", Roles: []string{"user"}},
		Args:    json.RawMessage(`{"node_id":"n1"}`),
		IdemKey: "idem-1",
	}
}

func TestValidateCall_RequiresIdentityAndLease(t *testing.T) {
	if err := ValidateCall(validCall()); err != nil {
		t.Fatalf("valid call rejected: %v", err)
	}
	cases := []struct {
		name  string
		mut   func(*Call)
		match string
	}{
		{"no name", func(c *Call) { c.Name = "" }, "name is required"},
		{"no run", func(c *Call) { c.Run.RunID = "" }, "run_id"},
		{"no lease", func(c *Call) { c.Run.LeaseID = "" }, "lease_id"},
		{"no caller", func(c *Call) { c.Caller.UserID = "" }, "caller"},
		{"bad args", func(c *Call) { c.Args = json.RawMessage("{") }, "not json"},
		{"long name", func(c *Call) { c.Name = Name(strings.Repeat("x", 200)) }, "too long"},
	}
	for _, tc := range cases {
		call := validCall()
		tc.mut(&call)
		err := ValidateCall(call)
		if err == nil || !strings.Contains(err.Error(), tc.match) {
			t.Errorf("%s: err = %v", tc.name, err)
		}
	}
}

func TestWire_RoundTrip(t *testing.T) {
	var buf bytes.Buffer
	if err := EncodeRequest(&buf, Request{Tool: validCall()}); err != nil {
		t.Fatalf("encode: %v", err)
	}
	got, err := DecodeRequest(&buf)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Tool.Name != "canvas.node.patch" || got.Tool.IdemKey != "idem-1" {
		t.Fatalf("round trip lost data: %+v", got.Tool)
	}
}

func TestWire_RejectsUnknownFieldsAndTrailing(t *testing.T) {
	frame := `{"tool":{"name":"x.y.z","run":{"run_id":"r","lease_id":"l"},"caller":{"user_id":"u"},"surprise":1}}`
	if _, err := DecodeRequest(strings.NewReader(frame)); !errors.Is(err, ErrWire) {
		t.Fatalf("unknown field: %v", err)
	}
	trailing := `{"tool":{"name":"x.y.z","run":{"run_id":"r","lease_id":"l"},"caller":{"user_id":"u"}}}{"tool":{}}`
	if _, err := DecodeRequest(strings.NewReader(trailing)); !errors.Is(err, ErrWire) {
		t.Fatalf("trailing content: %v", err)
	}
}

func TestWire_BoundsFrameSize(t *testing.T) {
	huge := `{"tool":{"name":"x.y.z","run":{"run_id":"r","lease_id":"l"},"caller":{"user_id":"u"},"idem_key":"` + strings.Repeat("k", MaxWireBytes) + `"}}`
	if _, err := DecodeRequest(strings.NewReader(huge)); !errors.Is(err, ErrWire) {
		t.Fatalf("oversized frame accepted: %v", err)
	}
	var buf bytes.Buffer
	if err := EncodeResponse(&buf, Response{Result: &Result{Content: []Content{{Kind: "text", Text: strings.Repeat("z", MaxWireBytes)}}}}); !errors.Is(err, ErrWire) {
		t.Fatalf("oversized encode accepted: %v", err)
	}
}

func TestResponse_RequiresExactlyOneOfResultOrError(t *testing.T) {
	if err := EncodeResponse(io_Discard{}, Response{}); err == nil {
		t.Fatal("empty response accepted")
	}
	both := Response{Result: &Result{}, Error: &Error{Class: ErrDenied, Message: "no"}}
	if err := EncodeResponse(io_Discard{}, both); err == nil {
		t.Fatal("result+error accepted")
	}
	var buf bytes.Buffer
	if err := EncodeResponse(&buf, Response{Error: &Error{Class: ErrRateLimited, Message: "slow", Retryable: true}}); err != nil {
		t.Fatalf("error response: %v", err)
	}
	got, err := DecodeResponse(&buf)
	if err != nil || got.Error == nil || got.Error.Class != ErrRateLimited {
		t.Fatalf("decode: %+v, %v", got, err)
	}
	if got.Error.Error() == "" {
		t.Fatal("empty error string")
	}
}

type io_Discard struct{}

func (io_Discard) Write(p []byte) (int, error) { return len(p), nil }

func TestApprovalAndErrorClass_Strings(t *testing.T) {
	if ApprovalNone.String() != "none" || ApprovalAlways.String() != "always" || ApprovalByPolicy.String() != "by_policy" {
		t.Fatal("approval strings drifted")
	}
	if ErrDenied.String() != "denied" || ErrInternal.String() != "internal" || ErrInvalid.String() != "invalid" {
		t.Fatal("error class strings drifted")
	}
}

// fakeProvider proves the contract is implementable without any transport.
type fakeProvider struct{ specs []Spec }

func (f fakeProvider) Tools() []Spec { return f.specs }
func (f fakeProvider) Invoke(_ context.Context, call Call) (Result, error) {
	return Result{Content: []Content{{Kind: "text", Text: string(call.Name)}}}, nil
}

func TestProvider_IsImplementableFromPureTypes(t *testing.T) {
	var p Provider = fakeProvider{specs: []Spec{{Name: "clock.now", Version: 1}}}
	if len(p.Tools()) != 1 {
		t.Fatal("specs lost")
	}
	res, err := p.Invoke(context.Background(), validCall())
	if err != nil || len(res.Content) != 1 {
		t.Fatalf("invoke: %+v, %v", res, err)
	}
}
