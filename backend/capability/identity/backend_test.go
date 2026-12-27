package identity

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/api/contracttest"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/outbound"
)

// memoryBackend is the zero-IO implementation of every identity port used by the
// package tests. It models the database, including the atomicity the production
// store provides: the mutex here stands in for the database's own serialization,
// never for a process-local lock in the code under test.
type memoryBackend struct {
	mu            sync.Mutex
	users         map[string]api.User
	sessions      map[string]api.Session
	identities    map[string]api.Identity
	codes         map[string]api.Code
	states        map[string]api.OAuthState
	nonces        map[string]bool
	counters      map[string]int64
	counterExpiry map[string]time.Time
	rememberTTLs  map[string]time.Duration
	deliveries    []api.Delivery
	revokeUpdates int
	now           time.Time
	nextID        int
	userLookups   int
	// existsErr and rememberErr let a test fail the shared KV port for one
	// call without swapping the backend: the control-grant revocation check
	// must refuse when the marker cannot be read or written.
	existsErr   error
	rememberErr error
	// updateBeforeApply, when set, runs at the start of Update before the
	// backend lock is taken. It exists only so a test can pause one particular
	// writer and force a deterministic interleaving with another writer.
	updateBeforeApply func(user, snapshot api.User, revokeSessions bool)
	// The *Err fields let a test fail one port method with the exact error a
	// store adapter would return (not-found sentinel or a persistence failure)
	// without replacing the whole in-memory backend.
	userByIDErr     error
	userByLoginErr  error
	createErr       error
	createAdminErr  error
	updateErr       error
	upsertErr       error
	findProviderErr error
	listByUserErr   error
	issueSessionErr error
	byIDErr         error
	// policy is the registration policy the backend answers to the injected
	// PolicySource. The zero value is the same relaxed default policysettings
	// seeds (email and verification optional); tests that pin stricter admission
	// set it explicitly.
	policy    api.RegistrationPolicy
	policyErr error
	auditEntries    []auditmodel.Entry

	// activity models the login-activity daily ledger. activityErr fails the
	// next ledger port call so error propagation can be exercised without a
	// swapped backend.
	activity    map[string]activityRow
	activityErr error
}

// activityRow is one in-memory (user, day) login fact.
type activityRow struct {
	userID string
	day    string
	logins int
	first  time.Time
	last   time.Time
}

func newBackend() *memoryBackend {
	return &memoryBackend{
		users:        map[string]api.User{},
		sessions:     map[string]api.Session{},
		identities:   map[string]api.Identity{},
		codes:        map[string]api.Code{},
		states:       map[string]api.OAuthState{},
		nonces:       map[string]bool{},
		counters:     map[string]int64{},
		counterExpiry: map[string]time.Time{},
		rememberTTLs: map[string]time.Duration{},
		now:          time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC),
		activity:     map[string]activityRow{},
	}
}

func (m *memoryBackend) deps() contracttest.Deps {
	return contracttest.Deps{
		Directory:  m,
		Registrar:  m,
		Sessions:   m,
		Identities: m,
		Codes:      m,
		States:     m,
		KV:         m,
		Mail:       m,
		Policy:     m,
		Audit:      m,
		Admin:      m,
		Activity:   m,
		Now:        func() time.Time { return m.now },
		NewID:      m.id,
		Fetch: func(context.Context, api.OutboundRequest) (*outbound.Response, error) {
			return nil, errors.New("no egress in package tests")
		},
		Rand:      &sequenceReader{},
		Providers: []api.OAuthProvider{testProvider()},
		Scopes:    []string{"run", "asset"},
		GrantKeys: [][]byte{testSecret()},
	}
}

func (m *memoryBackend) id() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextID++
	return fmt.Sprintf("id-%d", m.nextID), nil
}

func (m *memoryBackend) adminCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	count := 0
	for _, user := range m.users {
		if user.Role == "admin" {
			count++
		}
	}
	return count
}

func (m *memoryBackend) roleOf(userID string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.users[userID].Role
}

func (m *memoryBackend) bind(identity api.Identity) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.identities[identity.Provider+"|"+identity.Subject] = identity
}

func (m *memoryBackend) seedUser(user api.User) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.users[user.ID] = user
}

func (m *memoryBackend) UserByID(_ context.Context, userID string) (api.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.userByIDErr != nil {
		return api.User{}, m.userByIDErr
	}
	user, ok := m.users[userID]
	if !ok {
		return api.User{}, fmt.Errorf("%w: account not found", api.ErrUnauthenticated)
	}
	return user, nil
}

func (m *memoryBackend) UserByLogin(_ context.Context, login string) (api.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.userLookups++
	if m.userByLoginErr != nil {
		return api.User{}, m.userByLoginErr
	}
	for _, user := range m.users {
		if user.Username == login || user.Email == login || user.Phone == login {
			return user, nil
		}
	}
	return api.User{}, fmt.Errorf("%w: account not found", api.ErrUnauthenticated)
}

func (m *memoryBackend) lookupCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.userLookups
}

func (m *memoryBackend) HasAdmin(_ context.Context) (bool, error) {
	return m.adminCount() > 0, nil
}

// RegistrationPolicy is the test policy source: the zero value matches the
// relaxed policysettings seed defaults; tests can set policy or policyErr.
func (m *memoryBackend) RegistrationPolicy(_ context.Context) (api.RegistrationPolicy, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.policyErr != nil {
		return api.RegistrationPolicy{}, m.policyErr
	}
	return m.policy, nil
}

// Append records one audit/identity event in memory.
func (m *memoryBackend) Append(_ context.Context, entry auditmodel.Entry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.auditEntries = append(m.auditEntries, entry)
	return nil
}

// List projects the in-memory users onto an admin directory page.
func (m *memoryBackend) List(_ context.Context, query api.AdminUserQuery) (api.AdminUserPage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	page := api.AdminUserPage{Items: []api.AdminUserSummary{}, Total: len(m.users)}
	for _, user := range m.users {
		page.Items = append(page.Items, api.AdminUserSummary{
			UserID: user.ID, Username: user.Username, Email: user.Email,
			DisplayName: user.DisplayName, Role: user.Role, Status: user.Status,
			UserGroup: user.UserGroup, IsPromoter: user.IsPromoter,
			EmailVerified: !user.EmailVerifiedAt.IsZero(),
			CreatedAt: user.CreatedAt, LastLoginAt: user.LastLoginAt,
		})
	}
	return page, nil
}

// ApplyStatus writes the account status and purges its sessions in memory.
func (m *memoryBackend) ApplyStatus(_ context.Context, userID, status string, updatedAt time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	user, ok := m.users[userID]
	if !ok {
		return false, nil
	}
	user.Status = status
	user.UpdatedAt = updatedAt
	m.users[userID] = user
	for hash, session := range m.sessions {
		if session.UserID == userID {
			delete(m.sessions, hash)
		}
	}
	return true, nil
}

func (m *memoryBackend) UserCount(_ context.Context) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.users), nil
}

func (m *memoryBackend) CountActiveAdminsExcluding(_ context.Context, excludeID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	count := 0
	for _, user := range m.users {
		if user.Role == "admin" && user.Status == "active" && user.ID != excludeID {
			count++
		}
	}
	return count, nil
}

func (m *memoryBackend) CountUsersByGroupCode(_ context.Context, code string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	count := 0
	for _, user := range m.users {
		if user.UserGroup == code {
			count++
		}
	}
	return count, nil
}

func (m *memoryBackend) BatchByIDs(_ context.Context, ids []string) ([]api.AdminUserSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []api.AdminUserSummary{}
	for _, id := range ids {
		if user, ok := m.users[id]; ok {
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

func (m *memoryBackend) SearchIDs(_ context.Context, query string, limit int) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if query == "" || limit <= 0 {
		return []string{}, nil
	}
	out := []string{}
	for _, user := range m.users {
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
func (m *memoryBackend) OverviewTotals(_ context.Context) (api.UserOverviewTotals, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := api.UserOverviewTotals{}
	for _, user := range m.users {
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

func (m *memoryBackend) Create(_ context.Context, user api.User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.createErr != nil {
		return m.createErr
	}
	for _, existing := range m.users {
		if existing.Username == user.Username || (user.Email != "" && existing.Email == user.Email) {
			return errors.New("duplicate account")
		}
	}
	m.users[user.ID] = user
	return nil
}

// CreateFirstAdmin models the database-level conditional insert: the check and
// the write happen under one lock, which is exactly what the SQL port does.
func (m *memoryBackend) CreateFirstAdmin(_ context.Context, user api.User) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.createAdminErr != nil {
		return false, m.createAdminErr
	}
	for _, existing := range m.users {
		if existing.Role == "admin" {
			return false, nil
		}
	}
	user.Role = "admin"
	m.users[user.ID] = user
	return true, nil
}

func (m *memoryBackend) Update(_ context.Context, user, snapshot api.User, revokeSessions bool) (int64, error) {
	if hook := m.updateBeforeApply; hook != nil {
		hook(user, snapshot, revokeSessions)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.updateErr != nil {
		return 0, m.updateErr
	}
	current, ok := m.users[user.ID]
	if !ok {
		return 0, fmt.Errorf("%w: account not found", api.ErrUnauthenticated)
	}
	if current.Status != snapshot.Status || current.Email != snapshot.Email ||
		current.PasswordHash != snapshot.PasswordHash {
		return 0, fmt.Errorf("%w: account changed after it was read", api.ErrConflict)
	}
	m.users[user.ID] = user
	var revoked int64
	if revokeSessions {
		m.revokeUpdates++
		for hash, session := range m.sessions {
			if session.UserID == user.ID {
				delete(m.sessions, hash)
				revoked++
			}
		}
	}
	return revoked, nil
}

func (m *memoryBackend) Issue(_ context.Context, session api.Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.issueSessionErr != nil {
		return m.issueSessionErr
	}
	user, ok := m.users[session.UserID]
	if !ok || user.Status != "active" || session.User.Status != "active" || user.Email != session.User.Email ||
		user.PasswordHash != session.User.PasswordHash {
		return fmt.Errorf("%w: account cannot hold a session for this credential snapshot", api.ErrUnauthenticated)
	}
	m.sessions[session.TokenHash] = session
	return nil
}

func (m *memoryBackend) ByTokenHash(_ context.Context, tokenHash string) (api.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	session, ok := m.sessions[tokenHash]
	if !ok {
		return api.Session{}, fmt.Errorf("%w: session not found", api.ErrUnauthenticated)
	}
	return session, nil
}

func (m *memoryBackend) ByID(_ context.Context, sessionID string) (api.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.byIDErr != nil {
		return api.Session{}, m.byIDErr
	}
	for _, session := range m.sessions {
		if session.ID == sessionID {
			return session, nil
		}
	}
	return api.Session{}, fmt.Errorf("%w: session not found", api.ErrUnauthenticated)
}

func (m *memoryBackend) RevokeForUser(_ context.Context, userID string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var revoked int64
	for hash, session := range m.sessions {
		if session.UserID == userID {
			delete(m.sessions, hash)
			revoked++
		}
	}
	return revoked, nil
}

func (m *memoryBackend) FindByProvider(_ context.Context, provider, subject string) (api.Identity, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.findProviderErr != nil {
		return api.Identity{}, false, m.findProviderErr
	}
	identity, ok := m.identities[provider+"|"+subject]
	return identity, ok, nil
}

func (m *memoryBackend) Upsert(_ context.Context, identity api.Identity) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.upsertErr != nil {
		return m.upsertErr
	}
	key := identity.Provider + "|" + identity.Subject
	if _, ok := m.identities[key]; ok {
		return errors.New("identity already bound")
	}
	m.identities[key] = identity
	return nil
}

func (m *memoryBackend) ListByUser(_ context.Context, userID string) ([]api.Identity, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.listByUserErr != nil {
		return nil, m.listByUserErr
	}
	var out []api.Identity
	for _, identity := range m.identities {
		if identity.UserID == userID {
			out = append(out, identity)
		}
	}
	return out, nil
}

func (m *memoryBackend) Save(_ context.Context, code api.Code) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.codes[code.ID] = code
	return nil
}

func (m *memoryBackend) Latest(_ context.Context, target, purpose string) (api.Code, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var found api.Code
	ok := false
	for _, code := range m.codes {
		if code.Target != target || code.Purpose != purpose {
			continue
		}
		if !ok || code.CreatedAt.After(found.CreatedAt) {
			found, ok = code, true
		}
	}
	return found, ok, nil
}

func (m *memoryBackend) Consume(_ context.Context, id string, matched bool, usedAt time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	code, ok := m.codes[id]
	if !ok || !code.UsedAt.IsZero() || code.Attempts >= 5 {
		return false, nil
	}
	code.Attempts++
	if matched {
		code.UsedAt = usedAt
	}
	m.codes[id] = code
	return true, nil
}

func (m *memoryBackend) SaveState(_ context.Context, state api.OAuthState) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.states[state.StateHash] = state
	return nil
}

func (m *memoryBackend) ConsumeState(_ context.Context, stateHash string, usedAt time.Time) (api.OAuthState, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, ok := m.states[stateHash]
	if !ok || !state.UsedAt.IsZero() {
		return api.OAuthState{}, false, nil
	}
	state.UsedAt = usedAt
	m.states[stateHash] = state
	return state, true, nil
}

// Increment models the shared KV counter: the wall clock is this backend's
// injected now, and the TTL starts on the first increment of a key (a fixed
// window), so a test can advance the clock past a window and watch the budget
// reset.
func (m *memoryBackend) Increment(_ context.Context, key string, ttl time.Duration) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if expiry, ok := m.counterExpiry[key]; ok && !m.now.Before(expiry) {
		delete(m.counters, key)
		delete(m.counterExpiry, key)
	}
	if _, ok := m.counters[key]; !ok {
		m.counterExpiry[key] = m.now.Add(ttl)
	}
	m.counters[key]++
	return m.counters[key], nil
}

func (m *memoryBackend) Remember(_ context.Context, key string, ttl time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rememberErr != nil {
		return false, m.rememberErr
	}
	if m.nonces[key] {
		return false, nil
	}
	m.nonces[key] = true
	m.rememberTTLs[key] = ttl
	return true, nil
}

func (m *memoryBackend) Exists(_ context.Context, key string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.existsErr != nil {
		return false, m.existsErr
	}
	return m.nonces[key], nil
}

func (m *memoryBackend) rememberedTTL(key string) time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.rememberTTLs[key]
}

func (m *memoryBackend) TryAcquire(_ context.Context, _ string, _ time.Duration) (func() error, bool, error) {
	return func() error { return nil }, true, nil
}

func (m *memoryBackend) Deliver(_ context.Context, delivery api.Delivery) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deliveries = append(m.deliveries, delivery)
	return nil
}

func (m *memoryBackend) EmailAllowed(_ context.Context, _ string) (bool, error) { return true, nil }

// RecordLogin models the idempotent (user, day) upsert of the ledger port.
func (m *memoryBackend) RecordLogin(_ context.Context, userID, day string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.activityErr != nil {
		return m.activityErr
	}
	key := userID + "|" + day
	row, ok := m.activity[key]
	if !ok {
		m.activity[key] = activityRow{userID: userID, day: day, logins: 1, first: now, last: now}
		return nil
	}
	row.logins++
	row.last = now
	m.activity[key] = row
	return nil
}

// CountActiveUsersInWindow models the distinct-user count over the inclusive day range.
func (m *memoryBackend) CountActiveUsersInWindow(_ context.Context, start, end string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.activityErr != nil {
		return 0, m.activityErr
	}
	seen := map[string]bool{}
	for _, r := range m.activity {
		if r.day >= start && r.day <= end {
			seen[r.userID] = true
		}
	}
	return len(seen), nil
}

// DailyActivity models the per-day distinct users and summed login count.
func (m *memoryBackend) DailyActivity(_ context.Context, start, end string) ([]api.ActivityTrendDay, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.activityErr != nil {
		return nil, m.activityErr
	}
	type agg struct {
		users  map[string]bool
		logins int
	}
	byDay := map[string]*agg{}
	for _, r := range m.activity {
		if r.day < start || r.day > end {
			continue
		}
		a, ok := byDay[r.day]
		if !ok {
			a = &agg{users: map[string]bool{}}
			byDay[r.day] = a
		}
		a.users[r.userID] = true
		a.logins += r.logins
	}
	days := make([]string, 0, len(byDay))
	for d := range byDay {
		days = append(days, d)
	}
	sort.Strings(days)
	out := make([]api.ActivityTrendDay, 0, len(days))
	for _, d := range days {
		a := byDay[d]
		out = append(out, api.ActivityTrendDay{Day: d, ActiveUsers: len(a.users), Logins: a.logins})
	}
	return out, nil
}

// sequenceReader yields different bytes on every read so consecutive tokens and
// codes never collide.
type sequenceReader struct{ next byte }

func (r *sequenceReader) Read(p []byte) (int, error) {
	for i := range p {
		r.next++
		p[i] = r.next
	}
	return len(p), nil
}

func newModuleForTest(t *testing.T) (*Module, *memoryBackend) {
	t.Helper()
	backend := newBackend()
	module, err := New(backend.deps())
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	return module, backend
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
