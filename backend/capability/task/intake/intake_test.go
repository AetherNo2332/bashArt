package intake

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/task/api"
	internalrules "bashart/backend/capability/task/intake/internal"
	"bashart/backend/foundation/identity"
	"bashart/backend/foundation/tx"
)

type checkResponse struct {
	handle api.Handle
	ok     bool
	err    error
}

type fakeStore struct {
	existing       api.Handle
	found          bool
	checkErr       error
	checkResponses []checkResponse
	checkCalls     int
	inserts        int
	lastDraft      api.Draft
	lastTxn        tx.Tx
	insertErr      error
	activeCount    int
	activeErr      error
	activeCalls    int
}

func (s *fakeStore) CheckIdempotency(context.Context, string, string) (api.Handle, bool, error) {
	s.checkCalls++
	if n := len(s.checkResponses); n > 0 {
		index := s.checkCalls - 1
		if index >= n {
			index = n - 1
		}
		response := s.checkResponses[index]
		return response.handle, response.ok, response.err
	}
	return s.existing, s.found, s.checkErr
}

func (s *fakeStore) InsertSubmitted(_ context.Context, txn tx.Tx, draft api.Draft) error {
	s.inserts++
	s.lastDraft = draft
	s.lastTxn = txn
	if s.insertErr != nil {
		return s.insertErr
	}
	return nil
}

func (s *fakeStore) InsertControlTask(_ context.Context, draft api.Draft) error {
	s.inserts++
	s.lastDraft = draft
	if s.insertErr != nil {
		return s.insertErr
	}
	return nil
}

func (s *fakeStore) ActiveCount(context.Context, string) (int, error) {
	s.activeCalls++
	return s.activeCount, s.activeErr
}

// fakeLimits is the active task ceiling source (task policy active_task_limit).
type fakeLimits struct {
	limit int
	err   error
	calls int
}

func (l *fakeLimits) ActiveTaskLimit(context.Context) (int, error) {
	l.calls++
	if l.err != nil {
		return 0, l.err
	}
	return l.limit, nil
}

type fakeAuthorizer struct {
	calls          int
	err            error
	grant          *api.TaskControlGrant
	now            time.Time
	lastCapability string
}

func (a *fakeAuthorizer) Authorize(_ context.Context, principal api.Principal, _ string, _ api.Target, _, _, capability string) (api.TaskControlGrant, error) {
	a.calls++
	a.lastCapability = capability
	if a.err != nil {
		return api.TaskControlGrant{}, a.err
	}
	if a.grant != nil {
		return *a.grant, nil
	}
	return api.TaskControlGrant{ID: "grant-1", ExpiresAt: a.now.Add(time.Hour), Subject: principal.UserID,
		OwnerUserID: principal.UserID, Capabilities: []identity.Capability{"write"}}, nil
}

type fakePreparer struct {
	calls        int
	err          error
	out          api.Prepared
	afterPrepare func()
}

func fullReserve() api.ReserveSnapshot {
	return api.ReserveSnapshot{
		Capability: "image", BillingMode: "fixed", Microcredits: 1000,
		Model: "mock-image", LogicalModelID: "model-1", ChannelID: "channel-1", ChannelModelID: "cm-1",
		ChargeLimitSet: true, ChargeLimitMicrocredits: 1000, MultiplierBPS: 10000,
		PriceTierID: "tier-1", PriceTierVersion: 3, UserGroup: "default", PriceCurrency: "CNY",
		CurrencyRateMicrocredits: 10000, VideoFormulaTokens: 7, ReferenceVideoDurationMillis: 5000,
		ReferenceVideoPixels: 1280, InputTokenPriceMicrocredits: 11, OutputTokenPriceMicrocredits: 22,
		CachedTokenPriceMicrocredits: 3, CacheWriteTokenPriceMicrocredits: 4, UnitPriceMicrocredits: 5,
	}
}

func fakePrepared() api.Prepared {
	reserve := fullReserve()
	return api.Prepared{
		TaskType: "canvas_image", Capability: "image", Operation: "text_to_image",
		LogicalModelID: "model-1", LogicalModelRevisionID: "rev-1", RouteID: "route-1",
		ChannelModelID: "cm-1", ChannelID: "channel-1", Model: "mock-image", Protocol: "image.openai",
		InputJSON:          json.RawMessage(`{"prompt":"hello token=sk-secret-token-123","api_key":"hidden"}`),
		PlanJSON:           json.RawMessage(`{"authorization":"Bearer supersecret"}`),
		ChargeMicrocredits: reserve.Microcredits, MultiplierBPS: reserve.MultiplierBPS, Reserve: reserve,
	}
}

func (p *fakePreparer) Prepare(context.Context, api.PrepareRequest) (api.Prepared, error) {
	p.calls++
	if p.afterPrepare != nil {
		p.afterPrepare()
	}
	if p.err != nil {
		return api.Prepared{}, p.err
	}
	if p.out.ChargeMicrocredits == 0 && p.out.Reserve.Microcredits == 0 && p.out.TaskType == "" {
		return fakePrepared(), nil
	}
	out := p.out
	if out.ChargeMicrocredits == 0 {
		out.ChargeMicrocredits = out.Reserve.Microcredits
	}
	if out.MultiplierBPS == 0 {
		out.MultiplierBPS = out.Reserve.MultiplierBPS
	}
	return out, nil
}

type fakeTx struct{}

func (fakeTx) Exec(context.Context, string, ...any) (int64, error) {
	return 0, errors.New("unused fake tx exec")
}
func (fakeTx) Query(context.Context, string, ...any) (tx.Rows, error) {
	return nil, errors.New("unused fake tx query")
}

type fakeBilling struct {
	reserveCalls int
	thenCalls    int
	lastRequest  api.OrderReserveRequest
	reserveErr   error
	skipThen     bool
	replayOrder  string
	returnOrder  string
	override     func(ctx context.Context, request api.OrderReserveRequest, then func(tx.Tx) error) (string, bool, error)
}

func (b *fakeBilling) Reserve(ctx context.Context, request api.OrderReserveRequest, then func(tx.Tx) error) (string, bool, error) {
	b.reserveCalls++
	b.lastRequest = request
	if b.override != nil {
		return b.override(ctx, request, then)
	}
	if b.reserveErr != nil {
		return "", false, b.reserveErr
	}
	if b.skipThen {
		return b.replayOrder, false, nil
	}
	b.thenCalls++
	if err := then(fakeTx{}); err != nil {
		return "", true, err
	}
	if b.returnOrder != "" {
		return b.returnOrder, true, nil
	}
	return request.OrderID, true, nil
}

type fakeWake struct {
	calls int
	err   error
}

func (w *fakeWake) Wake(context.Context, string) error { w.calls++; return w.err }

type intakeFakes struct {
	svc     *T
	store   *fakeStore
	auth    *fakeAuthorizer
	prep    *fakePreparer
	billing *fakeBilling
	wake    *fakeWake
	limits  *fakeLimits
	now     time.Time
}

func intakeFixture(t *testing.T) *intakeFakes {
	t.Helper()
	store := &fakeStore{}
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	auth := &fakeAuthorizer{now: now}
	prep := &fakePreparer{}
	billing := &fakeBilling{}
	wake := &fakeWake{}
	limits := &fakeLimits{limit: api.DefaultActiveTaskLimit}
	seq := 0
	svc, err := New(Deps{
		Store: store, Authorizer: auth, Preparer: prep, Billing: billing, Wake: wake, Limits: limits,
		Now:   func() time.Time { return now },
		NewID: func() (string, error) { seq++; return "id-" + string(rune('0'+seq)), nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return &intakeFakes{svc: svc, store: store, auth: auth, prep: prep, billing: billing, wake: wake,
		limits: limits, now: now}
}

func intakePrincipal() api.Principal {
	return api.Principal{UserID: "user-1", OwnerKind: "user", Actor: "user", Capabilities: []identity.Capability{"write"}}
}

func intakeSubmission() api.Submission {
	return api.Submission{
		Target: api.Target{Kind: "workbench", ID: "user-1"}, ConsumerKind: "workbench",
		IdempotencyKey: "idem-1", Intent: api.Intent{Capability: "image", Model: "image-logical", Prompt: "a cat"},
	}
}

func reserveRequestSnapshot(request api.OrderReserveRequest) api.ReserveSnapshot {
	return api.ReserveSnapshot{
		Capability: request.Capability, BillingMode: request.BillingMode, Microcredits: request.Microcredits,
		Model: request.Model, LogicalModelID: request.LogicalModelID, ChannelID: request.ChannelID,
		ChannelModelID: request.ChannelModelID, Quantity: request.Quantity,
		Resolution: request.Resolution, VideoSeconds: request.VideoSeconds,
		ChargeLimitSet: request.ChargeLimitSet, ChargeLimitMicrocredits: request.ChargeLimitMicrocredits,
		MultiplierBPS: request.MultiplierBPS, PriceTierID: request.PriceTierID, PriceTierVersion: request.PriceTierVersion,
		UserGroup: request.UserGroup, PriceCurrency: request.PriceCurrency,
		CurrencyRateMicrocredits: request.CurrencyRateMicrocredits, VideoFormulaTokens: request.VideoFormulaTokens,
		ReferenceVideoDurationMillis:     request.ReferenceVideoDurationMillis,
		ReferenceVideoPixels:             request.ReferenceVideoPixels,
		InputTokenPriceMicrocredits:      request.InputTokenPriceMicrocredits,
		OutputTokenPriceMicrocredits:     request.OutputTokenPriceMicrocredits,
		CachedTokenPriceMicrocredits:     request.CachedTokenPriceMicrocredits,
		CacheWriteTokenPriceMicrocredits: request.CacheWriteTokenPriceMicrocredits,
		UnitPriceMicrocredits:            request.UnitPriceMicrocredits,
	}
}

func TestSubmit_CommitsInsideReserveCallbackAndProtectsSecrets(t *testing.T) {
	f := intakeFixture(t)
	handle, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission())
	if err != nil {
		t.Fatal(err)
	}
	if f.auth.calls != 1 || f.prep.calls != 1 || f.store.checkCalls != 1 || f.billing.reserveCalls != 1 ||
		f.billing.thenCalls != 1 || f.store.inserts != 1 || f.wake.calls != 1 {
		t.Fatalf("calls auth=%d prep=%d check=%d reserve=%d then=%d inserts=%d wake=%d",
			f.auth.calls, f.prep.calls, f.store.checkCalls, f.billing.reserveCalls, f.billing.thenCalls,
			f.store.inserts, f.wake.calls)
	}
	if f.auth.lastCapability != identityWriteCapability {
		t.Fatalf("authorizer received capability %q, want identity permission %q",
			f.auth.lastCapability, identityWriteCapability)
	}
	if handle.TaskID != "id-1" || handle.OrderID != "id-2" || handle.Status != "queued" || handle.Replayed {
		t.Fatalf("handle = %+v", handle)
	}
	draft := f.store.lastDraft
	if draft.TaskID != handle.TaskID || draft.OrderID != handle.OrderID {
		t.Fatalf("draft identity = %+v", draft)
	}
	if draft.Grant.Subject != "user-1" || draft.Grant.OwnerUserID != "user-1" ||
		len(draft.Grant.Capabilities) != 1 || draft.Grant.Capabilities[0] != "write" {
		t.Fatalf("draft grant = %+v", draft.Grant)
	}
	if f.store.lastTxn == nil {
		t.Fatal("InsertSubmitted did not receive the reserve callback transaction")
	}
	if strings.Contains(string(draft.Prepared.InputJSON), "sk-secret") || strings.Contains(string(draft.Prepared.InputJSON), "hidden") {
		t.Fatalf("secret survived input redaction: %s", string(draft.Prepared.InputJSON))
	}
	if strings.Contains(string(draft.Prepared.PlanJSON), "supersecret") {
		t.Fatalf("bearer secret survived plan redaction: %s", string(draft.Prepared.PlanJSON))
	}
	request := f.billing.lastRequest
	if request.UserID != "user-1" || request.OrderID != handle.OrderID ||
		request.IdempotencyKey != "task:"+handle.TaskID {
		t.Fatalf("reserve request identity = %+v", request)
	}
	if got, want := reserveRequestSnapshot(request), fullReserve(); got != want {
		t.Fatalf("reserve snapshot fields = %+v, want %+v", got, want)
	}
	if draft.Prepared.Reserve != fullReserve() || draft.Prepared.ChargeMicrocredits != 1000 ||
		draft.Prepared.MultiplierBPS != 10000 {
		t.Fatalf("draft prepared snapshot = %+v", draft.Prepared)
	}
}

// The reserve request carries the Prepared top-level model/route facts, and the
// Prepared top-level wins over any disagreeing fact pre-filled on the snapshot.
func TestSubmit_OrderReserveRequestCarriesPreparedModelRouteFacts(t *testing.T) {
	f := intakeFixture(t)
	prepared := fakePrepared()
	// Pre-fill disagreeing facts on the snapshot; the Prepared top-level must
	// overwrite them when the snapshot is normalized.
	prepared.Reserve.Model = "stale-snapshot-model"
	prepared.Reserve.ChannelModelID = "stale-cm"
	f.prep.out = prepared
	if _, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission()); err != nil {
		t.Fatal(err)
	}
	req := f.billing.lastRequest
	if req.Model != "mock-image" || req.LogicalModelID != "model-1" ||
		req.ChannelID != "channel-1" || req.ChannelModelID != "cm-1" {
		t.Fatalf("reserve request facts = %+v", req)
	}
}

// The reserve request carries the Prepared.Reserve Quantity count fact unchanged:
// a non-zero image count reaches the billing seam, and the draft keeps it too.
func TestSubmit_OrderReserveRequestCarriesQuantity(t *testing.T) {
	f := intakeFixture(t)
	prepared := fakePrepared()
	prepared.Reserve.Quantity = 3
	f.prep.out = prepared
	if _, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission()); err != nil {
		t.Fatal(err)
	}
	req := f.billing.lastRequest
	if req.Quantity != 3 {
		t.Fatalf("reserve request quantity = %d, want 3", req.Quantity)
	}
	if draft := f.store.lastDraft; draft.Prepared.Reserve.Quantity != 3 {
		t.Fatalf("draft reserve quantity = %d, want 3", draft.Prepared.Reserve.Quantity)
	}
}

// Quantity 0 (not provided / unknown) is carried through as 0: intake does not
// default or backfill a 1.
func TestSubmit_OrderReserveRequestKeepsQuantityZeroWhenUnknown(t *testing.T) {
	f := intakeFixture(t)
	prepared := fakePrepared()
	prepared.Reserve.Quantity = 0
	f.prep.out = prepared
	if _, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission()); err != nil {
		t.Fatal(err)
	}
	req := f.billing.lastRequest
	if req.Quantity != 0 {
		t.Fatalf("reserve request quantity = %d, want 0", req.Quantity)
	}
}

// The reserve request carries the snapshot's request-side selector facts
// (Resolution, VideoSeconds) unchanged, and the draft keeps them too.
func TestSubmit_OrderReserveRequestCarriesSelectorFacts(t *testing.T) {
	f := intakeFixture(t)
	prepared := fakePrepared()
	prepared.Reserve.Resolution = "1080p"
	prepared.Reserve.VideoSeconds = 5
	f.prep.out = prepared
	if _, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission()); err != nil {
		t.Fatal(err)
	}
	req := f.billing.lastRequest
	if req.Resolution != "1080p" || req.VideoSeconds != 5 {
		t.Fatalf("reserve request selectors = resolution=%q video_seconds=%d, want 1080p/5",
			req.Resolution, req.VideoSeconds)
	}
	if draft := f.store.lastDraft; draft.Prepared.Reserve.Resolution != "1080p" ||
		draft.Prepared.Reserve.VideoSeconds != 5 {
		t.Fatalf("draft reserve selectors = %+v", draft.Prepared.Reserve)
	}
}

// Selector facts empty / 0 are carried through as empty / 0: intake does not
// fabricate a value when the preparer leaves them unknown.
func TestSubmit_OrderReserveRequestKeepsSelectorFactsZeroWhenUnknown(t *testing.T) {
	f := intakeFixture(t)
	prepared := fakePrepared()
	f.prep.out = prepared
	if _, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission()); err != nil {
		t.Fatal(err)
	}
	req := f.billing.lastRequest
	if req.Resolution != "" || req.VideoSeconds != 0 {
		t.Fatalf("reserve request selectors = resolution=%q video_seconds=%d, want empty/0",
			req.Resolution, req.VideoSeconds)
	}
}

// The unbilled control lease path must clear the whole Reserve snapshot, model
// facts included, and never reach billing.
func TestSubmitControlLease_ClearsReserveModelFacts(t *testing.T) {
	f := intakeFixture(t)
	prepared := controlPrepared()
	prepared.Model = "control-model"
	prepared.LogicalModelID = "control-logical"
	prepared.ChannelID = "control-channel"
	prepared.ChannelModelID = "control-cm"
	f.prep.out = prepared
	if _, err := f.svc.SubmitControlLease(context.Background(), intakePrincipal(), controlSubmission()); err != nil {
		t.Fatal(err)
	}
	draft := f.store.lastDraft
	if draft.Prepared.Reserve.Model != "" || draft.Prepared.Reserve.LogicalModelID != "" ||
		draft.Prepared.Reserve.ChannelID != "" || draft.Prepared.Reserve.ChannelModelID != "" ||
		draft.Prepared.Reserve.Quantity != 0 {
		t.Fatalf("control lease reserve facts = %+v", draft.Prepared.Reserve)
	}
	if f.billing.reserveCalls != 0 {
		t.Fatalf("control lease reached billing: reserve=%d", f.billing.reserveCalls)
	}
}

func TestSubmit_DeniedTargetNeverReachesPreflightOrStore(t *testing.T) {
	f := intakeFixture(t)
	f.auth.err = fmt.Errorf("%w: not your target", api.ErrDenied)
	if _, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission()); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("want ErrDenied, got %v", err)
	}
	if f.auth.calls != 1 || f.store.checkCalls != 0 || f.prep.calls != 0 || f.billing.reserveCalls != 0 ||
		f.store.inserts != 0 {
		t.Fatalf("calls auth=%d check=%d prep=%d reserve=%d inserts=%d",
			f.auth.calls, f.store.checkCalls, f.prep.calls, f.billing.reserveCalls, f.store.inserts)
	}
}

func TestSubmit_GrantMustBeCompleteAndLive(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	valid := api.TaskControlGrant{ID: "grant-1", ExpiresAt: now.Add(time.Hour), Subject: "user-1",
		OwnerUserID: "user-1", Capabilities: []identity.Capability{"write"}}
	cases := map[string]api.TaskControlGrant{
		"missing_id":           {ExpiresAt: valid.ExpiresAt, Subject: valid.Subject, Capabilities: valid.Capabilities},
		"missing_subject":      {ID: valid.ID, ExpiresAt: valid.ExpiresAt, Capabilities: valid.Capabilities},
		"missing_capabilities": {ID: valid.ID, ExpiresAt: valid.ExpiresAt, Subject: valid.Subject},
		"expired":              {ID: valid.ID, ExpiresAt: now, Subject: valid.Subject, Capabilities: valid.Capabilities},
	}
	for name, grant := range cases {
		t.Run(name, func(t *testing.T) {
			f := intakeFixture(t)
			grant := grant
			f.auth.grant = &grant
			if _, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission()); !errors.Is(err, api.ErrDenied) {
				t.Fatalf("want ErrDenied, got %v", err)
			}
			if f.store.checkCalls != 0 || f.prep.calls != 0 || f.billing.reserveCalls != 0 || f.wake.calls != 0 {
				t.Fatal("invalid grant reached replay check, preflight, billing or wake")
			}
		})
	}
}

func TestSubmit_ReplayIsAnsweredAfterAuthorizationBeforePricing(t *testing.T) {
	f := intakeFixture(t)
	f.store.found = true
	f.store.existing = api.Handle{TaskID: "original", OrderID: "order-old", Status: "queued"}
	handle, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission())
	if err != nil || handle.TaskID != "original" || !handle.Replayed {
		t.Fatalf("handle=%+v err=%v", handle, err)
	}
	if f.auth.calls != 1 || f.store.checkCalls != 1 || f.prep.calls != 0 || f.billing.reserveCalls != 0 ||
		f.store.inserts != 0 || f.wake.calls != 0 {
		t.Fatalf("calls auth=%d check=%d prep=%d reserve=%d inserts=%d wake=%d",
			f.auth.calls, f.store.checkCalls, f.prep.calls, f.billing.reserveCalls, f.store.inserts, f.wake.calls)
	}
}

// A submission is refused while the owner already holds active_task_limit
// queued or running tasks. The refusal happens before preflight, so no route is
// resolved, no price is quoted, no credit is reserved and no task row is
// written.
func TestSubmit_ActiveTaskLimitRefusesBeforePreflightAndBilling(t *testing.T) {
	f := intakeFixture(t)
	f.limits.limit = 5
	f.store.activeCount = 5
	_, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission())
	if !errors.Is(err, api.ErrActiveTaskLimitExceeded) {
		t.Fatalf("want ErrActiveTaskLimitExceeded, got %v", err)
	}
	if !strings.Contains(err.Error(), "5") {
		t.Fatalf("refusal does not carry the limit and current count: %v", err)
	}
	if f.limits.calls != 1 || f.store.activeCalls != 1 {
		t.Fatalf("limit=%d count=%d, want each read once", f.limits.calls, f.store.activeCalls)
	}
	if f.prep.calls != 0 || f.billing.reserveCalls != 0 || f.store.inserts != 0 || f.wake.calls != 0 {
		t.Fatalf("refused submission reached preflight=%d reserve=%d insert=%d wake=%d",
			f.prep.calls, f.billing.reserveCalls, f.store.inserts, f.wake.calls)
	}
}

func TestSubmit_ActiveTaskLimitMessageCarriesLimitAndCurrent(t *testing.T) {
	f := intakeFixture(t)
	f.limits.limit = 3
	f.store.activeCount = 4
	_, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission())
	if !errors.Is(err, api.ErrActiveTaskLimitExceeded) {
		t.Fatalf("want ErrActiveTaskLimitExceeded, got %v", err)
	}
	for _, want := range []string{"4", "3"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("refusal %q does not mention %q", err, want)
		}
	}
}

// A queued or running task occupies a slot until it is terminal: once it
// reaches a terminal state the same owner may submit again.
func TestSubmit_TerminalTaskReleasesTheActiveSlot(t *testing.T) {
	f := intakeFixture(t)
	f.limits.limit = 2
	f.store.activeCount = 2
	if _, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission()); !errors.Is(err, api.ErrActiveTaskLimitExceeded) {
		t.Fatalf("at-limit submission err=%v", err)
	}
	f.store.activeCount = 1
	handle, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission())
	if err != nil || handle.TaskID == "" || handle.Replayed {
		t.Fatalf("submission after a terminal task = %+v err=%v", handle, err)
	}
	if f.billing.reserveCalls != 1 || f.store.inserts != 1 || f.wake.calls != 1 {
		t.Fatalf("released slot did not commit: reserve=%d inserts=%d wake=%d",
			f.billing.reserveCalls, f.store.inserts, f.wake.calls)
	}
}

// An idempotent replay answers the already committed task: the replay must not
// be refused by the occupancy its own task contributes to.
func TestSubmit_ReplayIsNotBlockedByTheActiveTaskLimit(t *testing.T) {
	f := intakeFixture(t)
	f.limits.limit = 5
	f.store.activeCount = 5
	f.store.found = true
	f.store.existing = api.Handle{TaskID: "original", OrderID: "order-old", Status: "queued"}
	handle, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission())
	if err != nil || !handle.Replayed || handle.TaskID != "original" {
		t.Fatalf("replay handle=%+v err=%v", handle, err)
	}
	if f.store.activeCalls != 0 || f.store.inserts != 0 || f.billing.reserveCalls != 0 {
		t.Fatalf("replay read the count=%d, inserted=%d or reserved=%d",
			f.store.activeCalls, f.store.inserts, f.billing.reserveCalls)
	}
}

// An unreadable ceiling or occupancy fails closed instead of admitting the
// submission as if the account were free.
func TestSubmit_ActiveLimitReadsFailClosed(t *testing.T) {
	boom := errors.New("task count unavailable")
	f := intakeFixture(t)
	f.store.activeErr = boom
	if _, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission()); !errors.Is(err, boom) {
		t.Fatalf("count error = %v", err)
	}
	if f.prep.calls != 0 || f.billing.reserveCalls != 0 || f.store.inserts != 0 {
		t.Fatal("unreadable count reached preflight, billing or insert")
	}

	limitBoom := errors.New("task policy unavailable")
	f = intakeFixture(t)
	f.limits.err = limitBoom
	if _, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission()); !errors.Is(err, limitBoom) {
		t.Fatalf("limit error = %v", err)
	}
	if f.store.activeCalls != 0 || f.prep.calls != 0 || f.billing.reserveCalls != 0 || f.store.inserts != 0 {
		t.Fatal("unreadable limit reached the count, preflight, billing or insert")
	}
}

// The unbilled control lease path is the agent.run control submission. It is
// limited by the agent scheduler, so it neither reads nor consumes the
// per-account active task ceiling.
func TestSubmitControlLease_IgnoresTheActiveTaskLimit(t *testing.T) {
	f := intakeFixture(t)
	f.limits.limit = 1
	f.store.activeCount = 9
	f.prep.out = controlPrepared()
	handle, err := f.svc.SubmitControlLease(context.Background(), intakePrincipal(), controlSubmission())
	if err != nil || handle.TaskID == "" {
		t.Fatalf("control lease handle=%+v err=%v", handle, err)
	}
	if f.store.activeCalls != 0 || f.limits.calls != 0 {
		t.Fatalf("control lease read the active ceiling: count=%d limit=%d", f.store.activeCalls, f.limits.calls)
	}
	if f.store.inserts != 1 {
		t.Fatalf("control lease inserts = %d", f.store.inserts)
	}
}

func TestNew_RequiresLimits(t *testing.T) {
	_, err := New(Deps{
		Store: &fakeStore{}, Authorizer: &fakeAuthorizer{}, Preparer: &fakePreparer{},
		Billing: &fakeBilling{}, Wake: &fakeWake{},
		Now: func() time.Time { return time.Time{} }, NewID: func() (string, error) { return "id", nil },
	})
	if !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("missing Limits err = %v", err)
	}
}

func TestSubmit_EarlyIdempotencyErrorStopsBeforePreflight(t *testing.T) {
	f := intakeFixture(t)
	boom := errors.New("idempotency store unavailable")
	f.store.checkResponses = []checkResponse{{err: boom}}
	if _, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission()); !errors.Is(err, boom) {
		t.Fatalf("idempotency error = %v", err)
	}
	if f.prep.calls != 0 || f.billing.reserveCalls != 0 || f.wake.calls != 0 {
		t.Fatal("idempotency error reached preflight, billing or wake")
	}
}

func TestSubmit_InvalidPrincipalAndChargeCapFailClosed(t *testing.T) {
	f := intakeFixture(t)
	bad := intakePrincipal()
	bad.OwnerKind = "worker"
	if _, err := f.svc.Submit(context.Background(), bad, intakeSubmission()); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("invalid principal err=%v", err)
	}
	if f.auth.calls != 0 || f.prep.calls != 0 || f.store.inserts != 0 {
		t.Fatal("invalid principal reached another dependency")
	}
	sub := intakeSubmission()
	sub.Intent.MaxChargeMicrocredits = 10
	if _, err := f.svc.Submit(context.Background(), intakePrincipal(), sub); !errors.Is(err, api.ErrChargeLimitExceeded) {
		t.Fatalf("charge cap err=%v", err)
	}
	if f.billing.reserveCalls != 0 || f.store.inserts != 0 || f.wake.calls != 0 {
		t.Fatal("over-cap submission wrote a task or reserved credit")
	}
}

func TestSubmit_ReserveFailureRechecksIdempotencyAndNeverSwallows(t *testing.T) {
	boom := errors.New("billing reserve failed")
	existing := api.Handle{TaskID: "winner-task", OrderID: "winner-order", Status: "queued"}

	t.Run("same_fingerprint_returns_replay", func(t *testing.T) {
		f := intakeFixture(t)
		f.billing.reserveErr = boom
		f.store.checkResponses = []checkResponse{{}, {handle: existing, ok: true}}
		handle, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission())
		if err != nil || !handle.Replayed || handle.TaskID != existing.TaskID || handle.OrderID != existing.OrderID {
			t.Fatalf("handle=%+v err=%v", handle, err)
		}
		if f.store.checkCalls != 2 || f.billing.thenCalls != 0 || f.store.inserts != 0 || f.wake.calls != 0 {
			t.Fatalf("calls check=%d then=%d inserts=%d wake=%d",
				f.store.checkCalls, f.billing.thenCalls, f.store.inserts, f.wake.calls)
		}
	})

	t.Run("different_fingerprint_is_conflict", func(t *testing.T) {
		f := intakeFixture(t)
		f.billing.reserveErr = boom
		f.store.checkResponses = []checkResponse{{}, {err: api.ErrFingerprintMismatch}}
		if _, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission()); !errors.Is(err, api.ErrFingerprintMismatch) {
			t.Fatalf("want ErrFingerprintMismatch, got %v", err)
		}
		if f.wake.calls != 0 || f.store.inserts != 0 {
			t.Fatal("fingerprint conflict woke or inserted")
		}
	})

	t.Run("no_winner_returns_original_error", func(t *testing.T) {
		f := intakeFixture(t)
		f.billing.reserveErr = boom
		if _, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission()); !errors.Is(err, boom) {
			t.Fatalf("reserve error swallowed: %v", err)
		}
		if f.store.checkCalls != 2 || f.billing.thenCalls != 0 || f.store.inserts != 0 || f.wake.calls != 0 {
			t.Fatalf("calls check=%d then=%d inserts=%d wake=%d",
				f.store.checkCalls, f.billing.thenCalls, f.store.inserts, f.wake.calls)
		}
	})

	t.Run("reserve_replay_found_returns_original_handle", func(t *testing.T) {
		f := intakeFixture(t)
		f.billing.skipThen = true
		f.billing.replayOrder = existing.OrderID
		f.store.checkResponses = []checkResponse{{}, {handle: existing, ok: true}}
		handle, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission())
		if err != nil || !handle.Replayed || handle.TaskID != existing.TaskID || handle.OrderID != existing.OrderID {
			t.Fatalf("handle=%+v err=%v", handle, err)
		}
		if f.store.checkCalls != 2 || f.billing.thenCalls != 0 || f.store.inserts != 0 || f.wake.calls != 0 {
			t.Fatalf("calls check=%d then=%d inserts=%d wake=%d",
				f.store.checkCalls, f.billing.thenCalls, f.store.inserts, f.wake.calls)
		}
	})

	t.Run("reserve_replay_without_record_fails", func(t *testing.T) {
		f := intakeFixture(t)
		f.billing.skipThen = true
		f.billing.replayOrder = existing.OrderID
		if _, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission()); !errors.Is(err, api.ErrBillingUnavailable) {
			t.Fatalf("want ErrBillingUnavailable, got %v", err)
		}
		if f.wake.calls != 0 {
			t.Fatal("recordless reserve replay woke the worker")
		}
	})

	t.Run("then_insert_error_returns_original_error", func(t *testing.T) {
		f := intakeFixture(t)
		insertBoom := errors.New("task insert unique conflict")
		f.store.insertErr = insertBoom
		if _, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission()); !errors.Is(err, insertBoom) {
			t.Fatalf("Then error swallowed: %v", err)
		}
		if f.store.checkCalls != 2 || f.billing.thenCalls != 1 || f.store.inserts != 1 || f.wake.calls != 0 {
			t.Fatalf("calls check=%d then=%d inserts=%d wake=%d",
				f.store.checkCalls, f.billing.thenCalls, f.store.inserts, f.wake.calls)
		}
	})

	t.Run("then_insert_error_with_winner_returns_replay", func(t *testing.T) {
		f := intakeFixture(t)
		f.store.insertErr = errors.New("task insert unique conflict")
		f.store.checkResponses = []checkResponse{{}, {handle: existing, ok: true}}
		handle, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission())
		if err != nil || !handle.Replayed || handle.TaskID != existing.TaskID {
			t.Fatalf("handle=%+v err=%v", handle, err)
		}
		if f.wake.calls != 0 {
			t.Fatal("winning replay woke the worker")
		}
	})

	t.Run("reserve_returned_other_order_id_fails", func(t *testing.T) {
		f := intakeFixture(t)
		f.billing.returnOrder = "unexpected-order"
		if _, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission()); !errors.Is(err, api.ErrBillingUnavailable) {
			t.Fatalf("mismatched order id err=%v", err)
		}
		if f.wake.calls != 0 {
			t.Fatal("mismatched reserve order id woke the worker")
		}
	})
}

func TestSubmit_WakeFailureNeverChangesDurableOutcome(t *testing.T) {
	f := intakeFixture(t)
	f.wake.err = errors.New("wake transport down")
	handle, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission())
	if err != nil || handle.TaskID == "" || handle.Replayed {
		t.Fatalf("handle=%+v err=%v", handle, err)
	}
	if f.store.inserts != 1 || f.wake.calls != 1 {
		t.Fatalf("inserts=%d wake=%d", f.store.inserts, f.wake.calls)
	}
}

func TestQuote_NoStoreWritesAndUsesSameAuthGate(t *testing.T) {
	f := intakeFixture(t)
	quote, err := f.svc.Quote(context.Background(), intakePrincipal(),
		api.Target{Kind: "workbench", ID: "user-1"},
		api.Intent{Capability: "image", Model: "image-logical", Prompt: "a cat"})
	if err != nil || quote.AmountMicrocredits != 1000 || quote.MultiplierBPS != 10000 {
		t.Fatalf("quote=%+v err=%v", quote, err)
	}
	if f.auth.calls != 1 || f.prep.calls != 1 || f.store.checkCalls != 0 || f.billing.reserveCalls != 0 ||
		f.store.inserts != 0 || f.wake.calls != 0 {
		t.Fatalf("calls auth=%d prep=%d check=%d reserve=%d inserts=%d wake=%d",
			f.auth.calls, f.prep.calls, f.store.checkCalls, f.billing.reserveCalls, f.store.inserts, f.wake.calls)
	}
	if f.auth.lastCapability != identityWriteCapability {
		t.Fatalf("quote authorizer received capability %q, want %q", f.auth.lastCapability, identityWriteCapability)
	}
	f.auth.err = fmt.Errorf("%w: denied", api.ErrDenied)
	if _, err := f.svc.Quote(context.Background(), intakePrincipal(),
		api.Target{Kind: "workbench", ID: "user-1"},
		api.Intent{Capability: "image", Model: "image-logical", Prompt: "a cat"}); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("quote denied err=%v", err)
	}
	if f.prep.calls != 1 {
		t.Fatal("denied quote reached pricing")
	}
}

func TestTypeForCapability_IsSingleNamingRule(t *testing.T) {
	if TypeForCapability("image") != "canvas_image" || TypeForCapability(" VIDEO ") != "canvas_video" {
		t.Fatal("task type mapping drifted")
	}
	if TypeForCapability("agent.run") != "agent_run" || TypeForCapability("agent.model_step") != "agent_model_step" {
		t.Fatal("frozen agent task type mapping drifted")
	}
	if TypeForCapability("custom") != "" {
		t.Fatal("unknown capability must not receive a fabricated task type")
	}
}

func controlSubmission() api.Submission {
	return api.Submission{
		Target: api.Target{Kind: "agent", ID: "user-1"}, ConsumerKind: "agent",
		BusinessRef: "run-1", IdempotencyKey: "agent.run:run-1",
		Intent: api.Intent{Capability: "agent.run"},
	}
}

func controlPrepared() api.Prepared {
	return api.Prepared{TaskType: "agent_run", Capability: "agent.run", Operation: "run",
		InputJSON: json.RawMessage(`{"run_id":"run-1","options":{"note":"token=sk-secret-token-123"}}`),
		PlanJSON:  json.RawMessage(`{"kind":"control_lease"}`),
		Unbilled:  true}
}

func TestSubmitControlLease_CommitsWithoutBillingAndRedactsSecrets(t *testing.T) {
	f := intakeFixture(t)
	f.prep.out = controlPrepared()
	handle, err := f.svc.SubmitControlLease(context.Background(), intakePrincipal(), controlSubmission())
	if err != nil {
		t.Fatal(err)
	}
	if handle.TaskID == "" || handle.Status != "queued" || handle.OrderID != "" || handle.Replayed {
		t.Fatalf("handle = %+v", handle)
	}
	if f.auth.calls != 1 || f.prep.calls != 1 || f.store.checkCalls != 1 || f.store.inserts != 1 || f.wake.calls != 1 {
		t.Fatalf("calls auth=%d prep=%d check=%d inserts=%d wake=%d", f.auth.calls, f.prep.calls,
			f.store.checkCalls, f.store.inserts, f.wake.calls)
	}
	if f.auth.lastCapability != identityWriteCapability {
		t.Fatalf("control lease authorizer received capability %q, want %q",
			f.auth.lastCapability, identityWriteCapability)
	}
	if f.billing.reserveCalls != 0 || f.billing.thenCalls != 0 {
		t.Fatalf("control lease reached billing: reserve=%d then=%d", f.billing.reserveCalls, f.billing.thenCalls)
	}
	draft := f.store.lastDraft
	if draft.OrderID != "" || !draft.Prepared.Unbilled || draft.Prepared.Reserve.Microcredits != 0 {
		t.Fatalf("control draft = %+v", draft)
	}
	if strings.Contains(string(draft.Prepared.InputJSON), "sk-secret-token-123") {
		t.Fatalf("secret survived control lease redaction: %s", string(draft.Prepared.InputJSON))
	}
}

func TestSubmitControlLease_RefusesPricedOrUndeclaredPlans(t *testing.T) {
	t.Run("priced plan", func(t *testing.T) {
		f := intakeFixture(t)
		if _, err := f.svc.SubmitControlLease(context.Background(), intakePrincipal(), controlSubmission()); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("priced control plan err=%v", err)
		}
		if f.store.inserts != 0 || f.billing.reserveCalls != 0 || f.wake.calls != 0 {
			t.Fatal("priced control plan wrote or billed")
		}
	})
	t.Run("unbilled plan with a price", func(t *testing.T) {
		f := intakeFixture(t)
		prepared := controlPrepared()
		prepared.ChargeMicrocredits = 5
		f.prep.out = prepared
		if _, err := f.svc.SubmitControlLease(context.Background(), intakePrincipal(), controlSubmission()); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("priced unbilled plan err=%v", err)
		}
		if f.store.inserts != 0 {
			t.Fatal("plan carrying a price was inserted as a control lease")
		}
	})
}

func TestSubmit_RefusesUnbilledControlPlanOnPaidPath(t *testing.T) {
	f := intakeFixture(t)
	f.prep.out = controlPrepared()
	if _, err := f.svc.Submit(context.Background(), intakePrincipal(), controlSubmission()); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("unbilled plan on paid path err=%v", err)
	}
	if f.store.inserts != 0 || f.billing.reserveCalls != 0 || f.wake.calls != 0 {
		t.Fatal("unbilled plan on paid path wrote or billed")
	}
}

func TestValidateIntent_AgentCapabilities(t *testing.T) {
	if err := internalrules.ValidateIntent(api.Intent{Capability: "agent.run"}); err != nil {
		t.Fatalf("agent.run intent rejected: %v", err)
	}
	if err := internalrules.ValidateIntent(api.Intent{Capability: "agent.model_step", Model: "text-logical"}); err != nil {
		t.Fatalf("agent.model_step intent rejected: %v", err)
	}
	if err := internalrules.ValidateIntent(api.Intent{Capability: "agent.model_step"}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("agent.model_step without a model err=%v", err)
	}
	if err := internalrules.ValidateIntent(api.Intent{Capability: "custom"}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("unknown capability err=%v", err)
	}
}

// Only an explicit taskapi.ErrDenied refusal is wrapped as a denial. Every other
// authorizer failure (notably an identity persistence outage) is returned
// unchanged so callers can still recognise it and surface "unavailable".
func TestIntake_AuthorizerFailureOtherThanDeniedIsPreserved(t *testing.T) {
	unavailable := errors.New("identity store unavailable")
	cases := []struct {
		name string
		call func(*intakeFakes) error
	}{
		{name: "submit", call: func(f *intakeFakes) error {
			_, err := f.svc.Submit(context.Background(), intakePrincipal(), intakeSubmission())
			return err
		}},
		{name: "submit_control_lease", call: func(f *intakeFakes) error {
			_, err := f.svc.SubmitControlLease(context.Background(), intakePrincipal(), controlSubmission())
			return err
		}},
		{name: "quote", call: func(f *intakeFakes) error {
			_, err := f.svc.Quote(context.Background(), intakePrincipal(),
				api.Target{Kind: "workbench", ID: "user-1"},
				api.Intent{Capability: "image", Model: "image-logical", Prompt: "a cat"})
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := intakeFixture(t)
			f.auth.err = unavailable
			err := tc.call(f)
			if !errors.Is(err, unavailable) {
				t.Fatalf("original authorizer failure was not preserved: %v", err)
			}
			if errors.Is(err, api.ErrDenied) {
				t.Fatalf("authorizer failure was folded into ErrDenied: %v", err)
			}
			if f.auth.calls != 1 || f.auth.lastCapability != identityWriteCapability {
				t.Fatalf("authorizer calls=%d capability=%q", f.auth.calls, f.auth.lastCapability)
			}
			if f.prep.calls != 0 || f.store.checkCalls != 0 || f.store.inserts != 0 || f.billing.reserveCalls != 0 {
				t.Fatalf("failed authorization reached preflight or writes: prep=%d check=%d inserts=%d reserve=%d",
					f.prep.calls, f.store.checkCalls, f.store.inserts, f.billing.reserveCalls)
			}
		})
	}
}
