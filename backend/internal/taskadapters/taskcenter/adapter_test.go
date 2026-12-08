package taskcenter

import (
	"context"
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/authz"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/task"
)

var taskCenterNow = time.Now()

type fakeControlPlane struct {
	tasks        map[string][]task.View
	listCalls    []string
	listLimits   []int
	cursorOwners map[string]string
	getErr       error
	listErr      error
}

func (f *fakeControlPlane) Submit(context.Context, identity.Principal, task.Submission) (task.Handle, error) {
	return task.Handle{}, errors.New("not implemented")
}

func (f *fakeControlPlane) Get(_ context.Context, principal identity.Principal, id task.TaskID) (task.View, error) {
	if f.getErr != nil {
		return task.View{}, f.getErr
	}
	for _, view := range f.tasks[principal.Owner.ID] {
		if view.ID == id {
			return view, nil
		}
	}
	return task.View{}, task.ErrTaskNotFound
}

func (f *fakeControlPlane) List(_ context.Context, principal identity.Principal, filter task.Filter) (task.Page, error) {
	f.listCalls = append(f.listCalls, principal.Owner.ID)
	f.listLimits = append(f.listLimits, filter.Limit)
	if f.listErr != nil {
		return task.Page{}, f.listErr
	}
	if cursor := f.cursorOwners[principal.Owner.ID]; cursor != "" {
		return task.Page{NextCursor: cursor}, nil
	}
	views := f.tasks[principal.Owner.ID]
	limit := filter.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if len(views) >= limit {
		return task.Page{Items: views[:limit], NextCursor: string(views[limit-1].ID)}, nil
	}
	return task.Page{Items: views}, nil
}

func (f *fakeControlPlane) Cancel(context.Context, identity.Principal, task.TaskID) error {
	return errors.New("not implemented")
}

func (f *fakeControlPlane) Retry(context.Context, identity.Principal, task.TaskID) error {
	return errors.New("not implemented")
}

func (f *fakeControlPlane) Subscribe(context.Context, identity.Principal, task.Filter) (<-chan task.Event, error) {
	return nil, errors.New("not implemented")
}

type fakeScopeResolver struct {
	owners  map[string]identity.OwnerScope
	expires time.Time
	err     error
}

func (f fakeScopeResolver) Resolve(_ context.Context, principal identity.Principal, scope authz.ScopeRef) (authz.ResolvedScope, error) {
	if f.err != nil {
		return authz.ResolvedScope{}, f.err
	}
	owner, ok := f.owners[scope.ID]
	if !ok {
		return authz.ResolvedScope{}, authz.ErrScopeForbidden
	}
	if owner.Kind == "" {
		owner = identity.OwnerScope{Kind: identity.OwnerUser, ID: scope.ID}
	}
	return authz.ResolvedScope{
		Owner:        owner,
		Capabilities: principal.Capabilities.Clone(),
		ExpiresAt:    f.expires,
	}, nil
}

type fakeSetScopeResolver struct {
	fakeScopeResolver
	set authz.ResolvedScopeSet
}

func (f fakeSetScopeResolver) ResolveSet(context.Context, identity.Principal, authz.ScopeRef, int) (authz.ResolvedScopeSet, error) {
	return f.set, nil
}

func taskCenterPrincipal(id string) identity.Principal {
	return identity.Principal{
		ID:           id,
		OwnerID:      id,
		ClientID:     "client-1",
		Actor:        identity.ActorRef{Kind: identity.ActorUser, ID: id},
		Owner:        identity.OwnerScope{Kind: identity.OwnerUser, ID: id},
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite),
	}
}

func taskCenterView(owner, id string) task.View {
	return task.View{
		ID:     task.TaskID(id),
		Kind:   task.TaskKind("canvas"),
		Status: task.StatusQueued,
		Target: task.TargetRef{Kind: identity.ResourceKind("canvas"), ID: id},
	}
}

func taskCenterRegistry(t *testing.T, resolver authz.ScopeResolver) *authz.ScopeRegistry {
	t.Helper()
	registry := authz.NewScopeRegistry()
	if err := registry.RegisterScope(authz.ScopeUser, resolver); err != nil {
		t.Fatalf("register scope: %v", err)
	}
	return registry
}

func taskCenterAdapter(t *testing.T, control task.ControlPlane, registry *authz.ScopeRegistry, maxTotal int) *QueryAdapter {
	t.Helper()
	adapter, err := NewQueryAdapter(Options{
		ControlPlane: control,
		Scopes:       registry,
		Now:          time.Now,
		MaxTotal:     maxTotal,
	})
	if err != nil {
		t.Fatalf("new adapter: %v", err)
	}
	return adapter
}

func taskCenterTeamSet(principal identity.Principal, owners ...string) authz.ResolvedScopeSet {
	expiresAt := taskCenterNow.Add(time.Hour)
	scopes := make([]authz.ResolvedScope, 0, len(owners))
	for _, owner := range owners {
		scopes = append(scopes, authz.ResolvedScope{
			Owner:        identity.OwnerScope{Kind: identity.OwnerUser, ID: owner},
			Capabilities: identity.NewCapabilitySet(identity.CapabilityRead),
			Grant: &identity.Grant{
				ID:           "grant-" + owner,
				Subject:      principal.Subject(),
				Owner:        identity.OwnerScope{Kind: identity.OwnerUser, ID: owner},
				Target:       identity.ResourceRef{Kind: identity.ResourceKind("team"), ID: "team-1"},
				Capabilities: identity.NewCapabilitySet(identity.CapabilityRead),
				Epoch:        1,
				ExpiresAt:    expiresAt,
			},
			ExpiresAt: expiresAt,
		})
	}
	return authz.ResolvedScopeSet{Scopes: scopes}
}

func taskCenterFixture(t *testing.T) (*fakeControlPlane, *QueryAdapter, identity.Principal) {
	t.Helper()
	control := &fakeControlPlane{tasks: map[string][]task.View{
		"user-a": {taskCenterView("user-a", "task-a1"), taskCenterView("user-a", "task-a2")},
		"user-b": {taskCenterView("user-b", "task-b1")},
	}}
	resolver := fakeScopeResolver{
		owners:  map[string]identity.OwnerScope{"user-a": {Kind: identity.OwnerUser, ID: "user-a"}},
		expires: taskCenterNow.Add(5 * time.Minute),
	}
	adapter := taskCenterAdapter(t, control, taskCenterRegistry(t, resolver), 0)
	return control, adapter, taskCenterPrincipal("user-a")
}

func TestQueryAdapterEmptyScopesListsOnlyCallerOwner(t *testing.T) {
	control, adapter, principal := taskCenterFixture(t)
	result, err := adapter.List(context.Background(), principal, nil, task.Filter{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(control.listCalls) != 1 || control.listCalls[0] != "user-a" {
		t.Fatalf("list calls = %v, want one call for user-a", control.listCalls)
	}
	if len(result.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(result.Items))
	}
	for _, item := range result.Items {
		if item.Owner.ID != "user-a" {
			t.Fatalf("item owner = %+v, want user-a", item.Owner)
		}
	}
}

func TestQueryAdapterSingleUserScopeUsesNarrowedOwner(t *testing.T) {
	control, adapter, principal := taskCenterFixture(t)
	result, err := adapter.List(context.Background(), principal, []authz.ScopeRef{{Kind: authz.ScopeUser, ID: "user-a"}}, task.Filter{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(control.listCalls) != 1 || control.listCalls[0] != "user-a" {
		t.Fatalf("list calls = %v, want one call for user-a", control.listCalls)
	}
	if len(result.Items) != 2 || result.Items[0].Owner.ID != "user-a" {
		t.Fatalf("result = %+v", result)
	}
}

func TestQueryAdapterRejectsUnregisteredKind(t *testing.T) {
	_, adapter, principal := taskCenterFixture(t)
	_, err := adapter.List(context.Background(), principal, []authz.ScopeRef{{Kind: authz.ScopeKind("workspace"), ID: "w-1"}}, task.Filter{})
	if !errors.Is(err, authz.ErrScopeUnregistered) {
		t.Fatalf("err = %v, want ErrScopeUnregistered", err)
	}
}

func TestQueryAdapterRejectsEmptyResolvedSet(t *testing.T) {
	control := &fakeControlPlane{tasks: map[string][]task.View{}}
	registry := authz.NewScopeRegistry()
	if err := registry.RegisterScope(authz.ScopeKind("team"), fakeSetScopeResolver{set: authz.ResolvedScopeSet{}}); err != nil {
		t.Fatalf("register set scope: %v", err)
	}
	adapter := taskCenterAdapter(t, control, registry, 0)
	_, err := adapter.List(context.Background(), taskCenterPrincipal("user-a"), []authz.ScopeRef{{Kind: authz.ScopeKind("team"), ID: "team-1"}}, task.Filter{})
	if !errors.Is(err, authz.ErrEmptyResolvedScope) {
		t.Fatalf("err = %v, want ErrEmptyResolvedScope", err)
	}
	if len(control.listCalls) != 0 {
		t.Fatalf("list calls = %v, want none", control.listCalls)
	}
}

func TestQueryAdapterRejectsCrossAccountScope(t *testing.T) {
	_, adapter, principal := taskCenterFixture(t)
	_, err := adapter.List(context.Background(), principal, []authz.ScopeRef{{Kind: authz.ScopeUser, ID: "user-b"}}, task.Filter{})
	if !errors.Is(err, authz.ErrScopeForbidden) {
		t.Fatalf("err = %v, want ErrScopeForbidden", err)
	}
}

func TestQueryAdapterRejectsExpiredResolvedScope(t *testing.T) {
	control := &fakeControlPlane{tasks: map[string][]task.View{}}
	resolver := fakeScopeResolver{
		owners:  map[string]identity.OwnerScope{"user-a": {Kind: identity.OwnerUser, ID: "user-a"}},
		expires: taskCenterNow.Add(-time.Minute),
	}
	adapter := taskCenterAdapter(t, control, taskCenterRegistry(t, resolver), 0)
	_, err := adapter.List(context.Background(), taskCenterPrincipal("user-a"), []authz.ScopeRef{{Kind: authz.ScopeUser, ID: "user-a"}}, task.Filter{})
	if !errors.Is(err, authz.ErrScopeExpired) {
		t.Fatalf("err = %v, want ErrScopeExpired", err)
	}
	if len(control.listCalls) != 0 {
		t.Fatalf("list calls = %v, want none for expired scope", control.listCalls)
	}
}

func TestQueryAdapterRejectsEmptyPrincipal(t *testing.T) {
	_, adapter, _ := taskCenterFixture(t)
	_, err := adapter.List(context.Background(), identity.Principal{}, nil, task.Filter{})
	if !errors.Is(err, ErrPrincipalRequired) {
		t.Fatalf("err = %v, want ErrPrincipalRequired", err)
	}
}

func TestQueryAdapterRejectsNilDependencies(t *testing.T) {
	registry := authz.NewScopeRegistry()
	control := &fakeControlPlane{}
	now := func() time.Time { return taskCenterNow }
	cases := []struct {
		name    string
		options Options
	}{
		{"nil control plane", Options{Scopes: registry, Now: now}},
		{"nil registry", Options{ControlPlane: control, Now: now}},
		{"nil clock", Options{ControlPlane: control, Scopes: registry}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := NewQueryAdapter(testCase.options); !errors.Is(err, ErrUnavailable) {
				t.Fatalf("err = %v, want ErrUnavailable", err)
			}
		})
	}
	if _, err := NewQueryAdapter(Options{ControlPlane: control, Scopes: registry, Now: now, MaxTotal: hardMaxTotal + 1}); !errors.Is(err, ErrResultLimitExceeded) {
		t.Fatalf("oversized max total err = %v, want ErrResultLimitExceeded", err)
	}
}

func TestQueryAdapterDeduplicatesOwners(t *testing.T) {
	control := &fakeControlPlane{tasks: map[string][]task.View{
		"user-a": {taskCenterView("user-a", "task-a1")},
	}}
	resolver := fakeScopeResolver{
		owners:  map[string]identity.OwnerScope{"user-a": {Kind: identity.OwnerUser, ID: "user-a"}},
		expires: taskCenterNow.Add(5 * time.Minute),
	}
	adapter := taskCenterAdapter(t, control, taskCenterRegistry(t, resolver), 0)
	result, err := adapter.List(context.Background(), taskCenterPrincipal("user-a"), []authz.ScopeRef{
		{Kind: authz.ScopeUser, ID: "user-a"},
		{Kind: authz.ScopeUser, ID: "user-a"},
	}, task.Filter{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(control.listCalls) != 1 {
		t.Fatalf("list calls = %v, want one deduplicated call", control.listCalls)
	}
	if len(result.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(result.Items))
	}
}

func TestQueryAdapterRejectsOverHardLimit(t *testing.T) {
	control := &fakeControlPlane{tasks: map[string][]task.View{
		"user-a": {taskCenterView("user-a", "task-a1"), taskCenterView("user-a", "task-a2")},
	}}
	resolver := fakeScopeResolver{
		owners:  map[string]identity.OwnerScope{"user-a": {Kind: identity.OwnerUser, ID: "user-a"}},
		expires: taskCenterNow.Add(5 * time.Minute),
	}
	adapter := taskCenterAdapter(t, control, taskCenterRegistry(t, resolver), 1)
	_, err := adapter.List(context.Background(), taskCenterPrincipal("user-a"), []authz.ScopeRef{{Kind: authz.ScopeUser, ID: "user-a"}}, task.Filter{})
	if !errors.Is(err, ErrResultLimitExceeded) {
		t.Fatalf("err = %v, want ErrResultLimitExceeded", err)
	}
}

func TestQueryAdapterRejectsOversizedScopeList(t *testing.T) {
	control := &fakeControlPlane{tasks: map[string][]task.View{}}
	resolver := fakeScopeResolver{
		owners:  map[string]identity.OwnerScope{"user-a": {Kind: identity.OwnerUser, ID: "user-a"}},
		expires: taskCenterNow.Add(5 * time.Minute),
	}
	adapter := taskCenterAdapter(t, control, taskCenterRegistry(t, resolver), 0)
	scopes := make([]authz.ScopeRef, authz.MaxResolvedOwners+1)
	for index := range scopes {
		scopes[index] = authz.ScopeRef{Kind: authz.ScopeUser, ID: "user-a"}
	}
	_, err := adapter.List(context.Background(), taskCenterPrincipal("user-a"), scopes, task.Filter{})
	if !errors.Is(err, authz.ErrScopeLimitExceeded) {
		t.Fatalf("err = %v, want ErrScopeLimitExceeded", err)
	}
	if len(control.listCalls) != 0 {
		t.Fatalf("list calls = %v, want none", control.listCalls)
	}
}

func TestQueryAdapterRejectsIncompleteAggregation(t *testing.T) {
	control := &fakeControlPlane{tasks: map[string][]task.View{
		"user-a": {taskCenterView("user-a", "task-a1")},
		"user-b": {taskCenterView("user-b", "task-b1")},
	}, cursorOwners: map[string]string{"user-a": "task-a1"}}
	registry := authz.NewScopeRegistry()
	principal := taskCenterPrincipal("user-a")
	if err := registry.RegisterScope(authz.ScopeKind("team"), fakeSetScopeResolver{set: taskCenterTeamSet(principal, "user-a", "user-b")}); err != nil {
		t.Fatalf("register set scope: %v", err)
	}
	adapter := taskCenterAdapter(t, control, registry, 10)
	_, err := adapter.List(context.Background(), principal, []authz.ScopeRef{{Kind: authz.ScopeKind("team"), ID: "team-1"}}, task.Filter{})
	if !errors.Is(err, ErrAggregationIncomplete) {
		t.Fatalf("err = %v, want ErrAggregationIncomplete", err)
	}
}

func TestQueryAdapterRejectsCursorForMultiOwner(t *testing.T) {
	control := &fakeControlPlane{tasks: map[string][]task.View{
		"user-a": {taskCenterView("user-a", "task-a1")},
		"user-b": {taskCenterView("user-b", "task-b1")},
	}}
	registry := authz.NewScopeRegistry()
	principal := taskCenterPrincipal("user-a")
	setResolver := fakeSetScopeResolver{set: taskCenterTeamSet(principal, "user-a", "user-b")}
	if err := registry.RegisterScope(authz.ScopeKind("team"), setResolver); err != nil {
		t.Fatalf("register set scope: %v", err)
	}
	adapter := taskCenterAdapter(t, control, registry, 0)
	_, err := adapter.List(context.Background(), principal, []authz.ScopeRef{{Kind: authz.ScopeKind("team"), ID: "team-1"}}, task.Filter{After: "task-a1"})
	if !errors.Is(err, ErrCursorUnsupported) {
		t.Fatalf("err = %v, want ErrCursorUnsupported", err)
	}
}

func TestQueryAdapterAggregatesLabeledOwners(t *testing.T) {
	control := &fakeControlPlane{tasks: map[string][]task.View{
		"user-a": {taskCenterView("user-a", "task-a1")},
		"user-b": {taskCenterView("user-b", "task-b1")},
	}}
	registry := authz.NewScopeRegistry()
	principal := taskCenterPrincipal("user-a")
	setResolver := fakeSetScopeResolver{set: taskCenterTeamSet(principal, "user-a", "user-b")}
	if err := registry.RegisterScope(authz.ScopeKind("team"), setResolver); err != nil {
		t.Fatalf("register set scope: %v", err)
	}
	adapter := taskCenterAdapter(t, control, registry, 0)
	result, err := adapter.List(context.Background(), principal, []authz.ScopeRef{{Kind: authz.ScopeKind("team"), ID: "team-1"}}, task.Filter{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(result.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(result.Items))
	}
	if result.Items[0].Owner.ID != "user-a" || result.Items[1].Owner.ID != "user-b" {
		t.Fatalf("owners = %+v, want user-a then user-b", result.Items)
	}
	if result.NextCursor != "" {
		t.Fatalf("next cursor = %q, want empty for aggregation", result.NextCursor)
	}
}

func TestQueryAdapterAggregationCap(t *testing.T) {
	control := &fakeControlPlane{tasks: map[string][]task.View{
		"user-a": {taskCenterView("user-a", "task-a1"), taskCenterView("user-a", "task-a2")},
		"user-b": {taskCenterView("user-b", "task-b1"), taskCenterView("user-b", "task-b2")},
	}}
	registry := authz.NewScopeRegistry()
	principal := taskCenterPrincipal("user-a")
	setResolver := fakeSetScopeResolver{set: taskCenterTeamSet(principal, "user-a", "user-b")}
	if err := registry.RegisterScope(authz.ScopeKind("team"), setResolver); err != nil {
		t.Fatalf("register set scope: %v", err)
	}
	adapter := taskCenterAdapter(t, control, registry, 3)
	_, err := adapter.List(context.Background(), principal, []authz.ScopeRef{{Kind: authz.ScopeKind("team"), ID: "team-1"}}, task.Filter{})
	if !errors.Is(err, ErrResultLimitExceeded) {
		t.Fatalf("err = %v, want ErrResultLimitExceeded", err)
	}
}

func TestQueryAdapterGetUsesCallerOwner(t *testing.T) {
	_, adapter, principal := taskCenterFixture(t)
	view, err := adapter.Get(context.Background(), principal, "task-a1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if view.ID != "task-a1" {
		t.Fatalf("view = %+v", view)
	}
	if _, err := adapter.Get(context.Background(), principal, "task-b1"); !errors.Is(err, task.ErrTaskNotFound) {
		t.Fatalf("cross-owner get err = %v, want ErrTaskNotFound", err)
	}
}

func TestQueryAdapterPropagatesControlPlaneError(t *testing.T) {
	control, adapter, principal := taskCenterFixture(t)
	control.listErr = errors.New("backend down")
	if _, err := adapter.List(context.Background(), principal, nil, task.Filter{}); !errors.Is(err, control.listErr) {
		t.Fatalf("err = %v, want propagated list error", err)
	}
}
