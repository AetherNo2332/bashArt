package assembly

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"bashart/backend/capability/agentgateway"
	agentcontextapi "bashart/backend/foundation/turncontext"
	dramaapi "bashart/backend/modules/drama/api"
	dramaagent "bashart/backend/modules/drama/surface/agent"
)

type agentWorkerTestContextProvider struct {
	name        string
	requirement agentcontextapi.Requirement
	mu          sync.Mutex
	turns       []agentcontextapi.Turn
	calls       int
	fetch       func(ctx context.Context, turn agentcontextapi.Turn) ([]agentcontextapi.Fragment, error)
}

func (p *agentWorkerTestContextProvider) Name() string { return p.name }
func (p *agentWorkerTestContextProvider) Requirement() agentcontextapi.Requirement {
	return p.requirement
}
func (p *agentWorkerTestContextProvider) Fetch(ctx context.Context, turn agentcontextapi.Turn) ([]agentcontextapi.Fragment, error) {
	p.mu.Lock()
	p.calls++
	p.turns = append(p.turns, turn)
	fn := p.fetch
	p.mu.Unlock()
	if fn != nil {
		return fn(ctx, turn)
	}
	return nil, nil
}
func (p *agentWorkerTestContextProvider) snapshot() (int, []agentcontextapi.Turn) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls, append([]agentcontextapi.Turn(nil), p.turns...)
}

type agentWorkerContextWire struct {
	Providers []struct {
		Name        string          `json:"name"`
		Requirement string          `json:"requirement"`
		Fragments   json.RawMessage `json:"fragments"`
		Error       json.RawMessage `json:"error"`
	} `json:"providers"`
}

type agentWorkerContextFragmentWire struct {
	ID       string `json:"id"`
	Key      string `json:"key"`
	Provider string `json:"provider"`
	Title    string `json:"title"`
	Text     string `json:"text"`
	Tokens   int    `json:"tokens"`
}

func agentWorkerContextBody(owner, scopeType, scopeID string, selections []map[string]any) map[string]any {
	body := map[string]any{
		"owner_user_id": owner,
		"scope":         map[string]any{"type": scopeType, "id": scopeID},
	}
	if selections != nil {
		body["selections"] = selections
	}
	return body
}

func (e *agentWorkerTestEnv) contextFetch(owner string, body any) *agentWorkerContextWire {
	e.t.Helper()
	rec := e.do(agentgateway.PlatformBasePath+"/context/fetch", e.headers(owner), body)
	if rec.Code != http.StatusOK {
		e.t.Fatalf("context fetch status=%d body=%s", rec.Code, rec.Body.String())
	}
	assertNoAgentWorkerSecrets(e.t, rec.Body.String())
	var wire agentWorkerContextWire
	if err := json.Unmarshal(rec.Body.Bytes(), &wire); err != nil {
		e.t.Fatalf("decode context fetch %q: %v", rec.Body.String(), err)
	}
	return &wire
}

func (w *agentWorkerContextWire) fragmentsFor(t *testing.T, index int) []agentWorkerContextFragmentWire {
	t.Helper()
	if string(w.Providers[index].Fragments) == "" || string(w.Providers[index].Fragments) == "null" {
		t.Fatalf("provider[%d] fragments is %s, want array", index, w.Providers[index].Fragments)
	}
	var fragments []agentWorkerContextFragmentWire
	if err := json.Unmarshal(w.Providers[index].Fragments, &fragments); err != nil {
		t.Fatalf("decode fragments: %v", err)
	}
	return fragments
}

func (w *agentWorkerContextWire) errorCodeFor(t *testing.T, index int) (string, string) {
	t.Helper()
	if string(w.Providers[index].Error) == "null" || string(w.Providers[index].Error) == "" {
		t.Fatalf("provider[%d] error is %s, want object", index, w.Providers[index].Error)
	}
	var view struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(w.Providers[index].Error, &view); err != nil {
		t.Fatalf("decode provider error: %v", err)
	}
	return view.Code, view.Message
}

func TestAgentWorkerContextFetch_PassesThroughProvidersWithoutRunnerRules(t *testing.T) {
	critique := &agentWorkerTestContextProvider{
		name: "critique.report.context", requirement: agentcontextapi.Optional,
		fetch: func(context.Context, agentcontextapi.Turn) ([]agentcontextapi.Fragment, error) {
			return []agentcontextapi.Fragment{
				{ID: "critique.report.r1", Key: "critique.report:r1", Provider: "critique.report.context", Title: "Critique 批改报告 v1", Text: "report text", Tokens: 11},
				{ID: "critique.review.j1", Key: "critique.review:j1", Provider: "critique.report.context", Title: "Critique 批改进度", Text: "review text", Tokens: 5},
			}, nil
		},
	}
	drama := &agentWorkerTestContextProvider{
		name: "drama.episode.context", requirement: agentcontextapi.Required,
		fetch: func(context.Context, agentcontextapi.Turn) ([]agentcontextapi.Fragment, error) {
			// Deliberately reuses the first provider's Key and supplies over-
			// budget tokens: Go must not dedupe, trim, reorder or budget-check.
			return []agentcontextapi.Fragment{
				{ID: "drama.episode.e1", Key: "critique.report:r1", Provider: "drama.episode.context", Title: "短剧分集", Text: "episode text", Tokens: 999999},
			}, nil
		},
	}
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{contextProviders: []agentcontextapi.Provider{critique, drama}})
	selections := []map[string]any{
		{"id": "sel-1", "kind": "asset_image", "ref": "asset-7"},
		{"id": "sel-2", "kind": "drama_episode", "ref": "episode-3"},
	}
	rec := env.do(agentgateway.PlatformBasePath+"/context/fetch", env.headers(agentWorkerTestOwner),
		agentWorkerContextBody(agentWorkerTestOwner, "drama", "work-9", selections))
	if rec.Code != http.StatusOK {
		t.Fatalf("context fetch status=%d body=%s", rec.Code, rec.Body.String())
	}
	var wire agentWorkerContextWire
	if err := json.Unmarshal(rec.Body.Bytes(), &wire); err != nil {
		t.Fatal(err)
	}
	if len(wire.Providers) != 2 {
		t.Fatalf("providers = %d, want declared order of 2", len(wire.Providers))
	}
	if wire.Providers[0].Name != "critique.report.context" || wire.Providers[0].Requirement != "optional" {
		t.Fatalf("provider[0] meta = %+v", wire.Providers[0])
	}
	if wire.Providers[1].Name != "drama.episode.context" || wire.Providers[1].Requirement != "required" {
		t.Fatalf("provider[1] meta = %+v", wire.Providers[1])
	}
	if string(wire.Providers[0].Error) != "null" || string(wire.Providers[1].Error) != "null" {
		t.Fatalf("successful providers carried errors: %s / %s", wire.Providers[0].Error, wire.Providers[1].Error)
	}
	first := wire.fragmentsFor(t, 0)
	second := wire.fragmentsFor(t, 1)
	if len(first) != 2 || len(second) != 1 {
		t.Fatalf("fragments first=%d second=%d, want 2 and 1 (no dedupe/merge)", len(first), len(second))
	}
	if first[0].ID != "critique.report.r1" || first[0].Tokens != 11 || first[1].ID != "critique.review.j1" || first[1].Tokens != 5 {
		t.Fatalf("first provider fragments = %+v", first)
	}
	if second[0].ID != "drama.episode.e1" || second[0].Key != "critique.report:r1" || second[0].Tokens != 999999 {
		t.Fatalf("second provider fragments = %+v (Go must not dedupe or budget)", second)
	}
	// Selections are forwarded to providers as locators only; the turn owner and
	// scope come from the trusted delegation/request, not from a provider.
	if c, turns := critique.snapshot(); c != 1 || len(turns) != 1 {
		t.Fatalf("critique calls=%d turns=%d", c, len(turns))
	} else {
		turn := turns[0]
		if turn.OwnerUserID != agentWorkerTestOwner || turn.Scope.Type != "drama" || turn.Scope.ID != "work-9" ||
			len(turn.Selections) != 2 || turn.Selections[0] != (agentcontextapi.Selection{ID: "sel-1", Kind: "asset_image", Ref: "asset-7"}) ||
			turn.Selections[1] != (agentcontextapi.Selection{ID: "sel-2", Kind: "drama_episode", Ref: "episode-3"}) {
			t.Fatalf("provider turn = %+v", turn)
		}
	}
	if c, _ := drama.snapshot(); c != 1 {
		t.Fatalf("drama calls = %d, want 1", c)
	}
	if strings.Contains(rec.Body.String(), "omitted") || strings.Contains(rec.Body.String(), "limit") || strings.Contains(rec.Body.String(), "used") {
		t.Fatalf("context response invented runner budget fields: %s", rec.Body.String())
	}
}

func TestAgentWorkerContextFetch_ErrorClassificationIsMinimalAndContinues(t *testing.T) {
	secret := "alice-private-report-title-7f3a"
	newProvider := func(name string, req agentcontextapi.Requirement, err error) *agentWorkerTestContextProvider {
		return &agentWorkerTestContextProvider{name: name, requirement: req, fetch: func(context.Context, agentcontextapi.Turn) ([]agentcontextapi.Fragment, error) {
			return nil, err
		}}
	}
	good := &agentWorkerTestContextProvider{
		name: "good.provider", requirement: agentcontextapi.Optional,
		fetch: func(context.Context, agentcontextapi.Turn) ([]agentcontextapi.Fragment, error) {
			return []agentcontextapi.Fragment{{ID: "good.1", Key: "good:1", Provider: "good.provider", Title: "Good", Text: "kept", Tokens: 3}}, nil
		},
	}
	providers := []*agentWorkerTestContextProvider{
		newProvider("denied", agentcontextapi.Optional, dramaapi.ErrDenied),
		newProvider("invalid", agentcontextapi.Optional, dramaapi.ErrInvalid),
		newProvider("unavailable", agentcontextapi.Required, dramaapi.ErrUnavailable),
		newProvider("timeout", agentcontextapi.Optional, context.DeadlineExceeded),
		newProvider("generic", agentcontextapi.Optional, errors.New("postgres dsn secret "+secret)),
		newProvider("disabled", agentcontextapi.Optional, dramaapi.ErrFeatureDisabled),
		newProvider("missing", agentcontextapi.Optional, agentcontextapi.ErrRequiredMissing),
		good,
	}
	list := make([]agentcontextapi.Provider, 0, len(providers))
	for _, provider := range providers {
		list = append(list, provider)
	}
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{contextProviders: list})
	wire := env.contextFetch(agentWorkerTestOwner, agentWorkerContextBody(agentWorkerTestOwner, "asset", "asset-1", nil))
	if len(wire.Providers) != len(providers) {
		t.Fatalf("providers = %d, want %d (one error never hides later providers)", len(wire.Providers), len(providers))
	}
	wantCodes := []string{"denied", "invalid", "unavailable", "unavailable", "unavailable", "denied", "denied"}
	for i, want := range wantCodes {
		code, message := wire.errorCodeFor(t, i)
		if code != want {
			t.Fatalf("provider[%d] %s error code = %q, want %q", i, providers[i].name, code, want)
		}
		if message == "" || strings.Contains(message, secret) || strings.Contains(message, "postgres") {
			t.Fatalf("provider[%d] message = %q, want generic non-sensitive text", i, message)
		}
		if string(wire.Providers[i].Fragments) != "[]" {
			t.Fatalf("provider[%d] error fragments = %s, want []", i, wire.Providers[i].Fragments)
		}
	}
	if wire.Providers[2].Requirement != "required" {
		t.Fatalf("required provider requirement = %q", wire.Providers[2].Requirement)
	}
	last := wire.fragmentsFor(t, len(providers)-1)
	if len(last) != 1 || last[0].Text != "kept" {
		t.Fatalf("good provider after errors = %+v", last)
	}
	rec := env.do(agentgateway.PlatformBasePath+"/context/fetch", env.headers(agentWorkerTestOwner),
		agentWorkerContextBody(agentWorkerTestOwner, "asset", "asset-1", nil))
	if strings.Contains(rec.Body.String(), secret) || strings.Contains(rec.Body.String(), "postgres") {
		t.Fatalf("context response leaked raw provider error: %s", rec.Body.String())
	}
}

func TestAgentWorkerContextFetch_OwnerIsolationAndLocatorOnlySelections(t *testing.T) {
	const aliceTitle = "alice-secret-report-title"
	provider := &agentWorkerTestContextProvider{
		name: "isolation.provider", requirement: agentcontextapi.Optional,
		fetch: func(_ context.Context, turn agentcontextapi.Turn) ([]agentcontextapi.Fragment, error) {
			// The domain provider decides access from the trusted caller and
			// the concrete target; a selection naming another account's record
			// never grants access and its error must not echo that title.
			for _, selection := range turn.Selections {
				if strings.Contains(selection.Ref, "alice") {
					return nil, errors.Join(dramaapi.ErrDenied, errors.New(aliceTitle))
				}
			}
			if turn.OwnerUserID != agentWorkerTestOtherOwner {
				return nil, errors.Join(dramaapi.ErrDenied, errors.New(aliceTitle))
			}
			return []agentcontextapi.Fragment{{ID: "bob.1", Key: "bob:1", Provider: "isolation.provider", Title: "Bob", Text: "bob only", Tokens: 2}}, nil
		},
	}
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{contextProviders: []agentcontextapi.Provider{provider}})
	selections := []map[string]any{{"id": "sel-other", "kind": "asset_image", "ref": "alice-asset-id"}}
	body := agentWorkerContextBody(agentWorkerTestOtherOwner, "asset", "asset-alice", selections)
	wire := env.contextFetch(agentWorkerTestOtherOwner, body)
	if len(wire.Providers) != 1 {
		t.Fatalf("providers = %d", len(wire.Providers))
	}
	code, _ := wire.errorCodeFor(t, 0)
	if code != "denied" {
		t.Fatalf("cross-account error code = %q, want denied", code)
	}
	if string(wire.Providers[0].Fragments) != "[]" {
		t.Fatalf("cross-account fragments = %s, want []", wire.Providers[0].Fragments)
	}
	rec := env.do(agentgateway.PlatformBasePath+"/context/fetch", env.headers(agentWorkerTestOtherOwner), body)
	if strings.Contains(rec.Body.String(), "alice") || strings.Contains(rec.Body.String(), aliceTitle) {
		t.Fatalf("cross-account response disclosed owner data: %s", rec.Body.String())
	}
	if _, turns := provider.snapshot(); len(turns) != 2 || turns[0].OwnerUserID != agentWorkerTestOtherOwner || turns[1].OwnerUserID != agentWorkerTestOtherOwner {
		t.Fatalf("provider did not see the delegated other owner: %+v", turns)
	}

	// Body owner must equal the delegated subject: alice's owner cannot be
	// requested with bob's delegation and no provider is called.
	before, _ := provider.snapshot()
	mismatch := agentWorkerContextBody(agentWorkerTestOwner, "asset", "asset-1", selections)
	rec = env.do(agentgateway.PlatformBasePath+"/context/fetch", env.headers(agentWorkerTestOtherOwner), mismatch)
	requireAgentWorkerError(t, rec, http.StatusForbidden, "forbidden")
	if after, _ := provider.snapshot(); after != before {
		t.Fatalf("owner mismatch reached provider: before=%d after=%d", before, after)
	}
}

func TestAgentWorkerContextFetch_ValidationAndAuthGates(t *testing.T) {
	provider := &agentWorkerTestContextProvider{name: "gate.provider", requirement: agentcontextapi.Optional}
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{contextProviders: []agentcontextapi.Provider{provider}})
	path := agentgateway.PlatformBasePath + "/context/fetch"
	valid := agentWorkerContextBody(agentWorkerTestOwner, "asset", "asset-1", []map[string]any{{"id": "s1", "kind": "asset_image", "ref": "asset-1"}})

	requireAgentWorkerError(t, env.do(path, env.headers(agentWorkerTestOwner), `{"owner_user_id":`), http.StatusBadRequest, "invalid")
	requireAgentWorkerError(t, env.do(path, env.headers(agentWorkerTestOwner), map[string]any{
		"owner_user_id": agentWorkerTestOwner, "scope": map[string]any{"type": "asset", "id": "asset-1"}, "unexpected": true,
	}), http.StatusBadRequest, "invalid")
	headers := env.headers(agentWorkerTestOwner)
	delete(headers, agentgateway.DelegationHeader)
	requireAgentWorkerError(t, env.do(path, headers, valid), http.StatusUnauthorized, "unauthorized")
	headers = env.headers(agentWorkerTestOwner)
	headers[agentgateway.ContractVersionHeader] = "0"
	requireAgentWorkerError(t, env.do(path, headers, valid), http.StatusUpgradeRequired, "contract_version_unsupported")

	for name, body := range map[string]any{
		"owner_mismatch": agentWorkerContextBody(agentWorkerTestOwner, "asset", "asset-1", nil),
		"missing_scope":  map[string]any{"owner_user_id": agentWorkerTestOwner},
		"missing_scope_id": map[string]any{
			"owner_user_id": agentWorkerTestOwner, "scope": map[string]any{"type": "asset"},
		},
		"unknown_scope": agentWorkerContextBody(agentWorkerTestOwner, "workbench", "wb-1", nil),
		"selection_missing_id": agentWorkerContextBody(agentWorkerTestOwner, "asset", "asset-1",
			[]map[string]any{{"kind": "asset_image", "ref": "a"}}),
		"selection_missing_kind": agentWorkerContextBody(agentWorkerTestOwner, "asset", "asset-1",
			[]map[string]any{{"id": "s1", "ref": "a"}}),
		"selection_blank_id": agentWorkerContextBody(agentWorkerTestOwner, "asset", "asset-1",
			[]map[string]any{{"id": "  ", "kind": "asset_image", "ref": "a"}}),
		"selection_unknown_field": agentWorkerContextBody(agentWorkerTestOwner, "asset", "asset-1",
			[]map[string]any{{"id": "s1", "kind": "asset_image", "ref": "a", "owner_user_id": "bob"}}),
		"selection_too_long": agentWorkerContextBody(agentWorkerTestOwner, "asset", "asset-1",
			[]map[string]any{{"id": "s1", "kind": "asset_image", "ref": strings.Repeat("x", agentWorkerMaxSelectionRefLength+1)}}),
	} {
		t.Run(name, func(t *testing.T) {
			owner := agentWorkerTestOwner
			if name == "owner_mismatch" {
				owner = agentWorkerTestOtherOwner
			}
			rec := env.do(path, env.headers(owner), body)
			if name == "owner_mismatch" {
				requireAgentWorkerError(t, rec, http.StatusForbidden, "forbidden")
			} else if name == "unknown_scope" {
				requireAgentWorkerError(t, rec, http.StatusForbidden, "scope_not_enabled")
			} else {
				requireAgentWorkerError(t, rec, http.StatusBadRequest, "invalid")
			}
		})
	}
	// More than the bounded selection count is rejected before providers run.
	many := make([]map[string]any, 0, agentWorkerMaxContextSelections+1)
	for i := 0; i < agentWorkerMaxContextSelections+1; i++ {
		many = append(many, map[string]any{"id": "s" + strings.Repeat("x", i+1), "kind": "asset_image", "ref": "asset-1"})
	}
	requireAgentWorkerError(t, env.do(path, env.headers(agentWorkerTestOwner),
		agentWorkerContextBody(agentWorkerTestOwner, "asset", "asset-1", many)), http.StatusBadRequest, "invalid")

	// Suspended/unknown owner and a transient directory failure never reach a provider.
	for _, owner := range []string{"suspended", "ghost"} {
		rec := env.do(path, env.headers(owner), agentWorkerContextBody(owner, "asset", "asset-1", nil))
		requireAgentWorkerError(t, rec, http.StatusForbidden, "owner_inactive")
	}
	env.owners.mu.Lock()
	env.owners.lookupErr[agentWorkerTestOwner] = errors.New("identity database down")
	env.owners.mu.Unlock()
	rec := env.do(path, env.headers(agentWorkerTestOwner), valid)
	requireAgentWorkerError(t, rec, http.StatusServiceUnavailable, "unavailable")
	_, _, retryable := decodeAgentWorkerError(t, rec)
	if !retryable {
		t.Fatal("owner directory outage should be retryable")
	}
	env.owners.mu.Lock()
	delete(env.owners.lookupErr, agentWorkerTestOwner)
	env.owners.mu.Unlock()
	if calls, _ := provider.snapshot(); calls != 0 {
		t.Fatalf("rejected context requests reached provider %d times", calls)
	}
}

func TestAgentWorkerContextFetch_SelectionWithoutRefUsesIDLocator(t *testing.T) {
	provider := &agentWorkerTestContextProvider{name: "locator.provider", requirement: agentcontextapi.Optional}
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{contextProviders: []agentcontextapi.Provider{provider}})
	selections := []map[string]any{{"id": "asset-7", "kind": "asset_image"}}
	wire := env.contextFetch(agentWorkerTestOwner, agentWorkerContextBody(agentWorkerTestOwner, "asset", "asset-7", selections))
	if len(wire.Providers) != 1 || string(wire.Providers[0].Error) != "null" || string(wire.Providers[0].Fragments) != "[]" {
		t.Fatalf("providers = %+v", wire.Providers)
	}
	_, turns := provider.snapshot()
	if len(turns) != 1 || len(turns[0].Selections) != 1 ||
		turns[0].Selections[0] != (agentcontextapi.Selection{ID: "asset-7", Kind: "asset_image", Ref: ""}) {
		t.Fatalf("provider turn = %+v", turns)
	}
}

func TestAgentWorkerContextFetch_RealDramaProvider(t *testing.T) {
	dramaContext, err := dramaagent.NewContextProvider(agentWorkerFakeDramaReader{})
	if err != nil {
		t.Fatalf("drama context provider: %v", err)
	}
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{contextProviders: []agentcontextapi.Provider{dramaContext}})
	selections := []map[string]any{
		{"id": "work-1", "kind": "drama_work", "ref": "work-1"},
		{"id": "episode-1", "kind": "drama_episode", "ref": "episode-1"},
	}
	wire := env.contextFetch(agentWorkerTestOwner, agentWorkerContextBody(agentWorkerTestOwner, "drama", "work-1", selections))
	if len(wire.Providers) != 1 {
		t.Fatalf("providers = %d, want 1", len(wire.Providers))
	}
	if wire.Providers[0].Name != "drama.episode.context" {
		t.Fatalf("provider name = %q", wire.Providers[0].Name)
	}
	if wire.Providers[0].Requirement != "optional" {
		t.Fatalf("provider requirement = %q, want optional", wire.Providers[0].Requirement)
	}
	if string(wire.Providers[0].Error) != "null" {
		t.Fatalf("provider error = %s, want null", wire.Providers[0].Error)
	}
	// The real Drama provider returns its one episode fragment for the
	// zero-value fake reader; the handler passes it through with the real
	// provider name and no Go-side trimming.
	dramaFragments := wire.fragmentsFor(t, 0)
	if len(dramaFragments) != 1 || dramaFragments[0].Provider != "drama.episode.context" {
		t.Fatalf("drama fragments = %+v", dramaFragments)
	}
}

func TestAgentWorkerContextFetch_PlatformSelfIsIsolated(t *testing.T) {
	provider := &agentWorkerTestContextProvider{name: "gate.provider", requirement: agentcontextapi.Optional}
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{contextProviders: []agentcontextapi.Provider{provider}})
	path := agentgateway.PlatformBasePath + "/context/fetch"

	wire := env.contextFetch(agentWorkerTestOwner, agentWorkerContextBody(agentWorkerTestOwner, "platform", "self", nil))
	if len(wire.Providers) != 0 {
		t.Fatalf("platform/self providers = %+v, want []", wire.Providers)
	}

	withSelection := agentWorkerContextBody(agentWorkerTestOwner, "platform", "self",
		[]map[string]any{{"id": "s1", "kind": "asset_image", "ref": "asset-1"}})
	requireAgentWorkerError(t, env.do(path, env.headers(agentWorkerTestOwner), withSelection), http.StatusBadRequest, "invalid")

	wrongScope := agentWorkerContextBody(agentWorkerTestOwner, "platform", "other", nil)
	requireAgentWorkerError(t, env.do(path, env.headers(agentWorkerTestOwner), wrongScope), http.StatusForbidden, "scope_not_enabled")

	if calls, _ := provider.snapshot(); calls != 0 {
		t.Fatalf("platform context leaked into business provider: calls=%d", calls)
	}
}
