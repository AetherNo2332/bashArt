package session

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/session/internal"
)

// sameSiteLax is http.SameSiteLaxMode pinned to its underlying value: a
// subpackage test may not import net/http (G5), so the expected mode is stated
// here and surface/http proves the rendered Set-Cookie header.
const sameSiteLax = 2

// memoryStore is the one fake that satisfies the single Ports interface: the
// session table and the account reader, exactly as assembly joins them.
type memoryStore struct {
	byHash      map[string]api.Session
	revoked     []string
	user        api.User
	issueErr    error
	byHashErr   error
	userByIDErr error
}

func newMemoryStore() *memoryStore { return &memoryStore{byHash: map[string]api.Session{}} }

func (m *memoryStore) Issue(_ context.Context, session api.Session) error {
	if m.issueErr != nil {
		return m.issueErr
	}
	m.byHash[session.TokenHash] = session
	return nil
}

func (m *memoryStore) ByTokenHash(_ context.Context, tokenHash string) (api.Session, error) {
	if m.byHashErr != nil {
		return api.Session{}, m.byHashErr
	}
	session, ok := m.byHash[tokenHash]
	if !ok {
		return api.Session{}, fmt.Errorf("%w: session not found", api.ErrUnauthenticated)
	}
	return session, nil
}

func (m *memoryStore) RevokeForUser(_ context.Context, userID string) (int64, error) {
	var n int64
	for hash, session := range m.byHash {
		if session.UserID == userID {
			delete(m.byHash, hash)
			n++
		}
	}
	m.revoked = append(m.revoked, userID)
	return n, nil
}

func (m *memoryStore) UserByID(_ context.Context, userID string) (api.User, error) {
	if m.userByIDErr != nil {
		return api.User{}, m.userByIDErr
	}
	if userID != m.user.ID {
		return api.User{}, fmt.Errorf("%w: account not found", api.ErrUnauthenticated)
	}
	return m.user, nil
}

func newSession(t *testing.T, now time.Time) (*T, *memoryStore) {
	t.Helper()
	store := newMemoryStore()
	store.user = api.User{ID: "u1", Username: "alice", Status: "active"}
	s, err := New(Deps{
		Ports: store,
		Now:   func() time.Time { return now },
		NewID: func() (string, error) { return "sess-1", nil },
		Rand:  bytes.NewReader(bytes.Repeat([]byte{7}, 128)),
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return s, store
}

func TestIssue_StoresOnlyTheHashAndSetsSecureCookie(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	s, store := newSession(t, now)
	issued, err := s.Issue(context.Background(), IssueRequest{UserID: "u1"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if issued.Token == "" || issued.TokenHash == "" || issued.Token == issued.TokenHash {
		t.Fatalf("token/token hash = %q / %q", issued.Token, issued.TokenHash)
	}
	stored, ok := store.byHash[issued.TokenHash]
	if !ok {
		t.Fatal("session not stored under its token hash")
	}
	if stored.Token != "" {
		t.Fatalf("store received the plaintext token %q", stored.Token)
	}
	if !issued.Cookie.Secure || !issued.Cookie.HttpOnly || issued.Cookie.SameSite != sameSiteLax {
		t.Fatalf("cookie policy = %+v", issued.Cookie)
	}
	if issued.Cookie.Name != CookieName || issued.Cookie.Path != "/" {
		t.Fatalf("cookie identity = %+v", issued.Cookie)
	}
}

func TestResolve_ReturnsSessionAndAccount(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	s, _ := newSession(t, now)
	issued, err := s.Issue(context.Background(), IssueRequest{UserID: "u1"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	resolved, err := s.Resolve(context.Background(), issued.Token)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if resolved.UserID != "u1" || resolved.User.Username != "alice" {
		t.Fatalf("resolved = %+v", resolved)
	}
	if resolved.Token != "" {
		t.Fatal("resolve echoed the plaintext token")
	}
}

func TestResolve_RejectsUnknownExpiredAndSuspended(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	s, store := newSession(t, now)

	if _, err := s.Resolve(context.Background(), "not-a-token"); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("unknown token = %v", err)
	}

	issued, err := s.Issue(context.Background(), IssueRequest{UserID: "u1", TTL: time.Minute})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	store.user = api.User{ID: "u1", Status: "active"}
	expired, err := New(Deps{
		Ports: store,
		Now:   func() time.Time { return now.Add(2 * time.Minute) },
		NewID: func() (string, error) { return "s", nil },
		Rand:  bytes.NewReader(bytes.Repeat([]byte{7}, 64)),
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, err := expired.Resolve(context.Background(), issued.Token); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("expired token = %v", err)
	}

	store.user = api.User{ID: "u1", Status: "suspended"}
	suspended, err := New(Deps{
		Ports: store,
		Now:   func() time.Time { return now },
		NewID: func() (string, error) { return "s", nil },
		Rand:  bytes.NewReader(bytes.Repeat([]byte{7}, 64)),
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, err := suspended.Resolve(context.Background(), issued.Token); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("suspended account = %v", err)
	}
}

// A persistence failure while reading the session or its account must stay
// ErrUnavailable: it is not evidence that the token is invalid or the account
// is gone. Only the store's explicit not-found sentinel maps to unauthenticated.
func TestResolve_PropagatesStoreUnavailable(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	s, store := newSession(t, now)
	issued, err := s.Issue(context.Background(), IssueRequest{UserID: "u1"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	t.Run("session lookup", func(t *testing.T) {
		store.byHashErr = errors.New("sql: connection refused")
		defer func() { store.byHashErr = nil }()
		if _, err := s.Resolve(context.Background(), issued.Token); !errors.Is(err, api.ErrUnavailable) {
			t.Fatalf("store failure = %v, want ErrUnavailable", err)
		} else if errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("store failure reported as unauthenticated: %v", err)
		}
	})

	t.Run("account lookup", func(t *testing.T) {
		store.userByIDErr = errors.New("sql: connection refused")
		defer func() { store.userByIDErr = nil }()
		if _, err := s.Resolve(context.Background(), issued.Token); !errors.Is(err, api.ErrUnavailable) {
			t.Fatalf("account lookup failure = %v, want ErrUnavailable", err)
		} else if errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("account lookup failure reported as unauthenticated: %v", err)
		}
	})

	t.Run("missing account stays unauthenticated", func(t *testing.T) {
		original := store.user
		store.user = api.User{ID: "someone-else", Status: "active"}
		defer func() { store.user = original }()
		if _, err := s.Resolve(context.Background(), issued.Token); !errors.Is(err, api.ErrUnauthenticated) {
			t.Fatalf("missing session account = %v, want ErrUnauthenticated", err)
		}
	})
}

func TestRevokeAll_InvalidatesEveryTokenOfTheUser(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	s, _ := newSession(t, now)
	first, err := s.Issue(context.Background(), IssueRequest{UserID: "u1"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if err := s.RevokeAll(context.Background(), "u1", "password_changed"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if _, err := s.Resolve(context.Background(), first.Token); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("revoked token still resolves: %v", err)
	}
}

func TestNew_RejectsLifetimeAboveMaximum(t *testing.T) {
	_, err := New(Deps{
		Ports: newMemoryStore(),
		Now:   time.Now,
		NewID: func() (string, error) { return "s", nil },
		TTL:   internal.MaxTTL + time.Hour,
	})
	if !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("over-long TTL accepted: %v", err)
	}
	if _, err := New(Deps{Now: time.Now}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("missing ports accepted: %v", err)
	}
}
