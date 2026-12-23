// Package contracttest runs the agent gateway contract against the wired
// module. It depends only on api/ plus a zero-IO in-memory account port, so a
// consumer proves two things at once: the contract is implementable without a
// database handle, and the documented construction rules hold.
//
// Run is generic so a consumer can pass its own constructor directly
// (contracttest.Run(t, agentgateway.New)) without naming api.Deps in its test
// file: ports declared in api/deps.go may only be referenced by assembly/,
// module.go and api/** (guard G3).
package contracttest

import (
	"context"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/agentgateway/api"
	"bashart/backend/foundation/identity"
)

// Deps is the capability's dependency statement, aliased so a consumer test
// never spells api.Deps.
type Deps = api.Deps

// Owner is the zero-IO account port: it answers with one principal and
// records the lookups a test asserts on.
type Owner struct {
	mu     sync.Mutex
	Calls  []string
	Result identity.Principal
	Err    error
}

// TaskPrincipal answers with the configured principal, or with the configured
// failure when the port is asked to fail.
func (o *Owner) TaskPrincipal(_ context.Context, userID string) (identity.Principal, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.Calls = append(o.Calls, userID)
	if o.Err != nil {
		return identity.Principal{}, o.Err
	}
	principal := o.Result
	if principal.UserID == "" {
		principal.UserID = userID
	}
	return principal, nil
}

// Lookups returns the recorded owner lookups.
func (o *Owner) Lookups() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]string(nil), o.Calls...)
}

// NewDeps returns a valid dependency statement plus the fake account port it
// is wired to. A consumer replaces the configuration it cares about and never
// has to name api.Deps directly (guard G3).
func NewDeps() (api.Deps, *Owner) {
	owner := &Owner{Result: identity.Principal{UserID: "alice", Status: "active"}}
	return api.Deps{
		Config: api.Config{
			NodeBaseURL:   "http://127.0.0.1:4310",
			PlatformToken: "platform-service-token",
			DelegationKey: []byte("delegation-signing-key-for-tests"),
			ApprovalKey:   []byte("approval-signing-key-for-tests"),
		},
		Now:           func() time.Time { return time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC) },
		OwnerIdentity: owner,
	}, owner
}

// Run drives the capability constructor over the contract's dependency
// statement: every missing or invalid dependency must fail closed, and a valid
// dependency statement must build the capability.
func Run[T any](t *testing.T, newModule func(api.Deps) (T, error)) {
	t.Helper()
	cases := []struct {
		name   string
		mutate func(*api.Deps)
	}{
		{"missing node base url", func(d *api.Deps) { d.Config.NodeBaseURL = "" }},
		{"relative node base url", func(d *api.Deps) { d.Config.NodeBaseURL = "127.0.0.1:4310" }},
		{"unsupported scheme", func(d *api.Deps) { d.Config.NodeBaseURL = "ftp://127.0.0.1:4310" }},
		{"base url without host", func(d *api.Deps) { d.Config.NodeBaseURL = "http:///worker" }},
		{"base url with userinfo", func(d *api.Deps) { d.Config.NodeBaseURL = "http://user:pass@127.0.0.1:4310" }},
		{"base url with query", func(d *api.Deps) { d.Config.NodeBaseURL = "http://127.0.0.1:4310?x=1" }},
		{"base url with fragment", func(d *api.Deps) { d.Config.NodeBaseURL = "http://127.0.0.1:4310#frag" }},
		{"missing platform token", func(d *api.Deps) { d.Config.PlatformToken = "   " }},
		{"missing delegation key", func(d *api.Deps) { d.Config.DelegationKey = nil }},
		{"empty delegation key", func(d *api.Deps) { d.Config.DelegationKey = []byte{} }},
		{"missing approval key", func(d *api.Deps) { d.Config.ApprovalKey = nil }},
		{"sub-second delegation ttl", func(d *api.Deps) { d.Config.DelegationTTL = time.Millisecond }},
		{"negative delegation ttl", func(d *api.Deps) { d.Config.DelegationTTL = -time.Second }},
		{"sub-second approval ttl", func(d *api.Deps) { d.Config.ApprovalTTL = time.Millisecond }},
		{"negative approval ttl", func(d *api.Deps) { d.Config.ApprovalTTL = -time.Second }},
		{"negative clock skew", func(d *api.Deps) { d.Config.ClockSkew = -time.Second }},
		{"missing owner identity", func(d *api.Deps) { d.OwnerIdentity = nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			deps, _ := NewDeps()
			tc.mutate(&deps)
			if _, err := newModule(deps); err == nil {
				t.Fatal("the constructor accepted invalid dependencies")
			}
		})
	}
	deps, _ := NewDeps()
	if _, err := newModule(deps); err != nil {
		t.Fatalf("valid deps rejected: %v", err)
	}
}
