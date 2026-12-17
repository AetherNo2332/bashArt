package runner

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/agentcontext/api"
)

type fakeProvider struct {
	name        string
	requirement api.Requirement
	fragments   []api.Fragment
	err         error
	calls       int
	turns       []api.Turn
}

func (f *fakeProvider) Name() string                 { return f.name }
func (f *fakeProvider) Requirement() api.Requirement { return f.requirement }
func (f *fakeProvider) Fetch(_ context.Context, turn api.Turn) ([]api.Fragment, error) {
	f.calls++
	f.turns = append(f.turns, turn)
	return f.fragments, f.err
}

func frag(id, key string, tokens int) api.Fragment {
	return api.Fragment{ID: id, Key: key, Text: "text-" + id, Tokens: tokens}
}

func TestRunOrdersDedupesAndMerges(t *testing.T) {
	var order []string
	first := &fakeProvider{name: "p1", requirement: api.Required, fragments: []api.Fragment{frag("a", "k1", 3), frag("b", "k2", 4)}}
	second := &fakeProvider{name: "p2", requirement: api.Optional, fragments: []api.Fragment{frag("c", "k1", 5), frag("d", "k3", 6)}}
	// Wrap to observe order without changing the API.
	observed := []api.Provider{
		&observingProvider{inner: first, onCall: func() { order = append(order, "p1") }},
		&observingProvider{inner: second, onCall: func() { order = append(order, "p2") }},
	}
	r, err := New(Deps{Providers: observed, LimitTokens: 20})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	turn := api.Turn{RunID: "run_01", SessionID: "sess_01", OwnerUserID: "user_01",
		Scope:      api.ScopeRef{Type: "canvas", ID: "canvas_01"},
		Selections: []api.Selection{{ID: "sel_1", Kind: "node", Ref: "node_7"}}}
	result, err := r.Run(context.Background(), turn)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(result.Fragments) != 3 || result.Fragments[0].ID != "a" || result.Fragments[1].ID != "b" || result.Fragments[2].ID != "d" {
		t.Fatalf("fragments/order = %+v", result.Fragments)
	}
	if result.Used != 13 || result.Limit != 20 {
		t.Fatalf("used/limit = %d/%d", result.Used, result.Limit)
	}
	if result.Fragments[0].Provider != "p1" || result.Fragments[2].Provider != "p2" {
		t.Fatalf("fragment provider not attributed: %+v", result.Fragments)
	}
	if len(result.Omitted) != 1 || result.Omitted[0].Provider != "p2" || result.Omitted[0].Key != "k1" || result.Omitted[0].Reason != api.ReasonDuplicate {
		t.Fatalf("omitted = %+v", result.Omitted)
	}
	if len(order) != 2 || order[0] != "p1" || order[1] != "p2" {
		t.Fatalf("providers not run in declared order: %v", order)
	}
	if first.calls != 1 || second.calls != 1 {
		t.Fatalf("provider call counts: %d %d", first.calls, second.calls)
	}
	if len(first.turns) != 1 || first.turns[0].RunID != "run_01" || first.turns[0].Selections[0].Ref != "node_7" {
		t.Fatalf("turn snapshot not forwarded: %+v", first.turns)
	}
}

type observingProvider struct {
	inner  api.Provider
	onCall func()
}

func (o *observingProvider) Name() string                 { return o.inner.Name() }
func (o *observingProvider) Requirement() api.Requirement { return o.inner.Requirement() }
func (o *observingProvider) Fetch(ctx context.Context, turn api.Turn) ([]api.Fragment, error) {
	o.onCall()
	return o.inner.Fetch(ctx, turn)
}

func TestRequiredFailureStopsWithoutPartialAndSkipsLaterProviders(t *testing.T) {
	p1 := &fakeProvider{name: "p1", requirement: api.Required, fragments: []api.Fragment{frag("a", "k1", 3)}}
	cause := errors.New("backend exploded")
	p2 := &fakeProvider{name: "p2", requirement: api.Required, err: cause}
	p3 := &fakeProvider{name: "p3", requirement: api.Required, fragments: []api.Fragment{frag("c", "k3", 1)}}
	r, err := New(Deps{Providers: []api.Provider{p1, p2, p3}, LimitTokens: 10})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	result, err := r.Run(context.Background(), api.Turn{RunID: "run_01"})
	if err == nil {
		t.Fatal("required provider failure must stop the step")
	}
	if len(result.Fragments) != 0 || result.Used != 0 {
		t.Fatalf("partial result leaked: %+v", result)
	}
	if !errors.Is(err, api.ErrProviderFailed) || !errors.Is(err, cause) {
		t.Fatalf("failure chain incomplete: %v", err)
	}
	var pf *api.ProviderFailure
	if !errors.As(err, &pf) || pf.Provider != "p2" || pf.Index != 1 {
		t.Fatalf("provider failure identity: %+v", err)
	}
	if p3.calls != 0 {
		t.Fatalf("later provider must not run after a required failure")
	}
}

func TestRequiredMissingAndBudgetStop(t *testing.T) {
	t.Run("required returns no fragments", func(t *testing.T) {
		r, _ := New(Deps{Providers: []api.Provider{&fakeProvider{name: "empty", requirement: api.Required}}, LimitTokens: 10})
		result, err := r.Run(context.Background(), api.Turn{RunID: "run_01"})
		if !errors.Is(err, api.ErrRequiredMissing) || len(result.Fragments) != 0 {
			t.Fatalf("want ErrRequiredMissing and empty result, got %+v %v", result, err)
		}
	})
	t.Run("required fragment over budget", func(t *testing.T) {
		r, _ := New(Deps{Providers: []api.Provider{
			&fakeProvider{name: "big", requirement: api.Required, fragments: []api.Fragment{frag("a", "k1", 11)}},
		}, LimitTokens: 10})
		result, err := r.Run(context.Background(), api.Turn{RunID: "run_01"})
		if !errors.Is(err, api.ErrBudgetExceeded) || len(result.Fragments) != 0 || result.Used != 0 {
			t.Fatalf("want ErrBudgetExceeded and empty result, got %+v %v", result, err)
		}
	})
	t.Run("optional over budget is omitted, later required still fits", func(t *testing.T) {
		r, _ := New(Deps{Providers: []api.Provider{
			&fakeProvider{name: "big", requirement: api.Optional, fragments: []api.Fragment{frag("a", "k1", 11)}},
			&fakeProvider{name: "small", requirement: api.Required, fragments: []api.Fragment{frag("b", "k2", 2)}},
		}, LimitTokens: 10})
		result, err := r.Run(context.Background(), api.Turn{RunID: "run_01"})
		if err != nil {
			t.Fatalf("optional over budget must not fail: %v", err)
		}
		if len(result.Fragments) != 1 || result.Fragments[0].ID != "b" || result.Used != 2 {
			t.Fatalf("result = %+v", result)
		}
		if len(result.Omitted) != 1 || result.Omitted[0].Reason != api.ReasonOverBudget || result.Omitted[0].Key != "k1" {
			t.Fatalf("omitted = %+v", result.Omitted)
		}
	})
}

func TestOptionalErrorsAndInvalidFragmentsAreOmitted(t *testing.T) {
	bad := &fakeProvider{name: "bad", requirement: api.Optional, err: errors.New("read failed")}
	invalid := &fakeProvider{name: "invalid", requirement: api.Optional, fragments: []api.Fragment{{ID: "", Tokens: 1}}}
	good := &fakeProvider{name: "good", requirement: api.Required, fragments: []api.Fragment{frag("a", "k1", 2)}}
	r, err := New(Deps{Providers: []api.Provider{bad, invalid, good}, LimitTokens: 10})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	result, err := r.Run(context.Background(), api.Turn{RunID: "run_01"})
	if err != nil {
		t.Fatalf("optional failures must not fail the step: %v", err)
	}
	if len(result.Fragments) != 1 || result.Fragments[0].ID != "a" || result.Used != 2 {
		t.Fatalf("result = %+v", result)
	}
	if len(result.Omitted) != 2 || result.Omitted[0].Provider != "bad" || result.Omitted[1].Provider != "invalid" {
		t.Fatalf("omitted = %+v", result.Omitted)
	}
	for _, o := range result.Omitted {
		if o.Reason != api.ReasonOptionalError {
			t.Fatalf("unexpected reason: %+v", o)
		}
	}
}

func TestRestoredPreSeenSkipsPreviouslyDeliveredFragments(t *testing.T) {
	p := &fakeProvider{name: "p", requirement: api.Required, fragments: []api.Fragment{frag("a", "k1", 3), frag("b", "k2", 4)}}
	r, err := New(Deps{Providers: []api.Provider{p}, LimitTokens: 20, Seen: []string{"k1"}})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	result, err := r.Run(context.Background(), api.Turn{RunID: "run_01"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(result.Fragments) != 1 || result.Fragments[0].ID != "b" || result.Used != 4 {
		t.Fatalf("pre-seen key was not deduped: %+v", result)
	}
	if len(result.Omitted) != 1 || result.Omitted[0].Key != "k1" || result.Omitted[0].Reason != api.ReasonDuplicate {
		t.Fatalf("omitted = %+v", result.Omitted)
	}
}

func TestRunWithSeenDedupesPriorDeliveryWithoutRebuildingRunner(t *testing.T) {
	p := &fakeProvider{name: "p", requirement: api.Required, fragments: []api.Fragment{frag("a", "k1", 3), frag("b", "k2", 4)}}
	r, err := New(Deps{Providers: []api.Provider{p}, LimitTokens: 20})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	result, err := r.RunWithSeen(context.Background(), api.Turn{RunID: "run_01"}, []string{"k1"})
	if err != nil {
		t.Fatalf("RunWithSeen: %v", err)
	}
	if len(result.Fragments) != 1 || result.Fragments[0].ID != "b" || result.Used != 4 {
		t.Fatalf("prior-delivered key was not deduped: %+v", result)
	}
	if len(result.Omitted) != 1 || result.Omitted[0].Key != "k1" || result.Omitted[0].Reason != api.ReasonDuplicate {
		t.Fatalf("omitted = %+v", result.Omitted)
	}
	// The same immutable runner still starts from its frozen state on Run and
	// on a later RunWithSeen call: one call's extra keys never leak into another.
	again, err := r.Run(context.Background(), api.Turn{RunID: "run_01"})
	if err != nil || len(again.Fragments) != 2 || again.Used != 7 {
		t.Fatalf("runner state leaked after RunWithSeen: %+v %v", again, err)
	}
	if _, err := r.RunWithSeen(context.Background(), api.Turn{RunID: "run_01"}, []string{" "}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("empty extra seen key: %v", err)
	}
}

func TestNewValidation(t *testing.T) {
	valid := &fakeProvider{name: "p", requirement: api.Required}
	cases := []struct {
		name string
		deps Deps
	}{
		{"zero limit", Deps{Providers: []api.Provider{valid}, LimitTokens: 0}},
		{"nil provider", Deps{Providers: []api.Provider{nil}, LimitTokens: 10}},
		{"typed nil provider", Deps{Providers: []api.Provider{(*fakeProvider)(nil)}, LimitTokens: 10}},
		{"empty name", Deps{Providers: []api.Provider{&fakeProvider{name: " ", requirement: api.Required}}, LimitTokens: 10}},
		{"duplicate name", Deps{Providers: []api.Provider{
			&fakeProvider{name: "p", requirement: api.Required}, &fakeProvider{name: "p", requirement: api.Optional},
		}, LimitTokens: 10}},
		{"unknown requirement", Deps{Providers: []api.Provider{&fakeProvider{name: "p", requirement: api.Requirement(9)}}, LimitTokens: 10}},
		{"empty seen key", Deps{Providers: []api.Provider{valid}, LimitTokens: 10, Seen: []string{""}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := New(tc.deps); !errors.Is(err, api.ErrInvalid) {
				t.Fatalf("want ErrInvalid, got %v", err)
			}
		})
	}
}
