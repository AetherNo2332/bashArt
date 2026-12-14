package workergrant

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
)

type memoryReplay struct {
	seen map[string]bool
}

func newMemoryReplay() *memoryReplay { return &memoryReplay{seen: map[string]bool{}} }

func (m *memoryReplay) Remember(_ context.Context, key string, _ time.Duration) (bool, error) {
	if m.seen[key] {
		return false, nil
	}
	m.seen[key] = true
	return true, nil
}

var now = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

func secret(fill byte) []byte { return bytes.Repeat([]byte{fill}, 32) }

func newGrants(t *testing.T, keys []Key, accepted []Key) (*T, *memoryReplay) {
	t.Helper()
	replay := newMemoryReplay()
	grants, err := New(Deps{
		Keys:         keys,
		AcceptedKeys: accepted,
		Replay:       replay,
		Now:          func() time.Time { return now },
		Rand:         bytes.NewReader(bytes.Repeat([]byte{9}, 64)),
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return grants, replay
}

func TestIssueVerify_RoundTripsAndBindsTheBody(t *testing.T) {
	grants, _ := newGrants(t, []Key{{ID: "k1", Secret: secret(1)}}, nil)
	body := []byte(`{"run":"r1"}`)
	grant, err := grants.Issue(context.Background(), api.GrantRequest{
		Kind: RunLeaseKind, RunID: "r1", UserID: "u1", Body: body,
	})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	claims, err := grants.Verify(context.Background(), grant.Token, body)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if claims.RunID != "r1" || claims.UserID != "u1" || claims.Kind != RunLeaseKind {
		t.Fatalf("claims = %+v", claims)
	}
	if claims.ExpiresAt.Sub(claims.IssuedAt) != 5*time.Minute {
		t.Fatalf("ttl = %s", claims.ExpiresAt.Sub(claims.IssuedAt))
	}
}

func TestVerify_RejectsTamperedToken(t *testing.T) {
	grants, _ := newGrants(t, []Key{{ID: "k1", Secret: secret(1)}}, nil)
	grant, err := grants.Issue(context.Background(), api.GrantRequest{Kind: TaskGrantKind, TaskID: "t1", UserID: "u1"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	parts := strings.Split(grant.Token, ".")
	parts[2] = parts[2][:len(parts[2])-1] + "A"
	if _, err := grants.Verify(context.Background(), strings.Join(parts, "."), nil); !errors.Is(err, api.ErrInvalid) && !errors.Is(err, api.ErrDenied) {
		t.Fatalf("tampered payload = %v", err)
	}

	forged := strings.Join([]string{parts[0], parts[1], parts[2], parts[3][:len(parts[3])-2] + "AA"}, ".")
	if _, err := grants.Verify(context.Background(), forged, nil); !errors.Is(err, api.ErrDenied) && !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("forged signature = %v", err)
	}
	if _, err := grants.Verify(context.Background(), "garbage", nil); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("garbage token = %v", err)
	}
}

func TestVerify_RejectsExpiredGrant(t *testing.T) {
	grants, _ := newGrants(t, []Key{{ID: "k1", Secret: secret(1)}}, nil)
	grant, err := grants.Issue(context.Background(), api.GrantRequest{Kind: RunLeaseKind, RunID: "r1", UserID: "u1"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	later, err := New(Deps{
		Keys:   []Key{{ID: "k1", Secret: secret(1)}},
		Replay: newMemoryReplay(),
		Now:    func() time.Time { return now.Add(6 * time.Minute) },
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, err := later.Verify(context.Background(), grant.Token, nil); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("expired grant = %v", err)
	}
}

func TestVerify_RejectsReplay(t *testing.T) {
	grants, _ := newGrants(t, []Key{{ID: "k1", Secret: secret(1)}}, nil)
	grant, err := grants.Issue(context.Background(), api.GrantRequest{Kind: RunLeaseKind, RunID: "r1", UserID: "u1"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if _, err := grants.Verify(context.Background(), grant.Token, nil); err != nil {
		t.Fatalf("first verify: %v", err)
	}
	if _, err := grants.Verify(context.Background(), grant.Token, nil); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("replay = %v", err)
	}
}

func TestVerify_RejectsBodyMismatchAndUnknownKey(t *testing.T) {
	grants, _ := newGrants(t, []Key{{ID: "k1", Secret: secret(1)}}, nil)
	grant, err := grants.Issue(context.Background(), api.GrantRequest{Kind: RunLeaseKind, RunID: "r1", UserID: "u1", Body: []byte("body")})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if _, err := grants.Verify(context.Background(), grant.Token, []byte("other")); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("body mismatch = %v", err)
	}

	other, err := New(Deps{
		Keys:   []Key{{ID: "k2", Secret: secret(2)}},
		Replay: newMemoryReplay(),
		Now:    func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, err := other.Verify(context.Background(), grant.Token, []byte("body")); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("unknown key = %v", err)
	}
}

func TestNew_RejectsWeakOrMissingKeys(t *testing.T) {
	replay := newMemoryReplay()
	if _, err := New(Deps{Replay: replay, Now: time.Now}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("no key accepted: %v", err)
	}
	weak := []Key{{ID: "k1", Secret: make([]byte, 31)}}
	if _, err := New(Deps{Keys: weak, Replay: replay, Now: time.Now}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("31-byte key accepted: %v", err)
	}
	if _, err := New(Deps{Keys: []Key{{ID: "k1", Secret: secret(1)}, {ID: "k1", Secret: secret(2)}}, Replay: replay, Now: time.Now}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("duplicate key id accepted: %v", err)
	}
	if _, err := New(Deps{Keys: []Key{{ID: "k1", Secret: secret(1)}}, Replay: replay, Now: time.Now, Rand: rand.Reader}); err != nil {
		t.Fatalf("valid keys rejected: %v", err)
	}
}

func TestNew_AcceptsRotationKeys(t *testing.T) {
	grants, _ := newGrants(t,
		[]Key{{ID: "k2", Secret: secret(2)}},
		[]Key{{ID: "k1", Secret: secret(1)}},
	)
	grant, err := grants.Issue(context.Background(), api.GrantRequest{Kind: RunLeaseKind, RunID: "r1", UserID: "u1"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if _, err := grants.Verify(context.Background(), grant.Token, nil); err != nil {
		t.Fatalf("verify with primary key: %v", err)
	}
	old, err := New(Deps{
		Keys:   []Key{{ID: "k1", Secret: secret(1)}},
		Replay: newMemoryReplay(),
		Now:    func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, err := old.Issue(context.Background(), api.GrantRequest{Kind: RunLeaseKind, RunID: "r2", UserID: "u1"}); err != nil {
		t.Fatalf("issue old key: %v", err)
	}
}

func TestIssue_EnforcesBodyCapAndKind(t *testing.T) {
	grants, _ := newGrants(t, []Key{{ID: "k1", Secret: secret(1)}}, nil)
	if _, err := grants.Issue(context.Background(), api.GrantRequest{
		Kind: RunLeaseKind, RunID: "r1", UserID: "u1", Body: make([]byte, 2049),
	}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("oversized run lease body = %v", err)
	}
	if _, err := grants.Issue(context.Background(), api.GrantRequest{
		Kind: TaskGrantKind, TaskID: "t1", UserID: "u1", Body: make([]byte, 4096),
	}); err != nil {
		t.Fatalf("task grant body at the cap rejected: %v", err)
	}
	if _, err := grants.Issue(context.Background(), api.GrantRequest{
		Kind: "unknown", UserID: "u1",
	}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("unknown kind = %v", err)
	}
}
