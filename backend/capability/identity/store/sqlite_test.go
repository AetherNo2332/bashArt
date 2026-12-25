package store

// Real-database tests. Every assertion in this file runs against a real SQLite
// database whose schema was created by migrations.Apply from the embedded
// production DDL: no fake DB, no fake rows, no skipped branch. The pool is pinned
// to one connection because ":memory:" is per connection — a second connection
// would silently open a second empty database.

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"bashart/backend/capability/identity/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

// sqliteNow is the fixture clock. It sits on a whole second, so the fixed-width
// timestamp codec round-trips it exactly.
var sqliteNow = time.Date(2026, 12, 14, 9, 30, 0, 0, time.UTC)

// sqliteStore builds the store over a fresh in-memory database with the real
// schema applied. The connection is closed when the test ends.
func sqliteStore(t *testing.T) *S {
	t.Helper()
	ctx := context.Background()
	conn, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	conn.SetMaxOpenConns(1)
	conn.SetMaxIdleConns(1)
	conn.SetConnMaxLifetime(0)
	conn.SetConnMaxIdleTime(0)
	t.Cleanup(func() { _ = conn.Close() })
	if err := migrations.Apply(ctx, conn); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	handle, err := sqldb.Open(conn, "sqlite")
	if err != nil {
		t.Fatalf("open sqldb: %v", err)
	}
	s, err := New(Deps{DB: handle})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	return s
}

// closedStore builds the store over a real SQLite handle that is already closed.
// It is how the connection-failure branch is exercised without a fake.
func closedStore(t *testing.T) *S {
	t.Helper()
	conn, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := conn.Close(); err != nil {
		t.Fatalf("close sqlite: %v", err)
	}
	handle, err := sqldb.Open(conn, "sqlite")
	if err != nil {
		t.Fatalf("open sqldb: %v", err)
	}
	s, err := New(Deps{DB: handle})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	return s
}

func sqliteUser(id, username, email string) api.User {
	return api.User{
		ID: id, Username: username, Email: email, DisplayName: username,
		AvatarMode: "preset", Role: "user", Status: "active", UserGroup: "default",
		PasswordHash: "$2a$10$fixture-" + id,
		CreatedAt:    sqliteNow, UpdatedAt: sqliteNow,
	}
}

// sqliteCount runs one scalar SELECT through the store's own DB port, so a test
// asserts on real rows instead of on a recording double.
func sqliteCount(t *testing.T, s *S, statement string, args ...any) int64 {
	t.Helper()
	rows, err := s.db.Query(context.Background(), statement, args...)
	if err != nil {
		t.Fatalf("query %q: %v", statement, err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			t.Fatalf("query %q: %v", statement, err)
		}
		t.Fatalf("query %q returned no row", statement)
	}
	var count int64
	if err := rows.Scan(&count); err != nil {
		t.Fatalf("scan %q: %v", statement, err)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows %q: %v", statement, err)
	}
	return count
}

func TestSQLite_MigrationsCreateEveryIdentityTable(t *testing.T) {
	s := sqliteStore(t)
	for _, table := range []string{
		"users", "auth_sessions", "user_identities", "oauth_states", "verification_codes",
	} {
		if got := sqliteCount(t, s, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?", table); got != 1 {
			t.Fatalf("table %q missing after migrations.Apply", table)
		}
	}
	// The partial unique indexes are what the conflict tests below rely on.
	for _, index := range []string{"idx_users_email", "idx_users_username", "idx_auth_sessions_token_hash",
		"idx_user_identities_provider_subject", "idx_oauth_states_state_hash"} {
		if got := sqliteCount(t, s, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?", index); got != 1 {
			t.Fatalf("index %q missing after migrations.Apply", index)
		}
	}
}

func TestSQLite_CreateAndUserByLoginRoundTrip(t *testing.T) {
	s := sqliteStore(t)
	ctx := context.Background()

	withEmail := sqliteUser("u1", "alice", "alice@example.com")
	withEmail.IsPromoter = true
	withEmail.AvatarVersion = 3
	withEmail.AvatarPreset = "sunset"
	withEmail.EmailVerifiedAt = sqliteNow.Add(-time.Hour)
	if err := s.Create(ctx, withEmail); err != nil {
		t.Fatalf("create alice: %v", err)
	}
	// An account with no email address must be insertable: idx_users_email is
	// partial (email <> '').
	if err := s.Create(ctx, sqliteUser("u2", "bob", "")); err != nil {
		t.Fatalf("create addressless bob: %v", err)
	}
	withPhone := sqliteUser("u3", "carol", "carol@example.com")
	withPhone.Phone = "+8613800138000"
	if err := s.Create(ctx, withPhone); err != nil {
		t.Fatalf("create carol: %v", err)
	}

	byUsername, err := s.UserByLogin(ctx, "alice")
	if err != nil {
		t.Fatalf("user by username: %v", err)
	}
	if byUsername.ID != "u1" || byUsername.Email != "alice@example.com" || byUsername.AvatarVersion != 3 {
		t.Fatalf("stored account = %+v", byUsername)
	}
	if !byUsername.IsPromoter || byUsername.AvatarPreset != "sunset" || byUsername.Role != "user" || byUsername.Status != "active" {
		t.Fatalf("stored flags = %+v", byUsername)
	}
	if !byUsername.EmailVerifiedAt.Equal(withEmail.EmailVerifiedAt) {
		t.Fatalf("email verified at = %s, want %s", byUsername.EmailVerifiedAt, withEmail.EmailVerifiedAt)
	}
	if !byUsername.CreatedAt.Equal(sqliteNow) || !byUsername.UpdatedAt.Equal(sqliteNow) {
		t.Fatalf("timestamps = %s / %s", byUsername.CreatedAt, byUsername.UpdatedAt)
	}
	if byUsername.PhoneVerifiedAt.IsZero() != true || byUsername.LastLoginAt.IsZero() != true {
		t.Fatalf("nullable timestamps did not stay NULL: %+v", byUsername)
	}

	byEmail, err := s.UserByLogin(ctx, "alice@example.com")
	if err != nil || byEmail.ID != "u1" {
		t.Fatalf("user by email = %+v, %v", byEmail, err)
	}
	byPhone, err := s.UserByLogin(ctx, "+8613800138000")
	if err != nil || byPhone.ID != "u3" {
		t.Fatalf("user by phone = %+v, %v", byPhone, err)
	}
	addressless, err := s.UserByID(ctx, "u2")
	if err != nil || addressless.Email != "" || !addressless.EmailVerifiedAt.IsZero() {
		t.Fatalf("addressless account = %+v, %v", addressless, err)
	}
	if _, err := s.UserByLogin(ctx, "nobody"); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("missing account = %v, want unauthenticated", err)
	}
}

func TestSQLite_UpdateRotatesTheCredentialAndRevokesSessionsInOneTransaction(t *testing.T) {
	s := sqliteStore(t)
	ctx := context.Background()
	if err := s.Create(ctx, sqliteUser("u1", "alice", "alice@example.com")); err != nil {
		t.Fatalf("create: %v", err)
	}
	snapshot, err := s.UserByID(ctx, "u1")
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	for _, session := range []api.Session{
		{ID: "s1", UserID: "u1", TokenHash: "hash-1", ExpiresAt: sqliteNow.Add(time.Hour), CreatedAt: sqliteNow, UpdatedAt: sqliteNow, User: snapshot},
		{ID: "s2", UserID: "u1", TokenHash: "hash-2", ExpiresAt: sqliteNow.Add(time.Hour), CreatedAt: sqliteNow, UpdatedAt: sqliteNow, User: snapshot},
	} {
		if err := s.Issue(ctx, session); err != nil {
			t.Fatalf("issue %s: %v", session.ID, err)
		}
	}
	stored, err := s.UserByID(ctx, "u1")
	if err != nil {
		t.Fatalf("reload: %v", err)
	}

	rotated := stored
	rotated.PasswordHash = "$2a$10$rotated"
	rotated.LastLoginAt = sqliteNow.Add(5 * time.Minute)
	rotated.UpdatedAt = sqliteNow.Add(5 * time.Minute)
	revoked, err := s.Update(ctx, rotated, stored, true)
	if err != nil {
		t.Fatalf("update with revoke: %v", err)
	}
	if revoked != 2 {
		t.Fatalf("revoked = %d, want 2", revoked)
	}
	after, err := s.UserByID(ctx, "u1")
	if err != nil {
		t.Fatalf("reload after update: %v", err)
	}
	if after.PasswordHash != "$2a$10$rotated" {
		t.Fatalf("password hash = %q", after.PasswordHash)
	}
	if !after.LastLoginAt.Equal(rotated.LastLoginAt) || !after.UpdatedAt.Equal(rotated.UpdatedAt) {
		t.Fatalf("rotated timestamps = %s / %s", after.LastLoginAt, after.UpdatedAt)
	}
	for _, hash := range []string{"hash-1", "hash-2"} {
		if _, err := s.ByTokenHash(ctx, hash); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("session %s survived the rotation: %v", hash, err)
		}
	}
	if count := sqliteCount(t, s, "SELECT COUNT(*) FROM auth_sessions WHERE user_id = ?", "u1"); count != 0 {
		t.Fatalf("sessions left after rotation = %d", count)
	}
	// The account itself is still usable.
	if err := s.Issue(ctx, api.Session{ID: "s3", UserID: "u1", TokenHash: "hash-3",
		ExpiresAt: sqliteNow.Add(2 * time.Hour), CreatedAt: sqliteNow, UpdatedAt: sqliteNow, User: after}); err != nil {
		t.Fatalf("issue after rotation: %v", err)
	}
	if _, err := s.Update(ctx, sqliteUser("ghost", "ghost", "ghost@example.com"), api.User{}, true); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("update of a missing account = %v, want unauthenticated", err)
	}
}

func TestSQLite_UpdateWithoutRevokeKeepsTheSessions(t *testing.T) {
	s := sqliteStore(t)
	ctx := context.Background()
	if err := s.Create(ctx, sqliteUser("u1", "alice", "alice@example.com")); err != nil {
		t.Fatalf("create: %v", err)
	}
	snapshot, err := s.UserByID(ctx, "u1")
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if err := s.Issue(ctx, api.Session{ID: "s1", UserID: "u1", TokenHash: "hash-1",
		ExpiresAt: sqliteNow.Add(time.Hour), CreatedAt: sqliteNow, UpdatedAt: sqliteNow, User: snapshot}); err != nil {
		t.Fatalf("issue: %v", err)
	}
	stored, err := s.UserByID(ctx, "u1")
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	snapshot = stored
	stored.AvatarVersion = 7
	stored.UpdatedAt = sqliteNow.Add(time.Minute)
	revoked, err := s.Update(ctx, stored, snapshot, false)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if revoked != 0 {
		t.Fatalf("revoked = %d, want 0", revoked)
	}
	if _, err := s.ByTokenHash(ctx, "hash-1"); err != nil {
		t.Fatalf("session was dropped by a non-revoking update: %v", err)
	}
	after, err := s.UserByID(ctx, "u1")
	if err != nil || after.AvatarVersion != 7 {
		t.Fatalf("avatar version after update = %+v, %v", after, err)
	}
}

func TestSQLite_CreateFirstAdminElectsExactlyOneAdmin(t *testing.T) {
	s := sqliteStore(t)
	const racers = 8
	var wg sync.WaitGroup
	created := make([]bool, racers)
	errs := make([]error, racers)
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			user := sqliteUser(fmt.Sprintf("admin-%d", i), fmt.Sprintf("admin_%d", i), fmt.Sprintf("admin%d@example.com", i))
			user.Role = "admin"
			created[i], errs[i] = s.CreateFirstAdmin(context.Background(), user)
		}(i)
	}
	wg.Wait()

	winners := 0
	for i := 0; i < racers; i++ {
		if errs[i] != nil {
			t.Errorf("racer %d: %v", i, errs[i])
			continue
		}
		if created[i] {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("conditional insert won %d times, want exactly 1", winners)
	}
	if count := sqliteCount(t, s, "SELECT COUNT(*) FROM users"); count != 1 {
		t.Fatalf("users = %d, want the single winning administrator", count)
	}
	if count := sqliteCount(t, s, "SELECT COUNT(*) FROM users WHERE role = 'admin'"); count != 1 {
		t.Fatalf("admins = %d, want 1", count)
	}
	hasAdmin, err := s.HasAdmin(context.Background())
	if err != nil || !hasAdmin {
		t.Fatalf("HasAdmin = %v, %v", hasAdmin, err)
	}
}

func TestSQLite_UniqueIndexesSplitRealAndEmptyEmails(t *testing.T) {
	s := sqliteStore(t)
	ctx := context.Background()
	if err := s.Create(ctx, sqliteUser("u1", "alice", "alice@example.com")); err != nil {
		t.Fatalf("create alice: %v", err)
	}
	err := s.Create(ctx, sqliteUser("u2", "bob", "alice@example.com"))
	if !errors.Is(err, api.ErrConflict) {
		t.Fatalf("second real email = %v, want conflict", err)
	}
	if errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("a uniqueness violation was classified as unavailable: %v", err)
	}
	if count := sqliteCount(t, s, "SELECT COUNT(*) FROM users"); count != 1 {
		t.Fatalf("the rejected insert left %d rows", count)
	}

	// Two addressless accounts are legal: the index is partial.
	if err := s.Create(ctx, sqliteUser("u3", "carol", "")); err != nil {
		t.Fatalf("first empty email: %v", err)
	}
	if err := s.Create(ctx, sqliteUser("u4", "dave", "")); err != nil {
		t.Fatalf("second empty email: %v (idx_users_email must stay partial)", err)
	}
	if count := sqliteCount(t, s, "SELECT COUNT(*) FROM users WHERE email = ''"); count != 2 {
		t.Fatalf("addressless accounts = %d, want 2", count)
	}
	if err := s.Create(ctx, sqliteUser("u5", "alice", "other@example.com")); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("duplicate username = %v, want conflict", err)
	}
}

func TestSQLite_SessionIssueResolveRevokeAndExpiry(t *testing.T) {
	s := sqliteStore(t)
	ctx := context.Background()
	if err := s.Create(ctx, sqliteUser("u1", "alice", "alice@example.com")); err != nil {
		t.Fatalf("create alice: %v", err)
	}
	alice, err := s.UserByID(ctx, "u1")
	if err != nil {
		t.Fatalf("snapshot alice: %v", err)
	}
	expired := api.Session{
		ID: "s-expired", UserID: "u1", TokenHash: "hash-expired",
		ReauthenticatedAt: sqliteNow.Add(-2 * time.Hour),
		ExpiresAt:         sqliteNow.Add(-time.Minute),
		CreatedAt:         sqliteNow.Add(-2 * time.Hour),
		UpdatedAt:         sqliteNow.Add(-2 * time.Hour),
		User:              alice,
	}
	if err := s.Issue(ctx, expired); err != nil {
		t.Fatalf("issue expired session: %v", err)
	}
	// A past expires_at must survive the round trip: it is what session.Resolve
	// reads to refuse the token.
	stored, err := s.ByTokenHash(ctx, "hash-expired")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if !stored.ExpiresAt.Equal(expired.ExpiresAt) || !stored.CreatedAt.Equal(expired.CreatedAt) ||
		!stored.ReauthenticatedAt.Equal(expired.ReauthenticatedAt) {
		t.Fatalf("stored session = %+v", stored)
	}
	if stored.UserID != "u1" || stored.ID != "s-expired" {
		t.Fatalf("stored session identity = %+v", stored)
	}

	// token_hash is unique.
	duplicate := api.Session{ID: "s-dup", UserID: "u1", TokenHash: "hash-expired",
		ExpiresAt: sqliteNow.Add(time.Hour), CreatedAt: sqliteNow, UpdatedAt: sqliteNow, User: alice}
	if err := s.Issue(ctx, duplicate); err == nil {
		t.Fatal("duplicate token hash accepted")
	}

	// A suspended account cannot hold a session: the row lock reports 0 rows.
	suspended := sqliteUser("u2", "suspended", "suspended@example.com")
	suspended.Status = "suspended"
	if err := s.Create(ctx, suspended); err != nil {
		t.Fatalf("create suspended: %v", err)
	}
	err = s.Issue(ctx, api.Session{ID: "s-suspended", UserID: "u2", TokenHash: "hash-suspended",
		ExpiresAt: sqliteNow.Add(time.Hour), CreatedAt: sqliteNow, UpdatedAt: sqliteNow,
		User: api.User{Status: "active", Email: suspended.Email, PasswordHash: suspended.PasswordHash}})
	if !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("session for a suspended account = %v, want unauthenticated", err)
	}
	if count := sqliteCount(t, s, "SELECT COUNT(*) FROM auth_sessions WHERE user_id = ?", "u2"); count != 0 {
		t.Fatalf("sessions minted for a suspended account = %d", count)
	}

	deleted, err := s.RevokeForUser(ctx, "u1")
	if err != nil || deleted != 1 {
		t.Fatalf("revoke = %d, %v", deleted, err)
	}
	if _, err := s.ByTokenHash(ctx, "hash-expired"); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("revoked session still resolves: %v", err)
	}
	if deleted, err = s.RevokeForUser(ctx, "u1"); err != nil || deleted != 0 {
		t.Fatalf("second revoke = %d, %v", deleted, err)
	}
}

func TestSQLite_IdentityBindingIsUniqueAndNeverRelinked(t *testing.T) {
	s := sqliteStore(t)
	ctx := context.Background()
	binding := api.Identity{
		ID: "i1", UserID: "u1", Provider: "oidc", Subject: "sub-1",
		ProviderUsername: "alice", AvatarURL: "https://idp.example.com/alice.png",
		CreatedAt: sqliteNow, UpdatedAt: sqliteNow,
	}
	if err := s.Upsert(ctx, binding); err != nil {
		t.Fatalf("first binding: %v", err)
	}
	found, ok, err := s.FindByProvider(ctx, "oidc", "sub-1")
	if err != nil || !ok {
		t.Fatalf("find binding = %v, %v, %v", found, ok, err)
	}
	if found.ID != "i1" || found.UserID != "u1" || found.ProviderUsername != "alice" || found.AvatarURL != binding.AvatarURL {
		t.Fatalf("binding = %+v", found)
	}

	// A second account claiming the same (provider, subject) is refused and does
	// not steal the binding: ON CONFLICT ... DO NOTHING reports 0 rows.
	err = s.Upsert(ctx, api.Identity{ID: "i2", UserID: "u2", Provider: "oidc", Subject: "sub-1",
		CreatedAt: sqliteNow, UpdatedAt: sqliteNow})
	if !errors.Is(err, api.ErrConflict) {
		t.Fatalf("re-bind = %v, want conflict", err)
	}
	still, ok, err := s.FindByProvider(ctx, "oidc", "sub-1")
	if err != nil || !ok || still.UserID != "u1" || still.ID != "i1" {
		t.Fatalf("binding moved to another account: %+v, %v, %v", still, ok, err)
	}
	if count := sqliteCount(t, s, "SELECT COUNT(*) FROM user_identities"); count != 1 {
		t.Fatalf("bindings after the refused re-bind = %d", count)
	}

	// The same subject under a different provider is a distinct binding.
	if err := s.Upsert(ctx, api.Identity{ID: "i3", UserID: "u2", Provider: "linuxdo", Subject: "sub-1",
		CreatedAt: sqliteNow, UpdatedAt: sqliteNow}); err != nil {
		t.Fatalf("binding for another provider: %v", err)
	}
	// An empty subject is outside the partial unique index, so two rows may hold it.
	for _, id := range []string{"i4", "i5"} {
		if err := s.Upsert(ctx, api.Identity{ID: id, UserID: "u1", Provider: "oidc", Subject: "",
			CreatedAt: sqliteNow, UpdatedAt: sqliteNow}); err != nil {
			t.Fatalf("empty subject %s: %v", id, err)
		}
	}
	bindings, err := s.ListByUser(ctx, "u1")
	if err != nil {
		t.Fatalf("list by user: %v", err)
	}
	if len(bindings) != 3 || bindings[0].ID != "i1" || bindings[1].ID != "i4" || bindings[2].ID != "i5" {
		t.Fatalf("bindings of u1 = %+v", bindings)
	}
	if empty, err := s.ListByUser(ctx, "nobody"); err != nil || len(empty) != 0 {
		t.Fatalf("bindings of an unknown account = %d, %v", len(empty), err)
	}
}

func TestSQLite_OAuthStateIsConsumedExactlyOnce(t *testing.T) {
	s := sqliteStore(t)
	ctx := context.Background()
	state := api.OAuthState{
		ID: "st1", Provider: "oidc", StateHash: "state-hash", CodeVerifier: "pkce-verifier",
		Nonce: "oidc-nonce-1", ReauthUserID: "u1", ReauthSessionID: "s1", NextPath: "/dashboard", AcceptedTerms: true,
		ExpiresAt: sqliteNow.Add(10 * time.Minute), CreatedAt: sqliteNow,
	}
	if err := s.SaveState(ctx, state); err != nil {
		t.Fatalf("save state: %v", err)
	}
	consumedAt := sqliteNow.Add(30 * time.Second)
	first, ok, err := s.ConsumeState(ctx, "state-hash", consumedAt)
	if err != nil || !ok {
		t.Fatalf("first consume = %+v, %v, %v", first, ok, err)
	}
	if first.ID != "st1" || first.CodeVerifier != "pkce-verifier" || first.Nonce != "oidc-nonce-1" || first.ReauthUserID != "u1" ||
		first.ReauthSessionID != "s1" || first.NextPath != "/dashboard" || !first.AcceptedTerms {
		t.Fatalf("consumed state = %+v", first)
	}
	if !first.UsedAt.Equal(consumedAt) {
		t.Fatalf("used at = %s, want %s", first.UsedAt, consumedAt)
	}
	if _, ok, err = s.ConsumeState(ctx, "state-hash", consumedAt.Add(time.Second)); err != nil || ok {
		t.Fatalf("second consume = %v, %v (a state is one-shot)", ok, err)
	}
	if count := sqliteCount(t, s, "SELECT COUNT(*) FROM oauth_states WHERE state_hash = ? AND used_at IS NOT NULL", "state-hash"); count != 1 {
		t.Fatalf("state rows marked used = %d, want 1", count)
	}
	if _, ok, err = s.ConsumeState(ctx, "missing-hash", consumedAt); err != nil || ok {
		t.Fatalf("unknown state = %v, %v", ok, err)
	}
}

func TestSQLite_VerificationCodeAttemptsAreAtomicAndBounded(t *testing.T) {
	s := sqliteStore(t)
	ctx := context.Background()
	code := api.Code{
		ID: "c1", Target: "alice@example.com", Channel: "email", Purpose: "login",
		CodeHash: "code-hash", CredentialHash: "credential-hash",
		ExpiresAt: sqliteNow.Add(10 * time.Minute), CreatedAt: sqliteNow,
	}
	if err := s.Save(ctx, code); err != nil {
		t.Fatalf("save code: %v", err)
	}
	latest, ok, err := s.Latest(ctx, code.Target, code.Purpose)
	if err != nil || !ok {
		t.Fatalf("latest = %+v, %v, %v", latest, ok, err)
	}
	if latest.ID != "c1" || latest.Attempts != 0 || latest.CodeHash != "code-hash" ||
		latest.CredentialHash != "credential-hash" || !latest.UsedAt.IsZero() {
		t.Fatalf("new code = %+v", latest)
	}

	// Eight racing mismatches, a budget of five: exactly five must be counted,
	// which only holds if attempts = attempts + 1 is one atomic statement.
	const racers = 8
	var wg sync.WaitGroup
	admitted := make([]bool, racers)
	errs := make([]error, racers)
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			admitted[i], errs[i] = s.Consume(context.Background(), "c1", false, time.Time{})
		}(i)
	}
	wg.Wait()
	counted := 0
	for i := 0; i < racers; i++ {
		if errs[i] != nil {
			t.Errorf("racer %d: %v", i, errs[i])
			continue
		}
		if admitted[i] {
			counted++
		}
	}
	if counted != maxCodeAttempts {
		t.Fatalf("admitted attempts = %d, want %d", counted, maxCodeAttempts)
	}
	latest, ok, err = s.Latest(ctx, code.Target, code.Purpose)
	if err != nil || !ok || latest.Attempts != maxCodeAttempts {
		t.Fatalf("attempts after the race = %+v, %v, %v", latest, ok, err)
	}
	if admittedNow, err := s.Consume(ctx, "c1", false, time.Time{}); err != nil || admittedNow {
		t.Fatalf("sixth attempt = %v, %v (the budget must stay exhausted)", admittedNow, err)
	}
	if admittedNow, err := s.Consume(ctx, "c1", true, sqliteNow); err != nil || admittedNow {
		t.Fatalf("matched attempt on an exhausted code = %v, %v", admittedNow, err)
	}

	// A matching attempt spends used_at, and the second one no longer matches the
	// used_at IS NULL guard.
	matched := api.Code{ID: "c2", Target: "bob@example.com", Channel: "email", Purpose: "login",
		CodeHash: "code-hash-2", ExpiresAt: sqliteNow.Add(10 * time.Minute), CreatedAt: sqliteNow.Add(time.Minute)}
	if err := s.Save(ctx, matched); err != nil {
		t.Fatalf("save matched code: %v", err)
	}
	consumedAt := sqliteNow.Add(90 * time.Second)
	if spent, err := s.Consume(ctx, "c2", true, consumedAt); err != nil || !spent {
		t.Fatalf("matched consume = %v, %v", spent, err)
	}
	spentCode, ok, err := s.Latest(ctx, matched.Target, matched.Purpose)
	if err != nil || !ok || spentCode.Attempts != 1 || !spentCode.UsedAt.Equal(consumedAt) {
		t.Fatalf("spent code = %+v, %v, %v", spentCode, ok, err)
	}
	if again, err := s.Consume(ctx, "c2", true, consumedAt.Add(time.Second)); err != nil || again {
		t.Fatalf("second matched consume = %v, %v", again, err)
	}
}

// The two write paths that answered 409 for every failure must now split a
// uniqueness violation (409) from a dead database (503).

func TestSQLite_Create_UniqueViolationIsConflict(t *testing.T) {
	s := sqliteStore(t)
	ctx := context.Background()
	if err := s.Create(ctx, sqliteUser("u1", "alice", "alice@example.com")); err != nil {
		t.Fatalf("create: %v", err)
	}
	err := s.Create(ctx, sqliteUser("u2", "bob", "alice@example.com"))
	if !errors.Is(err, api.ErrConflict) {
		t.Fatalf("duplicate email = %v, want api.ErrConflict", err)
	}
	if errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("a uniqueness violation must not be reported as unavailable: %v", err)
	}
}

func TestSQLite_Create_ClosedConnectionIsUnavailable(t *testing.T) {
	s := closedStore(t)
	err := s.Create(context.Background(), sqliteUser("u1", "alice", "alice@example.com"))
	if !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("closed connection = %v, want api.ErrUnavailable", err)
	}
	if errors.Is(err, api.ErrConflict) {
		t.Fatalf("a database failure must not be reported as a conflict: %v", err)
	}
}

func TestSQLite_CreateFirstAdmin_UniqueViolationIsConflict(t *testing.T) {
	s := sqliteStore(t)
	ctx := context.Background()
	// A plain user already owns the username and no administrator exists yet, so
	// the conditional insert runs and hits idx_users_username.
	if err := s.Create(ctx, sqliteUser("u1", "root", "root@example.com")); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	admin := sqliteUser("u2", "root", "second@example.com")
	admin.Role = "admin"
	created, err := s.CreateFirstAdmin(ctx, admin)
	if created {
		t.Fatal("the conditional insert reported success")
	}
	if !errors.Is(err, api.ErrConflict) {
		t.Fatalf("duplicate username = %v, want api.ErrConflict", err)
	}
	if errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("a uniqueness violation must not be reported as unavailable: %v", err)
	}
	// The transaction rolled back: no second row and still no administrator.
	if count := sqliteCount(t, s, "SELECT COUNT(*) FROM users"); count != 1 {
		t.Fatalf("users after the rolled-back insert = %d", count)
	}
	if hasAdmin, err := s.HasAdmin(ctx); err != nil || hasAdmin {
		t.Fatalf("HasAdmin = %v, %v after rollback", hasAdmin, err)
	}
}

func TestSQLite_CreateFirstAdmin_ClosedConnectionIsUnavailable(t *testing.T) {
	s := closedStore(t)
	admin := sqliteUser("u1", "root", "root@example.com")
	admin.Role = "admin"
	created, err := s.CreateFirstAdmin(context.Background(), admin)
	if created {
		t.Fatal("created = true on a closed database")
	}
	if !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("closed connection = %v, want api.ErrUnavailable", err)
	}
	if errors.Is(err, api.ErrConflict) {
		t.Fatalf("a database failure must not be reported as a conflict: %v", err)
	}
}

// TestSQLite_UpdateClassifiesDuplicateEmailAsConflict pins the classification
// fix: a unique violation while changing an address is a 409, while a dead pool
// is a 503 (module.go used to wrap both as unavailable).
func TestSQLite_UpdateClassifiesDuplicateEmailAsConflict(t *testing.T) {
	s := sqliteStore(t)
	ctx := context.Background()
	first := sqliteUser("u1", "alice", "alice@example.com")
	second := sqliteUser("u2", "bob", "bob@example.com")
	for _, user := range []api.User{first, second} {
		if err := s.Create(ctx, user); err != nil {
			t.Fatalf("seed %s: %v", user.ID, err)
		}
	}
	clash := second
	clash.Email = "alice@example.com"
	if _, err := s.Update(ctx, clash, second, false); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("duplicate email = %v, want ErrConflict", err)
	} else if errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("duplicate email reported as unavailable: %v", err)
	}

	closed := closedStore(t)
	if _, err := closed.Update(ctx, first, first, false); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("closed pool = %v, want ErrUnavailable", err)
	}
}

// TestSQLite_UserCountAndSessionByID pins the two port additions against the
// real database: registration's first-account count and the stored-session read
// that authorizes a five-minute reauthentication window.
func TestSQLite_UserCountAndSessionByID(t *testing.T) {
	s := sqliteStore(t)
	ctx := context.Background()

	if count, err := s.UserCount(ctx); err != nil || count != 0 {
		t.Fatalf("UserCount on an empty database = %d, %v; want 0, nil", count, err)
	}
	for _, user := range []api.User{
		sqliteUser("u1", "alice", "alice@example.com"),
		sqliteUser("u2", "bob", "bob@example.com"),
	} {
		if err := s.Create(ctx, user); err != nil {
			t.Fatalf("seed %s: %v", user.ID, err)
		}
	}
	if count, err := s.UserCount(ctx); err != nil || count != 2 {
		t.Fatalf("UserCount = %d, %v; want 2, nil", count, err)
	}

	reauth := sqliteNow.Add(-2 * time.Minute)
	issued := api.Session{
		ID: "s1", UserID: "u1", TokenHash: "hash-s1", ReauthenticatedAt: reauth,
		ExpiresAt: sqliteNow.Add(time.Hour), CreatedAt: sqliteNow, UpdatedAt: sqliteNow,
		User: sqliteUser("u1", "alice", "alice@example.com"),
	}
	if err := s.Issue(ctx, issued); err != nil {
		t.Fatalf("issue session: %v", err)
	}
	byID, err := s.ByID(ctx, "s1")
	if err != nil {
		t.Fatalf("ByID: %v", err)
	}
	if byID.ID != "s1" || byID.UserID != "u1" || byID.TokenHash != "hash-s1" {
		t.Fatalf("ByID returned %+v", byID)
	}
	if !byID.ReauthenticatedAt.Equal(reauth) {
		t.Fatalf("ByID ReauthenticatedAt = %s, want %s", byID.ReauthenticatedAt, reauth)
	}
	if !byID.ExpiresAt.Equal(issued.ExpiresAt) || !byID.CreatedAt.Equal(sqliteNow) {
		t.Fatalf("ByID timestamps = expires %s created %s", byID.ExpiresAt, byID.CreatedAt)
	}
	byToken, err := s.ByTokenHash(ctx, "hash-s1")
	if err != nil {
		t.Fatalf("ByTokenHash: %v", err)
	}
	if byToken.ID != byID.ID || !byToken.ReauthenticatedAt.Equal(byID.ReauthenticatedAt) {
		t.Fatalf("ByTokenHash returned a different row: %+v vs %+v", byToken, byID)
	}

	// A session without a reauthentication round-trips as the zero time, not as
	// a bogus instant (the column is nullable and read back through COALESCE).
	plain := api.Session{
		ID: "s2", UserID: "u2", TokenHash: "hash-s2",
		ExpiresAt: sqliteNow.Add(time.Hour), CreatedAt: sqliteNow, UpdatedAt: sqliteNow,
		User: sqliteUser("u2", "bob", "bob@example.com"),
	}
	if err := s.Issue(ctx, plain); err != nil {
		t.Fatalf("issue plain session: %v", err)
	}
	got, err := s.ByID(ctx, "s2")
	if err != nil {
		t.Fatalf("ByID plain: %v", err)
	}
	if !got.ReauthenticatedAt.IsZero() {
		t.Fatalf("plain session ReauthenticatedAt = %s, want zero", got.ReauthenticatedAt)
	}

	// Missing and empty ids are the same uniform unauthenticated answer as a
	// missing token, so the module maps them to one error.
	for _, id := range []string{"missing", ""} {
		if _, err := s.ByID(ctx, id); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("ByID(%q) = %v, want ErrUnauthenticated", id, err)
		}
	}
}

// TestSQLite_CredentialSnapshotCASGuardsUpdateAndIssue proves the store-level
// CAS against the real database: a stale whole-row write cannot restore an old
// password hash, and a session cannot be minted for a stale credential snapshot.
func TestSQLite_CredentialSnapshotCASGuardsUpdateAndIssue(t *testing.T) {
	s := sqliteStore(t)
	ctx := context.Background()
	if err := s.Create(ctx, sqliteUser("u1", "alice", "alice@example.com")); err != nil {
		t.Fatalf("create: %v", err)
	}
	before, err := s.UserByID(ctx, "u1")
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}

	// A login read `before`, then a password rotation commits using the same
	// snapshot. The rotation wins and replaces the hash.
	rotated := before
	rotated.PasswordHash = "$2a$10$rotated"
	rotated.UpdatedAt = before.UpdatedAt.Add(time.Minute)
	if _, err := s.Update(ctx, rotated, before, true); err != nil {
		t.Fatalf("rotation update: %v", err)
	}

	// The login's stale whole-row write (still carrying the old hash) must lose.
	stale := before
	stale.LastLoginAt = before.UpdatedAt.Add(2 * time.Minute)
	stale.UpdatedAt = before.UpdatedAt.Add(2 * time.Minute)
	if _, err := s.Update(ctx, stale, before, false); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("stale login update = %v, want ErrConflict", err)
	}
	after, err := s.UserByID(ctx, "u1")
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if after.PasswordHash != "$2a$10$rotated" {
		t.Fatalf("password hash = %q, the stale write restored %q", after.PasswordHash, before.PasswordHash)
	}
	if !after.LastLoginAt.IsZero() {
		t.Fatalf("the refused stale write changed LastLoginAt to %s", after.LastLoginAt)
	}

	// The stale snapshot cannot mint a session either.
	staleSession := api.Session{
		ID: "s-stale", UserID: "u1", TokenHash: "hash-stale",
		ExpiresAt: sqliteNow.Add(time.Hour), CreatedAt: sqliteNow, UpdatedAt: sqliteNow,
		User: before,
	}
	if err := s.Issue(ctx, staleSession); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("stale session issue = %v, want ErrUnauthenticated", err)
	}
	if count := sqliteCount(t, s, "SELECT COUNT(*) FROM auth_sessions WHERE token_hash = ?", "hash-stale"); count != 0 {
		t.Fatalf("sessions inserted for the stale snapshot = %d", count)
	}

	freshSession := api.Session{
		ID: "s-fresh", UserID: "u1", TokenHash: "hash-fresh",
		ExpiresAt: sqliteNow.Add(time.Hour), CreatedAt: sqliteNow, UpdatedAt: sqliteNow,
		User: after,
	}
	if err := s.Issue(ctx, freshSession); err != nil {
		t.Fatalf("fresh session issue: %v", err)
	}
	if _, err := s.ByTokenHash(ctx, "hash-fresh"); err != nil {
		t.Fatalf("fresh session not stored: %v", err)
	}
}

// TestSQLite_ActivityLedgerUpsertWindowsAndTrend exercises the login-activity
// ledger against the real schema: same-day upsert accumulates the count and
// keeps first_active_at, windows count distinct users inclusively, and the
// daily aggregation groups by day with summed logins.
func TestSQLite_ActivityLedgerUpsertWindowsAndTrend(t *testing.T) {
	s := sqliteStore(t)
	ctx := context.Background()
	today := sqliteNow.UTC()
	yesterday := today.AddDate(0, 0, -1)
	dayBefore := today.AddDate(0, 0, -2)
	dayStr := func(ts time.Time) string { return ts.Format("2006-01-02") }

	records := []struct {
		user string
		day  time.Time
	}{
		{"u1", today}, {"u1", today}, {"u1", yesterday},
		{"u2", today}, {"u3", yesterday},
	}
	for _, r := range records {
		if err := s.RecordLogin(ctx, r.user, dayStr(r.day), r.day); err != nil {
			t.Fatalf("record %s %s: %v", r.user, dayStr(r.day), err)
		}
	}

	// One row per (user, day): the two u1/today logins share a single row.
	if count := sqliteCount(t, s, "SELECT COUNT(*) FROM user_activity_days"); count != 4 {
		t.Fatalf("ledger rows = %d, want 4", count)
	}

	var logins int64
	var firstActive, lastActive string
	rows, err := s.db.Query(ctx,
		"SELECT login_count, first_active_at, last_active_at FROM user_activity_days WHERE user_id = ? AND day = ?",
		"u1", dayStr(today))
	if err != nil {
		t.Fatalf("query u1/today: %v", err)
	}
	if rows.Next() {
		if err := rows.Scan(&logins, &firstActive, &lastActive); err != nil {
			t.Fatalf("scan: %v", err)
		}
	}
	rows.Close()
	if logins != 2 {
		t.Fatalf("u1/today login_count = %d, want 2", logins)
	}
	if firstActive == "" || lastActive == "" {
		t.Fatalf("active stamps empty: first=%q last=%q", firstActive, lastActive)
	}

	// Inclusive distinct-user windows.
	if got, err := s.CountActiveUsersInWindow(ctx, dayStr(today), dayStr(today)); err != nil || got != 2 {
		t.Fatalf("today distinct = %d, %v, want 2", got, err)
	}
	if got, err := s.CountActiveUsersInWindow(ctx, dayStr(yesterday), dayStr(today)); err != nil || got != 3 {
		t.Fatalf("yesterday..today distinct = %d, %v, want 3", got, err)
	}
	if got, err := s.CountActiveUsersInWindow(ctx, dayStr(dayBefore), dayStr(dayBefore)); err != nil || got != 0 {
		t.Fatalf("day-before distinct = %d, %v, want 0", got, err)
	}

	daily, err := s.DailyActivity(ctx, dayStr(yesterday), dayStr(today))
	if err != nil {
		t.Fatalf("daily activity: %v", err)
	}
	if len(daily) != 2 {
		t.Fatalf("daily rows = %d, want 2", len(daily))
	}
	if daily[0].Day != dayStr(yesterday) || daily[0].ActiveUsers != 2 || daily[0].Logins != 2 {
		t.Fatalf("yesterday bucket = %+v", daily[0])
	}
	if daily[1].Day != dayStr(today) || daily[1].ActiveUsers != 2 || daily[1].Logins != 3 {
		t.Fatalf("today bucket = %+v", daily[1])
	}
}

// TestSQLite_ActivityLedgerClosedConnectionIsUnavailable pins the failure
// classification: a dead pool on the upsert is unavailable, not a conflict.
func TestSQLite_ActivityLedgerClosedConnectionIsUnavailable(t *testing.T) {
	s := closedStore(t)
	err := s.RecordLogin(context.Background(), "u1", "2026-12-14", sqliteNow)
	if !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("closed pool = %v, want unavailable", err)
	}
	if errors.Is(err, api.ErrConflict) {
		t.Fatalf("dead pool classified as conflict: %v", err)
	}
}

// TestSQLite_IdentitySubjectIsPostgresSafeRoundTrip pins the C1 fix at the
// persistence layer: the normalized OIDC subject uses 0x1f + base64url(sub),
// contains no NUL byte (PostgreSQL TEXT rejects 0x00) and round-trips through
// Upsert/FindByProvider/ListByUser unchanged.
func TestSQLite_IdentitySubjectIsPostgresSafeRoundTrip(t *testing.T) {
	s := sqliteStore(t)
	ctx := context.Background()
	if err := s.Create(ctx, sqliteUser("u1", "alice", "alice@example.com")); err != nil {
		t.Fatalf("create: %v", err)
	}
	subject := "https://idp.example.com\x1f" + base64.RawURLEncoding.EncodeToString([]byte("sub-42"))
	if strings.ContainsRune(subject, '\x00') {
		t.Fatalf("test subject contains NUL: %q", subject)
	}
	binding := api.Identity{
		ID: "i1", UserID: "u1", Provider: "oidc", Subject: subject,
		ProviderUsername: "alice", CreatedAt: sqliteNow, UpdatedAt: sqliteNow,
	}
	if err := s.Upsert(ctx, binding); err != nil {
		t.Fatalf("upsert normalized subject: %v", err)
	}
	stored, found, err := s.FindByProvider(ctx, "oidc", subject)
	if err != nil || !found {
		t.Fatalf("find normalized subject: found=%v err=%v", found, err)
	}
	if stored.Subject != subject || stored.UserID != "u1" {
		t.Fatalf("round-tripped binding = %+v, want subject %q", stored, subject)
	}
	if strings.ContainsRune(stored.Subject, '\x00') {
		t.Fatalf("stored subject contains NUL: %q", stored.Subject)
	}
	bindings, err := s.ListByUser(ctx, "u1")
	if err != nil || len(bindings) != 1 || bindings[0].Subject != subject {
		t.Fatalf("list by user = %+v, %v", bindings, err)
	}
	// The old raw-sub key must not resolve the normalized binding.
	if _, found, err := s.FindByProvider(ctx, "oidc", "sub-42"); err != nil || found {
		t.Fatalf("raw sub unexpectedly matched the normalized binding: found=%v err=%v", found, err)
	}
}
