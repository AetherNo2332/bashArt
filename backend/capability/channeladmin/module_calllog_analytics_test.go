package channeladmin

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"bashart/backend/capability/channeladmin/api"
	"bashart/backend/capability/channeladmin/api/contracttest"
)

type analyticsStoreStub struct {
	api.Store
	out api.CallLogAnalytics
	err error
}

func (s *analyticsStoreStub) CallLogAnalytics(_ context.Context, _ api.CallLogFilter) (api.CallLogAnalytics, error) {
	if s.err != nil {
		return api.CallLogAnalytics{}, s.err
	}
	out := s.out
	out.Users = append([]api.CallLogUserStat(nil), s.out.Users...)
	return out, nil
}

type recordingUserNameReader struct {
	names   map[string]string
	calls   int
	lastIDs []string
	err     error
}

func (f *recordingUserNameReader) DisplayNamesByIDs(_ context.Context, userIDs []string) (map[string]string, error) {
	f.calls++
	f.lastIDs = append([]string(nil), userIDs...)
	if f.err != nil {
		return nil, f.err
	}
	return f.names, nil
}

func TestCallLogAnalyticsProjectsUserDisplayNames(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	store := &analyticsStoreStub{
		Store: memory,
		out: api.CallLogAnalytics{
			Users: []api.CallLogUserStat{
				{UserID: "u1", Requests: 3, TopModels: []string{"m1"}},
				{UserID: "u2", Requests: 1},
				{UserID: "u1", Requests: 2},
				{UserID: "  "},
				{UserID: "u3"},
			},
		},
	}
	users := &recordingUserNameReader{names: map[string]string{"u1": "Alice", "u2": ""}}
	deps := memory.Deps()
	deps.Store = store
	deps.UserNames = users
	m, err := New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}

	out, err := m.CallLogAnalytics(ctx, api.CallLogFilter{})
	if err != nil {
		t.Fatalf("analytics: %v", err)
	}
	if users.calls != 1 {
		t.Fatalf("DisplayNamesByIDs calls = %d, want 1", users.calls)
	}
	wantIDs := []string{"u1", "u2", "u3"}
	if !reflect.DeepEqual(users.lastIDs, wantIDs) {
		t.Fatalf("DisplayNamesByIDs ids = %v, want %v (deduped non-empty, first-seen order)", users.lastIDs, wantIDs)
	}

	got := make([]string, 0, len(out.Users))
	for _, user := range out.Users {
		got = append(got, user.UserDisplayName)
	}
	want := []string{"Alice", "", "Alice", "", ""}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("UserDisplayName = %v, want %v (unknown/unresolved stays empty)", got, want)
	}
	if out.Users[0].Requests != 3 || len(out.Users[0].TopModels) != 1 || out.Users[0].TopModels[0] != "m1" {
		t.Fatalf("existing analytics user fields mutated: %+v", out.Users[0])
	}
}

func TestCallLogAnalyticsNilUserNamePortLeavesNamesEmpty(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	store := &analyticsStoreStub{
		Store: memory,
		out:   api.CallLogAnalytics{Users: []api.CallLogUserStat{{UserID: "u1"}}},
	}
	deps := memory.Deps()
	deps.Store = store
	deps.UserNames = nil
	m, err := New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}

	out, err := m.CallLogAnalytics(ctx, api.CallLogFilter{})
	if err != nil {
		t.Fatalf("analytics with nil userNames port: %v", err)
	}
	if got := out.Users[0].UserDisplayName; got != "" {
		t.Fatalf("UserDisplayName = %q, want empty when port is nil", got)
	}
}

func TestCallLogAnalyticsUserNamePortErrorPropagates(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	store := &analyticsStoreStub{
		Store: memory,
		out:   api.CallLogAnalytics{Users: []api.CallLogUserStat{{UserID: "u1"}}},
	}
	boom := errors.New("user directory down")
	users := &recordingUserNameReader{err: boom}
	deps := memory.Deps()
	deps.Store = store
	deps.UserNames = users
	m, err := New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}

	if _, err := m.CallLogAnalytics(ctx, api.CallLogFilter{}); !errors.Is(err, boom) {
		t.Fatalf("analytics user name error = %v, want propagation of %v", err, boom)
	}
	if users.calls != 1 {
		t.Fatalf("DisplayNamesByIDs calls = %d, want 1", users.calls)
	}
}

func TestCallLogAnalyticsSkipsUserNamePortWithoutUsers(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	store := &analyticsStoreStub{Store: memory}
	users := &recordingUserNameReader{names: map[string]string{"u1": "Alice"}}
	deps := memory.Deps()
	deps.Store = store
	deps.UserNames = users
	m, err := New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}

	if _, err := m.CallLogAnalytics(ctx, api.CallLogFilter{}); err != nil {
		t.Fatalf("analytics without users: %v", err)
	}
	if users.calls != 0 {
		t.Fatalf("DisplayNamesByIDs calls = %d, want 0 when there are no user rows", users.calls)
	}
}
