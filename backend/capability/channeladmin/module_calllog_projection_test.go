package channeladmin

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/channeladmin/api"
	"bashart/backend/capability/channeladmin/api/contracttest"
)

type fakeBillingReader struct {
	orders map[string]api.BillingOrderProjection
	calls  int
	err    error
}

func (f *fakeBillingReader) BillingOrdersByIDs(_ context.Context, ids []string) (map[string]api.BillingOrderProjection, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.orders, nil
}

type fakeTaskFactsReader struct {
	facts map[string]api.TaskCallLogFacts
	calls int
	err   error
}

func (f *fakeTaskFactsReader) TaskFactsByIDs(_ context.Context, taskIDs []string) (map[string]api.TaskCallLogFacts, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.facts, nil
}

type fakeUserNameReader struct {
	names map[string]string
	calls int
}

func (f *fakeUserNameReader) DisplayNamesByIDs(_ context.Context, userIDs []string) (map[string]string, error) {
	f.calls++
	return f.names, nil
}

type fakeModelNameReader struct {
	projections map[string]api.ModelNameProjection
	calls       int
	err         error
}

func (f *fakeModelNameReader) ModelNamesByIDs(_ context.Context, ids []string) ([]api.ModelNameProjection, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	out := make([]api.ModelNameProjection, 0, len(f.projections))
	for _, projection := range f.projections {
		out = append(out, projection)
	}
	return out, nil
}

type countingChannelStore struct {
	api.Store
	names map[string]string
	calls int
}

func (s *countingChannelStore) ChannelNamesByIDs(_ context.Context, ids []string) (map[string]string, error) {
	s.calls++
	return s.names, nil
}

type stubAnalyticsStore struct {
	api.Store
	called bool
}

func (s *stubAnalyticsStore) CallLogAnalytics(_ context.Context, _ api.CallLogFilter) (api.CallLogAnalytics, error) {
	s.called = true
	return api.CallLogAnalytics{}, nil
}

type stubChannelStore struct {
	api.Store
	channel api.Channel
}

func (s stubChannelStore) Channel(_ context.Context, _ string) (api.Channel, error) {
	return s.channel, nil
}

func TestCallLogBillingProjectionMatrix(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	costO1 := int64(120)
	costO2 := int64(40)
	billing := &fakeBillingReader{orders: map[string]api.BillingOrderProjection{
		"o1": {
			OrderID: "o1", Status: "charged", UsageAvailable: true,
			ReservedMicrocredits: 100, ActualMicrocredits: 80, CostMicrocredits: &costO1,
			InputTokens: 1200, OutputTokens: 300, CachedTokens: 50, CacheWriteTokens: 10,
		},
		"o2": {
			OrderID: "o2", Status: "pending", UsageAvailable: false,
			ReservedMicrocredits: 50, CostMicrocredits: &costO2,
		},
	}}
	channels := &countingChannelStore{Store: memory, names: map[string]string{"c1": "Primary"}}
	users := &fakeUserNameReader{names: map[string]string{"u1": "Alice"}}
	deps := memory.Deps()
	deps.Store = channels
	deps.BillingOrders = billing
	deps.UserNames = users
	m, err := New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}

	base := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	seed := []api.ApiCallLog{
		{ID: "l1", UserID: "u1", ChannelID: "c1", TaskID: "t1", BillingOrderID: "o1", Status: "succeeded", CreatedAt: base},
		{ID: "l2", UserID: "u1", ChannelID: "c1", TaskID: "t2", BillingOrderID: "o2", Status: "failed", CreatedAt: base.Add(time.Hour)},
		{ID: "l3", UserID: "u1", ChannelID: "c1", TaskID: "t3", BillingOrderID: "", Status: "succeeded", CreatedAt: base.Add(2 * time.Hour)},
		{ID: "l4", UserID: "u1", ChannelID: "c1", TaskID: "t4", BillingOrderID: "missing", Status: "succeeded", CreatedAt: base.Add(3 * time.Hour)},
	}
	for _, entry := range seed {
		if err := memory.InsertCallLog(ctx, entry); err != nil {
			t.Fatal(err)
		}
	}

	page, err := m.CallLogs(ctx, api.CallLogFilter{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 4 {
		t.Fatalf("total = %d", page.Total)
	}
	if billing.calls != 1 {
		t.Fatalf("billing batch calls = %d, want 1", billing.calls)
	}
	if channels.calls != 1 {
		t.Fatalf("channel name batch calls = %d, want 1", channels.calls)
	}
	if users.calls != 1 {
		t.Fatalf("user name batch calls = %d, want 1", users.calls)
	}

	byID := map[string]api.ApiCallLog{}
	for _, entry := range page.Items {
		byID[entry.ID] = entry
	}

	l1 := byID["l1"]
	if l1.UsageAvailable == nil || !*l1.UsageAvailable {
		t.Fatalf("l1 usageAvailable = %v", l1.UsageAvailable)
	}
	if l1.ReservedMicrocredits == nil || *l1.ReservedMicrocredits != 100 {
		t.Fatalf("l1 reserved = %v", l1.ReservedMicrocredits)
	}
	if l1.ActualMicrocredits == nil || *l1.ActualMicrocredits != 80 {
		t.Fatalf("l1 actual = %v", l1.ActualMicrocredits)
	}
	if l1.CostMicrocredits == nil || *l1.CostMicrocredits != 120 {
		t.Fatalf("l1 cost = %v, want 120", l1.CostMicrocredits)
	}
	if l1.InputTokens == nil || *l1.InputTokens != 1200 || l1.OutputTokens == nil || l1.CachedTokens == nil || l1.CacheWriteTokens == nil {
		t.Fatalf("l1 token snapshot = %+v", l1)
	}
	if l1.BillingStatus == nil || *l1.BillingStatus != "charged" {
		t.Fatalf("l1 billingStatus = %v", l1.BillingStatus)
	}
	if l1.ChannelName != "Primary" || l1.UserDisplayName != "Alice" {
		t.Fatalf("l1 channel/user = %q %q", l1.ChannelName, l1.UserDisplayName)
	}
	// The list axis never projects task facts.
	if l1.TaskStatus != nil || l1.MediaStage != nil || l1.ProviderStatus != nil || l1.PollCount != nil {
		t.Fatalf("l1 leaks task facts on list: %+v", l1)
	}

	l2 := byID["l2"]
	if l2.UsageAvailable == nil || *l2.UsageAvailable {
		t.Fatalf("l2 usageAvailable = %v", l2.UsageAvailable)
	}
	if l2.ReservedMicrocredits == nil || *l2.ReservedMicrocredits != 50 {
		t.Fatalf("l2 reserved = %v", l2.ReservedMicrocredits)
	}
	if l2.BillingStatus == nil || *l2.BillingStatus != "pending" {
		t.Fatalf("l2 billingStatus = %v", l2.BillingStatus)
	}
	// Usage-derived amounts and tokens stay nil when usage is unavailable, but
	// the billing-derived cost projection still maps before the usage gate.
	if l2.ActualMicrocredits != nil || l2.InputTokens != nil ||
		l2.OutputTokens != nil || l2.CachedTokens != nil || l2.CacheWriteTokens != nil {
		t.Fatalf("l2 usage-derived fields must be nil: %+v", l2)
	}
	if l2.CostMicrocredits == nil || *l2.CostMicrocredits != 40 {
		t.Fatalf("l2 cost = %v, want 40", l2.CostMicrocredits)
	}

	l3 := byID["l3"]
	if l3.ReservedMicrocredits != nil || l3.BillingStatus != nil || l3.ActualMicrocredits != nil || l3.CostMicrocredits != nil {
		t.Fatalf("l3 without order id must stay nil: %+v", l3)
	}
	l4 := byID["l4"]
	if l4.ReservedMicrocredits != nil || l4.BillingStatus != nil || l4.ActualMicrocredits != nil {
		t.Fatalf("l4 unmatched order must stay nil: %+v", l4)
	}
}

func TestCallLogBillingPortErrorPropagates(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	billing := &fakeBillingReader{err: errors.New("billing down")}
	deps := memory.Deps()
	deps.BillingOrders = billing
	m, err := New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	if err := memory.InsertCallLog(ctx, api.ApiCallLog{ID: "x", BillingOrderID: "o1", Status: "succeeded", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CallLogs(ctx, api.CallLogFilter{Page: 1, PageSize: 20}); !errors.Is(err, billing.err) {
		t.Fatalf("billing error = %v, want propagation", err)
	}
}

func TestCallLogNilPortsLeaveProjectionsEmpty(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	m, err := New(memory.Deps())
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	if err := memory.InsertCallLog(ctx, api.ApiCallLog{
		ID: "n1", UserID: "u1", ChannelID: "c1", TaskID: "t1", BillingOrderID: "o1",
		Status: "succeeded", CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	page, err := m.CallLogs(ctx, api.CallLogFilter{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("items = %+v", page.Items)
	}
	entry := page.Items[0]
	if entry.ReservedMicrocredits != nil || entry.BillingStatus != nil || entry.TaskStatus != nil {
		t.Fatalf("nil ports must leave projections empty: %+v", entry)
	}
	if entry.ModelName != "" || entry.ModelCode != "" {
		t.Fatalf("nil model-name port must leave model projection empty: %+v", entry)
	}
	detail, err := m.CallLogByID(ctx, "n1")
	if err != nil {
		t.Fatal(err)
	}
	if detail.TaskStatus != nil || detail.MediaStage != nil || detail.ProviderStatus != nil || detail.PollCount != nil {
		t.Fatalf("nil task port must leave facts empty: %+v", detail)
	}
	if detail.ModelName != "" || detail.ModelCode != "" {
		t.Fatalf("nil model-name port must leave detail model projection empty: %+v", detail)
	}
	if detail.UpstreamBaseURL != "" {
		t.Fatalf("unknown channel must leave upstream URL empty: %q", detail.UpstreamBaseURL)
	}
}

func TestCallLogModelNameProjectionBatch(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	models := &fakeModelNameReader{projections: map[string]api.ModelNameProjection{
		"m1": {ID: "m1", Code: "code-a", Name: "Alpha"},
		"m2": {ID: "m2", Code: "code-b", Name: "Beta"},
	}}
	deps := memory.Deps()
	deps.ModelNames = models
	m, err := New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}

	base := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	seed := []api.ApiCallLog{
		{ID: "p1", Model: "m1", Status: "succeeded", CreatedAt: base},
		{ID: "p2", Model: "m1", Status: "succeeded", CreatedAt: base.Add(time.Hour)},
		{ID: "p3", Model: "m2", Status: "succeeded", CreatedAt: base.Add(2 * time.Hour)},
		{ID: "p4", Model: "ghost", Status: "failed", CreatedAt: base.Add(3 * time.Hour)},
	}
	for _, entry := range seed {
		if err := memory.InsertCallLog(ctx, entry); err != nil {
			t.Fatal(err)
		}
	}

	page, err := m.CallLogs(ctx, api.CallLogFilter{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if models.calls != 1 {
		t.Fatalf("model-name batch calls = %d, want 1", models.calls)
	}
	byID := map[string]api.ApiCallLog{}
	for _, entry := range page.Items {
		byID[entry.ID] = entry
	}

	p1 := byID["p1"]
	if p1.ModelName != "Alpha" || p1.ModelCode != "code-a" {
		t.Fatalf("p1 model projection = %q %q", p1.ModelName, p1.ModelCode)
	}
	p2 := byID["p2"]
	if p2.ModelName != "Alpha" || p2.ModelCode != "code-a" {
		t.Fatalf("p2 model projection = %q %q", p2.ModelName, p2.ModelCode)
	}
	p3 := byID["p3"]
	if p3.ModelName != "Beta" || p3.ModelCode != "code-b" {
		t.Fatalf("p3 model projection = %q %q", p3.ModelName, p3.ModelCode)
	}
	// An unmatched id leaves both fields empty; the projection never fabricates a name.
	p4 := byID["p4"]
	if p4.ModelName != "" || p4.ModelCode != "" {
		t.Fatalf("unmatched model must stay empty: %+v", p4)
	}

	// The detail axis projects the same batch read once per call.
	detail, err := m.CallLogByID(ctx, "p3")
	if err != nil {
		t.Fatal(err)
	}
	if detail.ModelName != "Beta" || detail.ModelCode != "code-b" {
		t.Fatalf("detail model projection = %q %q", detail.ModelName, detail.ModelCode)
	}
	if models.calls != 2 {
		t.Fatalf("model-name batch calls after detail = %d, want 2", models.calls)
	}
}

func TestCallLogModelNamePortErrorPropagates(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	models := &fakeModelNameReader{err: errors.New("catalog down")}
	deps := memory.Deps()
	deps.ModelNames = models
	m, err := New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	if err := memory.InsertCallLog(ctx, api.ApiCallLog{
		ID: "x1", Model: "m1", Status: "succeeded", CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CallLogs(ctx, api.CallLogFilter{Page: 1, PageSize: 20}); !errors.Is(err, models.err) {
		t.Fatalf("list model-name error = %v, want propagation", err)
	}
	if _, err := m.CallLogByID(ctx, "x1"); !errors.Is(err, models.err) {
		t.Fatalf("detail model-name error = %v, want propagation", err)
	}
}

func TestCallLogDetailProjectsTaskFactsAndDesensitizedURL(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	tasks := &fakeTaskFactsReader{facts: map[string]api.TaskCallLogFacts{
		"t1": {TaskStatus: "succeeded", MediaStage: "render", ProviderStatus: "done", PollCount: 3},
	}}
	// The stored base URL carries credentials in userinfo; the admin read axis
	// must project only a desensitized scheme + host (+ path) URL.
	stub := stubChannelStore{Store: memory, channel: api.Channel{
		ID: "c1", Scope: api.ScopeSystem, Enabled: true,
		BaseURL: "https://user:pass@api.example.com/v1?token=secret#frag",
	}}
	deps := memory.Deps()
	deps.Store = stub
	deps.TaskFacts = tasks
	m, err := New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}

	if err := memory.InsertCallLog(ctx, api.ApiCallLog{
		ID: "d1", UserID: "u1", ChannelID: "c1", TaskID: "t1", Status: "succeeded", CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	detail, err := m.CallLogByID(ctx, "d1")
	if err != nil {
		t.Fatal(err)
	}
	if tasks.calls != 1 {
		t.Fatalf("task facts batch calls = %d, want 1", tasks.calls)
	}
	if detail.TaskStatus == nil || *detail.TaskStatus != "succeeded" {
		t.Fatalf("taskStatus = %+v", detail.TaskStatus)
	}
	if detail.MediaStage == nil || *detail.MediaStage != "render" {
		t.Fatalf("mediaStage = %+v", detail.MediaStage)
	}
	if detail.ProviderStatus == nil || *detail.ProviderStatus != "done" {
		t.Fatalf("providerStatus = %+v", detail.ProviderStatus)
	}
	if detail.PollCount == nil || *detail.PollCount != 3 {
		t.Fatalf("pollCount = %+v", detail.PollCount)
	}
	if detail.UpstreamBaseURL != "https://api.example.com/v1" {
		t.Fatalf("upstream base URL = %q, credentials/query/fragment must be stripped", detail.UpstreamBaseURL)
	}
	if stringsContains(detail.UpstreamBaseURL, "pass") || stringsContains(detail.UpstreamBaseURL, "secret") {
		t.Fatalf("upstream URL leaks credentials: %q", detail.UpstreamBaseURL)
	}
}

func TestCallLogTaskFactsPortErrorPropagates(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	tasks := &fakeTaskFactsReader{err: errors.New("task down")}
	deps := memory.Deps()
	deps.TaskFacts = tasks
	m, err := New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	if err := memory.InsertCallLog(ctx, api.ApiCallLog{ID: "x1", TaskID: "t1", Status: "succeeded", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CallLogByID(ctx, "x1"); !errors.Is(err, tasks.err) {
		t.Fatalf("task facts error = %v, want propagation", err)
	}
}

func TestCallLogWindowValidationAcrossListStats(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	m, err := New(memory.Deps())
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	now := time.Now().UTC()
	wide := api.CallLogFilter{From: now.Add(-400 * 24 * time.Hour), To: now}
	if _, err := m.CallLogs(ctx, wide); !errors.Is(err, api.ErrInvalidCallLog) {
		t.Fatalf("list wide window = %v, want ErrInvalidCallLog", err)
	}
	if _, err := m.CallLogStats(ctx, wide); !errors.Is(err, api.ErrInvalidCallLog) {
		t.Fatalf("stats wide window = %v, want ErrInvalidCallLog", err)
	}
	exact := api.CallLogFilter{From: now.Add(-api.CallLogMaxWindow), To: now}
	if _, err := m.CallLogs(ctx, exact); err != nil {
		t.Fatalf("exactly 366-day list window = %v", err)
	}
	if _, err := m.CallLogStats(ctx, exact); err != nil {
		t.Fatalf("exactly 366-day stats window = %v", err)
	}
}

func TestCallLogAnalyticsSharesWindowValidation(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	store := &stubAnalyticsStore{Store: memory}
	deps := memory.Deps()
	deps.Store = store
	m, err := New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	now := time.Now().UTC()
	wide := api.CallLogFilter{From: now.Add(-400 * 24 * time.Hour), To: now}
	if _, err := m.CallLogAnalytics(ctx, wide); !errors.Is(err, api.ErrInvalidCallLog) {
		t.Fatalf("analytics wide window = %v, want ErrInvalidCallLog", err)
	}
	if store.called {
		t.Fatal("wide window must not reach the analytics store")
	}
	exact := api.CallLogFilter{From: now.Add(-api.CallLogMaxWindow), To: now}
	if _, err := m.CallLogAnalytics(ctx, exact); err != nil {
		t.Fatalf("exactly 366-day analytics window = %v", err)
	}
	if !store.called {
		t.Fatal("valid window must reach the analytics store")
	}
}

func TestNormalizeCallLogWindowDefaultAndBounds(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

	from, to, err := normalizeCallLogWindow(time.Time{}, time.Time{}, now)
	if err != nil {
		t.Fatal(err)
	}
	if !to.Equal(now) {
		t.Fatalf("to = %v, want %v", to, now)
	}
	if want := now.Add(-api.CallLogDefaultWindow); !from.Equal(want) {
		t.Fatalf("from = %v, want %v", from, want)
	}

	if _, _, err := normalizeCallLogWindow(now.Add(-api.CallLogMaxWindow), now, now); err != nil {
		t.Fatalf("exactly 366-day window = %v", err)
	}
	if _, _, err := normalizeCallLogWindow(now.Add(-api.CallLogMaxWindow).Add(-time.Hour), now, now); !errors.Is(err, api.ErrInvalidCallLog) {
		t.Fatalf("over-bound window = %v, want ErrInvalidCallLog", err)
	}
	if _, _, err := normalizeCallLogWindow(now, now.Add(-time.Hour), now); !errors.Is(err, api.ErrInvalidCallLog) {
		t.Fatalf("reversed window = %v, want ErrInvalidCallLog", err)
	}
}

func TestDisplayBaseURLStripsCredentialsAndParts(t *testing.T) {
	cases := map[string]string{
		"https://user:pass@host.example.com/v1?token=abc#frag": "https://host.example.com/v1",
		"https://host.example.com":                             "https://host.example.com",
		"https://host.example.com/path?x=1":                    "https://host.example.com/path",
		"":                                                     "",
		"://not-a-url":                                         "",
	}
	for raw, want := range cases {
		if got := displayBaseURL(raw); got != want {
			t.Fatalf("displayBaseURL(%q) = %q, want %q", raw, got, want)
		}
	}
}

func stringsContains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
