package http

import (
	"context"
	"errors"
	"strings"
	"testing"

	"bashart/backend/capability/agent/api"
	"bashart/backend/capability/agent/api/dto"
	"bashart/backend/capability/agent/store"
)

type sendUnitDefs struct{}

func (sendUnitDefs) Resolve(context.Context, api.ResolveDefinitionRequest) (api.RunDefinition, error) {
	return api.RunDefinition{}, errors.New("not called")
}

type sendUnitScopes struct{}

func (sendUnitScopes) CheckScope(context.Context, dto.Caller, dto.ScopeRef) error {
	return errors.New("not called")
}

type sendUnitAuth struct{}

func (sendUnitAuth) Authorize(context.Context, dto.Caller, string, api.AuthTarget) error {
	return errors.New("not called")
}

func TestNewSendRequiresEveryDependency(t *testing.T) {
	base := SendDeps{Store: &store.S{}, Definitions: sendUnitDefs{}, Scopes: sendUnitScopes{}, Authorizer: sendUnitAuth{}}
	if _, err := NewSend(base); err != nil {
		t.Fatalf("complete dependency statement: %v", err)
	}
	for _, tc := range []struct {
		name string
		edit func(*SendDeps)
	}{
		{"store", func(d *SendDeps) { d.Store = nil }},
		{"definitions", func(d *SendDeps) { d.Definitions = nil }},
		{"scopes", func(d *SendDeps) { d.Scopes = nil }},
		{"authorizer", func(d *SendDeps) { d.Authorizer = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			deps := base
			tc.edit(&deps)
			if _, err := NewSend(deps); err == nil {
				t.Fatalf("missing %s must fail closed", tc.name)
			}
		})
	}
}

func TestSendRejectsMalformedRequestsBeforeAnyDependency(t *testing.T) {
	base := dto.SendRequest{
		Caller: dto.Caller{UserID: "alice"}, Scope: dto.ScopeRef{Type: "drama", ID: "w1"},
		IdempotencyKey: "key", Text: "hello",
		Selections: []dto.Selection{{ID: "s1", Kind: "node", Ref: "n1"}},
	}
	for _, tc := range []struct {
		name string
		edit func(*dto.SendRequest)
		want error
	}{
		{"missing caller", func(r *dto.SendRequest) { r.Caller.UserID = "" }, api.ErrDenied},
		{"missing key", func(r *dto.SendRequest) { r.IdempotencyKey = " " }, api.ErrInvalid},
		{"missing text", func(r *dto.SendRequest) { r.Text = "" }, api.ErrInvalid},
		{"bad selection", func(r *dto.SendRequest) { r.Selections[0].Ref = "" }, api.ErrInvalid},
		{"negative budget", func(r *dto.SendRequest) { r.BudgetMicrocredits = -1 }, api.ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := base
			tc.edit(&req)
			err := validateSend(req)
			if !errors.Is(err, tc.want) {
				t.Fatalf("%s: err=%v want %v", tc.name, err, tc.want)
			}
		})
	}
	a, err := sendFingerprint(base)
	if err != nil {
		t.Fatal(err)
	}
	b, err := sendFingerprint(base)
	if err != nil || a != b {
		t.Fatalf("fingerprint is not deterministic: %v", err)
	}
	changed := base
	changed.BudgetMicrocredits = 10
	c, err := sendFingerprint(changed)
	if err != nil || c == a {
		t.Fatalf("fingerprint did not change with the budget: %v", err)
	}
	changed = base
	changed.Caller.UserID = "bob"
	d, err := sendFingerprint(changed)
	if err != nil || d != a {
		t.Fatalf("owner is the key namespace, not part of the request body fingerprint: %v", err)
	}
}

func TestValidateSendErrorMessageIsClassifiedNotParsed(t *testing.T) {
	req := dto.SendRequest{Caller: dto.Caller{UserID: "alice"}, IdempotencyKey: "k"}
	err := validateSend(req)
	if err == nil || !errors.Is(err, api.ErrInvalid) || !strings.Contains(err.Error(), "text") {
		t.Fatalf("missing text error = %v", err)
	}
}
