// Package contracttest runs the identity capability contract against any
// implementation. It depends only on api/ plus an in-memory implementation of
// every port, so the fact that the fakes fit in this file is itself the evidence
// that the contract exposes ports and not a database handle.
package contracttest

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/outbound"
)

// Deps aliases the capability dependency statement for consumers: the contract
// test may not force a caller to name api/deps.go directly (G3), so it speaks
// this alias instead.
type Deps = api.Deps

// Bundle is the surface a consumer tests: the exposed contracts of the capability.
type Bundle struct {
	Accounts   api.Authenticator
	Principals api.PrincipalIssuer
	Authorizer api.TargetAuthorizer
	Grants     api.WorkerGrantManager
	Directory  api.DirectoryReader
	Activity   api.ActivityMetricsReader
	Overview   api.UserOverviewReader
}

// Run exercises every contract method with one positive and one decisive
// negative case. The consumer calls it from its own test:
//
//	contracttest.Run(t, func(deps api.Deps) (contracttest.Bundle, error) {
//		module, err := identity.New(deps)
//		...
//	})
func Run(t *testing.T, newBundle func(Deps) (Bundle, error)) {
	t.Helper()
	ctx := context.Background()

	t.Run("register_then_resolve_principal", func(t *testing.T) {
		bundle, fixture := newModule(t, newBundle)
		account, err := bundle.Accounts.Register(ctx, "alice", "alice@example.com", "correct-horse", "Alice")
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		if account.Token == "" || account.UserID == "" {
			t.Fatalf("session = %+v", account)
		}
		if !account.Cookie.Secure || !account.Cookie.HttpOnly {
			t.Fatalf("cookie policy = %+v", account.Cookie)
		}
		principal, err := bundle.Principals.ResolveSession(ctx, account.Token)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if principal.UserID != account.UserID || principal.OwnerKind != "user" || principal.Status != "active" {
			t.Fatalf("principal = %+v", principal)
		}
		if fixture.userRole(account.UserID) != "admin" {
			t.Fatalf("first account role = %q, want admin", fixture.userRole(account.UserID))
		}
		if _, err := bundle.Principals.ResolveSession(ctx, "forged-token"); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("forged token = %v", err)
		}
	})

	t.Run("login_rejects_a_wrong_password_uniformly", func(t *testing.T) {
		bundle, _ := newModule(t, newBundle)
		if _, err := bundle.Accounts.Register(ctx, "bob", "bob@example.com", "correct-horse", ""); err != nil {
			t.Fatalf("register: %v", err)
		}
		if _, err := bundle.Accounts.Login(ctx, "bob", "wrong-horse", api.RequestFingerprint{}); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("wrong password = %v", err)
		}
		if _, err := bundle.Accounts.Login(ctx, "nobody", "correct-horse", api.RequestFingerprint{}); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("unknown account = %v", err)
		}
		if _, err := bundle.Accounts.Login(ctx, "bob", "correct-horse", api.RequestFingerprint{}); err != nil {
			t.Fatalf("correct password: %v", err)
		}
	})

	t.Run("change_password_revokes_every_previous_session", func(t *testing.T) {
		bundle, _ := newModule(t, newBundle)
		first, err := bundle.Accounts.Register(ctx, "carol", "carol@example.com", "correct-horse", "")
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		second, err := bundle.Accounts.Login(ctx, "carol", "correct-horse", api.RequestFingerprint{})
		if err != nil {
			t.Fatalf("login: %v", err)
		}
		fresh, err := bundle.Accounts.ChangePassword(ctx, first.UserID, "correct-horse", "different-horse")
		if err != nil {
			t.Fatalf("change password: %v", err)
		}
		for _, stale := range []string{first.Token, second.Token} {
			if _, err := bundle.Principals.ResolveSession(ctx, stale); !errors.Is(err, api.ErrUnauthenticated) {
				t.Fatalf("stale session still resolves: %v", err)
			}
		}
		if _, err := bundle.Principals.ResolveSession(ctx, fresh.Token); err != nil {
			t.Fatalf("fresh session: %v", err)
		}
		if _, err := bundle.Accounts.Login(ctx, "carol", "correct-horse", api.RequestFingerprint{}); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("old password still works: %v", err)
		}
	})

	t.Run("authorizer_allows_own_target_and_denies_cross_owner", func(t *testing.T) {
		bundle, _ := newModule(t, newBundle)
		// The first account is the administrator; the second one is a plain user,
		// so the escalation case is a real escalation.
		if _, err := bundle.Accounts.Register(ctx, "root", "root@example.com", "correct-horse", ""); err != nil {
			t.Fatalf("seed admin: %v", err)
		}
		account, err := bundle.Accounts.Register(ctx, "dave", "dave@example.com", "correct-horse", "")
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		principal, err := bundle.Principals.ResolveSession(ctx, account.Token)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if err := bundle.Authorizer.Authorize(ctx, principal,
			api.AccessRequest{Kind: "run", Capability: "read", Owners: []string{principal.UserID}}); err != nil {
			t.Fatalf("legal access denied: %v", err)
		}
		for _, bad := range []api.AccessRequest{
			{Kind: "run", Capability: "read", Owners: []string{"someone-else"}},
			{Kind: "run", Capability: "admin", Owners: []string{principal.UserID}},
			{Kind: "unregistered", Capability: "read", Owners: []string{principal.UserID}},
		} {
			if err := bundle.Authorizer.Authorize(ctx, principal, bad); !errors.Is(err, api.ErrDenied) {
				t.Fatalf("bad request %+v = %v", bad, err)
			}
		}
	})

	t.Run("control_grant_binds_target_epoch_and_revocation", func(t *testing.T) {
		bundle, _ := newModule(t, newBundle)
		if _, err := bundle.Accounts.Register(ctx, "root", "root@example.com", "correct-horse", ""); err != nil {
			t.Fatalf("seed admin: %v", err)
		}
		account, err := bundle.Accounts.Register(ctx, "frank", "frank@example.com", "correct-horse", "")
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		principal, err := bundle.Principals.ResolveSession(ctx, account.Token)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		expected := api.AccessRequest{
			Kind: "run", Capability: "write", Owners: []string{principal.UserID},
			TargetID: "run-7", OwnerUserID: principal.UserID, Epoch: 3,
			Capabilities: []api.Capability{"read", "write"},
		}
		grant, err := bundle.Authorizer.IssueControlGrant(ctx, principal, expected)
		if err != nil {
			t.Fatalf("issue control grant: %v", err)
		}
		if grant.ID == "" || grant.Token == "" || grant.Subject != principal.UserID || grant.OwnerUserID != principal.UserID ||
			grant.TargetKind != "run" || grant.TargetID != "run-7" || grant.Epoch != 3 || grant.IssuedAt.IsZero() {
			t.Fatalf("grant binding = %+v", grant)
		}
		if lifetime := grant.ExpiresAt.Sub(grant.IssuedAt); lifetime != 24*time.Hour {
			t.Fatalf("control grant lifetime = %s, want 24h", lifetime)
		}
		claims, err := bundle.Authorizer.VerifyControlGrant(ctx, grant.Token, expected)
		if err != nil {
			t.Fatalf("verify control grant: %v", err)
		}
		if claims.GrantID != grant.ID || claims.UserID != principal.UserID || claims.OwnerUserID != principal.UserID ||
			claims.TargetKind != "run" || claims.TargetID != "run-7" || claims.Epoch != 3 {
			t.Fatalf("claims = %+v", claims)
		}
		if _, err := bundle.Authorizer.VerifyControlGrant(ctx, grant.Token, expected); err != nil {
			t.Fatalf("control grant must verify repeatedly: %v", err)
		}
		wrong := expected
		wrong.Epoch = 4
		if _, err := bundle.Authorizer.VerifyControlGrant(ctx, grant.Token, wrong); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("wrong epoch = %v", err)
		}
		if err := bundle.Authorizer.RevokeControlGrant(ctx, principal, expected, grant.Token); err != nil {
			t.Fatalf("revoke control grant: %v", err)
		}
		if _, err := bundle.Authorizer.VerifyControlGrant(ctx, grant.Token, expected); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("revoked control grant still verifies: %v", err)
		}
	})

	t.Run("worker_grant_round_trip_rejects_replay", func(t *testing.T) {
		bundle, fixture := newModule(t, newBundle)
		grant, err := bundle.Grants.IssueRunLease(ctx, api.GrantRequest{RunID: "r1", UserID: "u1", Body: []byte("body")})
		if err != nil {
			t.Fatalf("issue: %v", err)
		}
		claims, err := bundle.Grants.VerifyRunLease(ctx, grant.Token, []byte("body"))
		if err != nil {
			t.Fatalf("verify: %v", err)
		}
		if claims.RunID != "r1" || claims.UserID != "u1" {
			t.Fatalf("claims = %+v", claims)
		}
		if _, err := bundle.Grants.VerifyRunLease(ctx, grant.Token, []byte("body")); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("replay = %v", err)
		}
		taskGrant, err := bundle.Grants.IssueTaskGrant(ctx, api.GrantRequest{TaskID: "t1", UserID: "u1"})
		if err != nil {
			t.Fatalf("issue task grant: %v", err)
		}
		if _, err := bundle.Grants.VerifyRunLease(ctx, taskGrant.Token, nil); !errors.Is(err, api.ErrDenied) {
			t.Fatalf("task grant accepted as run lease = %v", err)
		}
		if fixture.nonceCount() == 0 {
			t.Fatal("no nonce was recorded")
		}
	})

	t.Run("public_auth_user_reports_the_real_binding", func(t *testing.T) {
		bundle, fixture := newModule(t, newBundle)
		account, err := bundle.Accounts.Register(ctx, "erin", "erin@example.com", "correct-horse", "")
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		unbound, err := bundle.Accounts.PublicAuthUser(ctx, account.UserID)
		if err != nil {
			t.Fatalf("unbound projection: %v", err)
		}
		if unbound.Provider != "" || unbound.Subject != "" {
			t.Fatalf("unbound projection fabricated an identity: %+v", unbound)
		}
		binding := api.Identity{ID: "i1", UserID: account.UserID, Provider: "oidc", Subject: "sub-7"}
		if err := fixture.Upsert(ctx, binding); err != nil {
			t.Fatalf("bind: %v", err)
		}
		bound, err := bundle.Accounts.PublicAuthUser(ctx, account.UserID)
		if err != nil {
			t.Fatalf("bound projection: %v", err)
		}
		if bound.Provider != "oidc" || bound.Subject != "sub-7" {
			t.Fatalf("bound projection = %+v", bound)
		}
	})

	t.Run("directory_reader_projects_accounts", func(t *testing.T) {
		bundle, _ := newModule(t, newBundle)
		if bundle.Directory == nil {
			t.Skip("directory reader contract not wired")
		}
		first, err := bundle.Accounts.Register(ctx, "alice", "alice@example.com", "correct-horse", "Alice")
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		second, err := bundle.Accounts.Register(ctx, "bob", "bob@example.com", "correct-horse", "Bob")
		if err != nil {
			t.Fatalf("register: %v", err)
		}

		summaries, err := bundle.Directory.BatchByIDs(ctx, []string{second.UserID, first.UserID, "ghost"})
		if err != nil {
			t.Fatalf("batch by ids: %v", err)
		}
		if len(summaries) != 2 {
			t.Fatalf("batch = %+v, want 2 (unknown id omitted)", summaries)
		}
		if summaries[0].UserID != second.UserID || summaries[1].UserID != first.UserID {
			t.Fatalf("batch order = %+v, want input order preserved", summaries)
		}
		byID := map[string]api.AdminUserSummary{}
		for _, summary := range summaries {
			byID[summary.UserID] = summary
		}
		if byID[first.UserID].Username != "alice" || byID[first.UserID].DisplayName != "Alice" {
			t.Fatalf("alice summary = %+v", byID[first.UserID])
		}
		if byID[second.UserID].Username != "bob" || byID[second.UserID].Email != "bob@example.com" {
			t.Fatalf("bob summary = %+v", byID[second.UserID])
		}

		ids, err := bundle.Directory.SearchIDs(ctx, "bob", 10)
		if err != nil {
			t.Fatalf("search: %v", err)
		}
		if len(ids) != 1 || ids[0] != second.UserID {
			t.Fatalf("search ids = %v, want [%s]", ids, second.UserID)
		}

		names, err := bundle.Directory.DisplayNames(ctx, []string{first.UserID, second.UserID})
		if err != nil {
			t.Fatalf("display names: %v", err)
		}
		alice, ok := names[first.UserID]
		if !ok {
			t.Fatalf("names = %v, missing alice", names)
		}
		if alice.UserName != "alice" || alice.DisplayName != "Alice" || alice.Account != "alice@example.com" {
			t.Fatalf("alice projection = %+v", alice)
		}
		masked := alice.Masked()
		if masked.UserName != "a**" || masked.DisplayName != "A**" || masked.Account != "a**" {
			t.Fatalf("masked = %+v, want first char redacted", masked)
		}
	})

	t.Run("login_activity_metrics_projects", func(t *testing.T) {
		bundle, fixture := newModule(t, newBundle)
		if bundle.Activity == nil {
			t.Skip("activity reader contract not wired")
		}
		if _, err := bundle.Accounts.Register(ctx, "alice", "alice@example.com", "correct-horse", "Alice"); err != nil {
			t.Fatalf("register: %v", err)
		}
		if _, err := bundle.Accounts.Register(ctx, "bob", "bob@example.com", "correct-horse", "Bob"); err != nil {
			t.Fatalf("register: %v", err)
		}
		if _, err := bundle.Accounts.Login(ctx, "bob", "correct-horse", api.RequestFingerprint{}); err != nil {
			t.Fatalf("login: %v", err)
		}

		result, err := bundle.Activity.UserActivityMetrics(ctx, api.UserActivityQuery{TrendDays: 7})
		if err != nil {
			t.Fatalf("metrics: %v", err)
		}
		if result.Scope != api.ActivityScopeLoginActive {
			t.Fatalf("scope = %q, want %q", result.Scope, api.ActivityScopeLoginActive)
		}
		if result.AsOf != fixture.day() {
			t.Fatalf("as_of = %q, want %q", result.AsOf, fixture.day())
		}
		if result.DAU.Current != 2 {
			t.Fatalf("DAU current = %d, want 2", result.DAU.Current)
		}
		if len(result.Trend) != 7 {
			t.Fatalf("trend length = %d, want 7", len(result.Trend))
		}
		last := result.Trend[len(result.Trend)-1]
		if last.Day != fixture.day() || last.ActiveUsers != 2 || last.Logins != 3 {
			t.Fatalf("today trend day = %+v", last)
		}
	})

	t.Run("overview_reader_projects_account_totals", func(t *testing.T) {
		bundle, _ := newModule(t, newBundle)
		if bundle.Overview == nil {
			t.Skip("overview reader contract not wired")
		}
		if _, err := bundle.Accounts.Register(ctx, "alice", "alice@example.com", "correct-horse", "Alice"); err != nil {
			t.Fatalf("register: %v", err)
		}
		if _, err := bundle.Accounts.Register(ctx, "bob", "bob@example.com", "correct-horse", "Bob"); err != nil {
			t.Fatalf("register: %v", err)
		}

		totals, err := bundle.Overview.UserOverviewTotals(ctx)
		if err != nil {
			t.Fatalf("overview totals: %v", err)
		}
		if totals.TotalUsers != 2 || totals.ActiveUsers != 2 || totals.DisabledUsers != 0 || totals.Admins != 1 {
			t.Fatalf("totals = %+v, want total 2 active 2 disabled 0 admins 1", totals)
		}
	})
}

func newModule(t *testing.T, newBundle func(Deps) (Bundle, error)) (Bundle, *fixture) {
	t.Helper()
	fixture := newFixture()
	bundle, err := newBundle(fixture.deps())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if bundle.Accounts == nil || bundle.Principals == nil || bundle.Authorizer == nil || bundle.Grants == nil {
		t.Fatal("bundle is missing a contract implementation")
	}
	return bundle, fixture
}

// fixture is the in-memory implementation of all eight ports.
type fixture struct {
	mu           sync.Mutex
	users        map[string]api.User
	sessions     map[string]api.Session
	identities   map[string]api.Identity
	codes        map[string]api.Code
	states       map[string]api.OAuthState
	nonces       map[string]bool
	counters     map[string]int64
	deliveries   []api.Delivery
	auditEntries []auditmodel.Entry
	activity     map[string]activityFixtureRow
	now          time.Time
	nextID       int
}

// activityFixtureRow is one in-memory (user, day) login fact behind the ledger port.
type activityFixtureRow struct {
	userID string
	day    string
	logins int
	first  time.Time
	last   time.Time
}

func newFixture() *fixture {
	return &fixture{
		users:      map[string]api.User{},
		sessions:   map[string]api.Session{},
		identities: map[string]api.Identity{},
		codes:      map[string]api.Code{},
		states:     map[string]api.OAuthState{},
		nonces:     map[string]bool{},
		counters:   map[string]int64{},
		activity:   map[string]activityFixtureRow{},
		now:        time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC),
	}
}

func (f *fixture) day() string { return f.now.UTC().Format("2006-01-02") }

func (f *fixture) deps() api.Deps {
	return api.Deps{
		Directory:  f,
		Registrar:  f,
		Sessions:   f,
		Identities: f,
		Codes:      f,
		States:     f,
		KV:         f,
		Mail:       f,
		Policy:     f,
		Audit:      f,
		Admin:      f,
		Activity:   f,
		Now:        func() time.Time { return f.now },
		NewID:      f.id,
		Fetch: func(context.Context, api.OutboundRequest) (*outbound.Response, error) {
			return nil, errors.New("contracttest: no HTTP egress expected")
		},
		Rand:      &sequenceReader{},
		Providers: []api.OAuthProvider{testProvider()},
		Scopes:    []string{"run"},
		GrantKeys: [][]byte{testSecret()},
	}
}

func (f *fixture) id() (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	return fmt.Sprintf("id-%d", f.nextID), nil
}

func (f *fixture) userRole(userID string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.users[userID].Role
}

func (f *fixture) nonceCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.nonces)
}

func (f *fixture) UserByID(_ context.Context, userID string) (api.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	user, ok := f.users[userID]
	if !ok {
		return api.User{}, fmt.Errorf("%w: account not found", api.ErrUnauthenticated)
	}
	return user, nil
}

func (f *fixture) UserByLogin(_ context.Context, login string) (api.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, user := range f.users {
		if user.Username == login || user.Email == login || user.Phone == login {
			return user, nil
		}
	}
	return api.User{}, fmt.Errorf("%w: account not found", api.ErrUnauthenticated)
}

func (f *fixture) HasAdmin(_ context.Context) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, user := range f.users {
		if user.Role == "admin" && user.Status == "active" {
			return true, nil
		}
	}
	return false, nil
}

func (f *fixture) UserCount(_ context.Context) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.users), nil
}

func (f *fixture) CountActiveAdminsExcluding(_ context.Context, excludeID string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	count := 0
	for _, user := range f.users {
		if user.Role == "admin" && user.Status == "active" && user.ID != excludeID {
			count++
		}
	}
	return count, nil
}

func (f *fixture) CountUsersByGroupCode(_ context.Context, code string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	count := 0
	for _, user := range f.users {
		if user.UserGroup == code {
			count++
		}
	}
	return count, nil
}

func (f *fixture) BatchByIDs(_ context.Context, ids []string) ([]api.AdminUserSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []api.AdminUserSummary{}
	for _, id := range ids {
		if user, ok := f.users[id]; ok {
			out = append(out, api.AdminUserSummary{
				UserID: user.ID, Username: user.Username, Email: user.Email,
				DisplayName: user.DisplayName, Role: user.Role, Status: user.Status,
				UserGroup: user.UserGroup, IsPromoter: user.IsPromoter,
				EmailVerified: !user.EmailVerifiedAt.IsZero(),
				CreatedAt:     user.CreatedAt, LastLoginAt: user.LastLoginAt,
			})
		}
	}
	return out, nil
}

func (f *fixture) SearchIDs(_ context.Context, query string, limit int) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if query == "" || limit <= 0 {
		return []string{}, nil
	}
	out := []string{}
	for _, user := range f.users {
		if strings.Contains(user.Username, query) || strings.Contains(user.Email, query) ||
			strings.Contains(user.Phone, query) || strings.Contains(user.DisplayName, query) {
			out = append(out, user.ID)
		}
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

// OverviewTotals aggregates the in-memory account facts for the overview strip.
func (f *fixture) OverviewTotals(_ context.Context) (api.UserOverviewTotals, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := api.UserOverviewTotals{}
	for _, user := range f.users {
		out.TotalUsers++
		switch user.Status {
		case "active":
			out.ActiveUsers++
		case "disabled":
			out.DisabledUsers++
		}
		if user.Role == "admin" && user.Status == "active" {
			out.Admins++
		}
	}
	return out, nil
}

// RegistrationPolicy is the test policy source: contract tests project the zero
// policy facts unless a test asserts otherwise through this double.
func (f *fixture) RegistrationPolicy(_ context.Context) (api.RegistrationPolicy, error) {
	return api.RegistrationPolicy{}, nil
}

// Append records one audit/identity event in memory.
func (f *fixture) Append(_ context.Context, entry auditmodel.Entry) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.auditEntries = append(f.auditEntries, entry)
	return nil
}

// List projects the in-memory users onto an admin directory page.
func (f *fixture) List(_ context.Context, query api.AdminUserQuery) (api.AdminUserPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	page := api.AdminUserPage{Items: []api.AdminUserSummary{}, Total: len(f.users)}
	for _, user := range f.users {
		page.Items = append(page.Items, api.AdminUserSummary{
			UserID: user.ID, Username: user.Username, Email: user.Email,
			DisplayName: user.DisplayName, Role: user.Role, Status: user.Status,
			UserGroup: user.UserGroup, IsPromoter: user.IsPromoter,
			EmailVerified: !user.EmailVerifiedAt.IsZero(),
			CreatedAt:     user.CreatedAt, LastLoginAt: user.LastLoginAt,
		})
	}
	return page, nil
}

// ApplyStatus writes the account status and purges its sessions in memory.
func (f *fixture) ApplyStatus(_ context.Context, userID, status string, updatedAt time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	user, ok := f.users[userID]
	if !ok {
		return false, nil
	}
	user.Status = status
	user.UpdatedAt = updatedAt
	f.users[userID] = user
	for hash, session := range f.sessions {
		if session.UserID == userID {
			delete(f.sessions, hash)
		}
	}
	return true, nil
}

func (f *fixture) Create(_ context.Context, user api.User) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, existing := range f.users {
		if existing.Username == user.Username || (user.Email != "" && existing.Email == user.Email) {
			return fmt.Errorf("duplicate")
		}
	}
	f.users[user.ID] = user
	return nil
}

func (f *fixture) CreateFirstAdmin(_ context.Context, user api.User) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, existing := range f.users {
		if existing.Role == "admin" {
			return false, nil
		}
	}
	user.Role = "admin"
	f.users[user.ID] = user
	return true, nil
}

func (f *fixture) Update(_ context.Context, user, snapshot api.User, revokeSessions bool) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	current, ok := f.users[user.ID]
	if !ok {
		return 0, fmt.Errorf("%w: account not found", api.ErrUnauthenticated)
	}
	if current.Status != snapshot.Status || current.Email != snapshot.Email || current.PasswordHash != snapshot.PasswordHash {
		return 0, fmt.Errorf("%w: account changed after it was read", api.ErrConflict)
	}
	f.users[user.ID] = user
	var revoked int64
	if revokeSessions {
		for hash, session := range f.sessions {
			if session.UserID == user.ID {
				delete(f.sessions, hash)
				revoked++
			}
		}
	}
	return revoked, nil
}

func (f *fixture) Issue(_ context.Context, session api.Session) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	current, ok := f.users[session.UserID]
	if !ok || current.Status != "active" || session.User.Status != "active" || current.Email != session.User.Email ||
		current.PasswordHash != session.User.PasswordHash {
		return fmt.Errorf("%w: account cannot hold a session for this credential snapshot", api.ErrUnauthenticated)
	}
	f.sessions[session.TokenHash] = session
	return nil
}

func (f *fixture) ByTokenHash(_ context.Context, tokenHash string) (api.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	session, ok := f.sessions[tokenHash]
	if !ok {
		return api.Session{}, fmt.Errorf("%w: session not found", api.ErrUnauthenticated)
	}
	return session, nil
}

func (f *fixture) ByID(_ context.Context, sessionID string) (api.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, session := range f.sessions {
		if session.ID == sessionID {
			return session, nil
		}
	}
	return api.Session{}, fmt.Errorf("%w: session not found", api.ErrUnauthenticated)
}

func (f *fixture) RevokeForUser(_ context.Context, userID string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var revoked int64
	for hash, session := range f.sessions {
		if session.UserID == userID {
			delete(f.sessions, hash)
			revoked++
		}
	}
	return revoked, nil
}

func (f *fixture) FindByProvider(_ context.Context, provider, subject string) (api.Identity, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	identity, ok := f.identities[provider+"|"+subject]
	return identity, ok, nil
}

func (f *fixture) Upsert(_ context.Context, identity api.Identity) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := identity.Provider + "|" + identity.Subject
	if _, ok := f.identities[key]; ok {
		return fmt.Errorf("identity already bound")
	}
	f.identities[key] = identity
	return nil
}

func (f *fixture) ListByUser(_ context.Context, userID string) ([]api.Identity, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []api.Identity
	for _, identity := range f.identities {
		if identity.UserID == userID {
			out = append(out, identity)
		}
	}
	return out, nil
}

func (f *fixture) Save(_ context.Context, code api.Code) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.codes[code.ID] = code
	return nil
}

func (f *fixture) Latest(_ context.Context, target, purpose string) (api.Code, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var found api.Code
	ok := false
	for _, code := range f.codes {
		if code.Target != target || code.Purpose != purpose {
			continue
		}
		if !ok || code.CreatedAt.After(found.CreatedAt) {
			found, ok = code, true
		}
	}
	return found, ok, nil
}

func (f *fixture) Consume(_ context.Context, id string, matched bool, usedAt time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	code, ok := f.codes[id]
	if !ok || !code.UsedAt.IsZero() || code.Attempts >= 5 {
		return false, nil
	}
	code.Attempts++
	if matched {
		code.UsedAt = usedAt
	}
	f.codes[id] = code
	return true, nil
}

func (f *fixture) SaveState(_ context.Context, state api.OAuthState) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.states[state.StateHash] = state
	return nil
}

func (f *fixture) ConsumeState(_ context.Context, stateHash string, usedAt time.Time) (api.OAuthState, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	state, ok := f.states[stateHash]
	if !ok || !state.UsedAt.IsZero() {
		return api.OAuthState{}, false, nil
	}
	state.UsedAt = usedAt
	f.states[stateHash] = state
	return state, true, nil
}

func (f *fixture) Increment(_ context.Context, key string, _ time.Duration) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.counters[key]++
	return f.counters[key], nil
}

func (f *fixture) Remember(_ context.Context, key string, _ time.Duration) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.nonces[key] {
		return false, nil
	}
	f.nonces[key] = true
	return true, nil
}

func (f *fixture) Exists(_ context.Context, key string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.nonces[key], nil
}

func (f *fixture) TryAcquire(_ context.Context, _ string, _ time.Duration) (func() error, bool, error) {
	release := func() error { return nil }
	return release, true, nil
}

func (f *fixture) Deliver(_ context.Context, delivery api.Delivery) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deliveries = append(f.deliveries, delivery)
	return nil
}

func (f *fixture) EmailAllowed(_ context.Context, _ string) (bool, error) { return true, nil }

// RecordLogin models the idempotent (user, day) ledger upsert.
func (f *fixture) RecordLogin(_ context.Context, userID, day string, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := userID + "|" + day
	row, ok := f.activity[key]
	if !ok {
		f.activity[key] = activityFixtureRow{userID: userID, day: day, logins: 1, first: now, last: now}
		return nil
	}
	row.logins++
	row.last = now
	f.activity[key] = row
	return nil
}

// CountActiveUsersInWindow models the inclusive distinct-user count.
func (f *fixture) CountActiveUsersInWindow(_ context.Context, start, end string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	seen := map[string]bool{}
	for _, r := range f.activity {
		if r.day >= start && r.day <= end {
			seen[r.userID] = true
		}
	}
	return len(seen), nil
}

// DailyActivity models the per-day distinct users and summed login count.
func (f *fixture) DailyActivity(_ context.Context, start, end string) ([]api.ActivityTrendDay, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	users := map[string]map[string]bool{}
	logins := map[string]int{}
	for _, r := range f.activity {
		if r.day < start || r.day > end {
			continue
		}
		if users[r.day] == nil {
			users[r.day] = map[string]bool{}
		}
		users[r.day][r.userID] = true
		logins[r.day] += r.logins
	}
	out := make([]api.ActivityTrendDay, 0, len(users))
	for day := range users {
		out = append(out, api.ActivityTrendDay{Day: day, ActiveUsers: len(users[day]), Logins: logins[day]})
	}
	return out, nil
}

// sequenceReader yields a different byte on every read so consecutive tokens and
// codes never collide.
type sequenceReader struct{ next byte }

func (r *sequenceReader) Read(p []byte) (int, error) {
	for i := range p {
		r.next++
		p[i] = r.next
	}
	return len(p), nil
}

func testProvider() api.OAuthProvider {
	return api.OAuthProvider{
		Name:         "oidc",
		AuthorizeURL: "https://idp.example.com/authorize",
		TokenURL:     "https://idp.example.com/token",
		UserInfoURL:  "https://idp.example.com/userinfo",
		RedirectURL:  "https://app.example.com/cb",
		ClientID:     "client-1",
		Scopes:       "openid email",
	}
}

func testSecret() []byte {
	secret := make([]byte, 32)
	for i := range secret {
		secret[i] = byte(i + 1)
	}
	return secret
}
