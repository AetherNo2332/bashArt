package rule

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func validEntry() Entry {
	return Entry{ID: "mem_01", OwnerUserID: "alice", Scope: Scope{Type: "canvas", ID: "canvas_01"}, Key: "note", Content: "hello", Version: 1}
}

func mustRules(t *testing.T) *T {
	t.Helper()
	r, err := New(Deps{})
	if err != nil || r == nil {
		t.Fatalf("New: %v", err)
	}
	return r
}

func TestValidateRejectsIncompleteAndOversizedEntries(t *testing.T) {
	r := mustRules(t)
	if err := r.Validate(validEntry()); err != nil {
		t.Fatalf("valid entry rejected: %v", err)
	}
	longKey := strings.Repeat("k", 201)
	cases := map[string]func(*Entry){
		"missing owner":      func(e *Entry) { e.OwnerUserID = "" },
		"NUL owner":          func(e *Entry) { e.OwnerUserID = "a\x00b" },
		"missing scope type": func(e *Entry) { e.Scope.Type = "" },
		"missing scope id":   func(e *Entry) { e.Scope.ID = "" },
		"empty key":          func(e *Entry) { e.Key = "" },
		"long key":           func(e *Entry) { e.Key = longKey },
		"NUL key":            func(e *Entry) { e.Key = "a\x00b" },
		"long content":       func(e *Entry) { e.Content = strings.Repeat("x", 20001) },
		"long namespace":     func(e *Entry) { e.Namespace = strings.Repeat("n", 65) },
		"negative version":   func(e *Entry) { e.Version = -1 },
	}
	for name, mutate := range cases {
		e := validEntry()
		mutate(&e)
		if err := r.Validate(e); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: want ErrInvalid, got %v", name, err)
		}
	}
}

func TestStorageKeyIsolatesOwnerScopeNamespaceAndKey(t *testing.T) {
	r := mustRules(t)
	base := validEntry()
	key1, err := r.StorageKey(base)
	if err != nil {
		t.Fatalf("StorageKey: %v", err)
	}
	key1again, _ := r.StorageKey(base)
	if key1 != key1again {
		t.Fatal("StorageKey is not deterministic")
	}
	explicitDefault := base
	explicitDefault.Namespace = "default"
	if k, _ := r.StorageKey(explicitDefault); k != key1 {
		t.Fatalf("empty namespace must equal the default namespace: %q vs %q", k, key1)
	}
	otherOwner := base
	otherOwner.OwnerUserID = "bob"
	otherScope := base
	otherScope.Scope.ID = "canvas_02"
	otherNS := base
	otherNS.Namespace = "prefs"
	otherKey := base
	otherKey.Key = "note2"
	for name, e := range map[string]Entry{"owner": otherOwner, "scope": otherScope, "namespace": otherNS, "key": otherKey} {
		k, err := r.StorageKey(e)
		if err != nil {
			t.Fatalf("%s StorageKey: %v", name, err)
		}
		if k == key1 {
			t.Errorf("%s change produced the same storage key", name)
		}
	}
	if !strings.Contains(key1, "alice") || !strings.Contains(key1, "canvas/canvas_01") {
		t.Fatalf("storage key is not owner/scope qualified: %q", key1)
	}
	bad := base
	bad.OwnerUserID = ""
	if _, err := r.StorageKey(bad); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid entry must not produce a storage key: %v", err)
	}
}

func TestVisibleRequiresOwnerExactScopeAndLiveTTL(t *testing.T) {
	r := mustRules(t)
	now := time.Date(2026, 12, 17, 2, 0, 0, 0, time.UTC)
	scope := Scope{Type: "canvas", ID: "canvas_01"}
	e := validEntry()
	if !r.Visible(e, "alice", scope, now) {
		t.Fatal("owner/scope match with no expiry must be visible")
	}
	if r.Visible(e, "bob", scope, now) {
		t.Fatal("another account must not see the entry")
	}
	if r.Visible(e, "", scope, now) {
		t.Fatal("empty owner must not see the entry")
	}
	if r.Visible(e, "alice", Scope{Type: "canvas", ID: "canvas_02"}, now) {
		t.Fatal("another scope must not see the entry")
	}
	if r.Visible(e, "alice", Scope{Type: "drama", ID: "canvas_01"}, now) {
		t.Fatal("another scope type must not see the entry")
	}
	expiry := now.Add(time.Hour)
	e.ExpiresAt = &expiry
	if !r.Visible(e, "alice", scope, now) {
		t.Fatal("entry before expiry must be visible")
	}
	if r.Visible(e, "alice", scope, expiry) {
		t.Fatal("entry at exact expiry must not be visible")
	}
	if r.Visible(e, "alice", scope, expiry.Add(time.Second)) {
		t.Fatal("expired entry must not be visible")
	}
}
