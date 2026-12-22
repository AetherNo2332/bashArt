package infra

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func newLocal(t *testing.T, budget int64) *LocalStore {
	t.Helper()
	store, err := NewLocalStore(filepath.Join(t.TempDir(), "objects"), "https://local.example.com", budget)
	if err != nil {
		t.Fatalf("new local store: %v", err)
	}
	return store
}

func TestLocalStore_PutReadDelete(t *testing.T) {
	store := newLocal(t, 0)
	ctx := context.Background()
	if err := store.Put(ctx, "users/u1/a.png", []byte("bytes")); err != nil {
		t.Fatalf("put: %v", err)
	}
	body, err := store.Read(ctx, "users/u1/a.png")
	if err != nil || string(body) != "bytes" {
		t.Fatalf("read = %q, %v", body, err)
	}
	if err := store.Delete(ctx, "users/u1/a.png"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := store.Delete(ctx, "users/u1/a.png"); err != nil {
		t.Fatalf("delete must be idempotent: %v", err)
	}
	if _, err := store.Read(ctx, "users/u1/a.png"); err == nil {
		t.Fatal("deleted object still readable")
	}
}

func TestLocalStore_ReadDistinguishesMissingFromIOFailure(t *testing.T) {
	store := newLocal(t, 0)
	ctx := context.Background()

	// Missing object: the storage family and os.ErrNotExist both stay matchable
	// so callers can treat "never written" as a normal state.
	if _, err := store.Read(ctx, "avatars/u1/7.png"); err == nil {
		t.Fatal("missing object returned no error")
	} else if !errors.Is(err, ErrLocalStorage) || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing read error = %v, want ErrLocalStorage and os.ErrNotExist", err)
	}
	if _, err := store.ReadHead(ctx, "avatars/u1/7.png", 16); err == nil {
		t.Fatal("missing object head returned no error")
	} else if !errors.Is(err, ErrLocalStorage) || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing read head error = %v, want ErrLocalStorage and os.ErrNotExist", err)
	}

	// A real IO failure is still ErrLocalStorage but must not be misclassified
	// as a missing object. A directory cannot be read as a file on any target OS.
	if err := os.MkdirAll(filepath.Join(store.Root(), "not-a-file"), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if _, err := store.Read(ctx, "not-a-file"); err == nil {
		t.Fatal("reading a directory returned no error")
	} else if !errors.Is(err, ErrLocalStorage) {
		t.Fatalf("IO read error = %v, want ErrLocalStorage", err)
	} else if errors.Is(err, os.ErrNotExist) {
		t.Fatalf("IO read error %v was misclassified as os.ErrNotExist", err)
	}
}

// ReadHead is the bounded read of the probe backfill: it must return at most
// limit leading bytes without loading the rest of a large object.
func TestLocalStore_ReadHeadIsBounded(t *testing.T) {
	store := newLocal(t, 0)
	ctx := context.Background()
	body := make([]byte, 4096)
	for i := range body {
		body[i] = byte(i % 251)
	}
	if err := store.Put(ctx, "objects/big.mp4", body); err != nil {
		t.Fatalf("put: %v", err)
	}
	head, err := store.ReadHead(ctx, "objects/big.mp4", 100)
	if err != nil {
		t.Fatalf("read head: %v", err)
	}
	if len(head) != 100 {
		t.Fatalf("head length = %d, want 100", len(head))
	}
	for i := range head {
		if head[i] != body[i] {
			t.Fatalf("head[%d] = %d, want %d", i, head[i], body[i])
		}
	}
	// A limit above the object size returns the whole object, not an error.
	full, err := store.ReadHead(ctx, "objects/big.mp4", 1<<20)
	if err != nil || len(full) != len(body) {
		t.Fatalf("large-limit head = %d bytes, %v", len(full), err)
	}
	if _, err := store.ReadHead(ctx, "objects/big.mp4", 0); err == nil {
		t.Fatal("zero limit accepted")
	}
	if _, err := store.ReadHead(ctx, "missing.mp4", 10); err == nil {
		t.Fatal("missing object returned no error")
	}
	if _, err := store.ReadHead(ctx, "../escape.mp4", 10); err == nil {
		t.Fatal("escaping key accepted")
	}
}

func TestLocalStore_Join(t *testing.T) {
	store := newLocal(t, 0)
	ctx := context.Background()
	for i, body := range []string{"aa", "bb", "cc"} {
		if err := store.Put(ctx, "parts/"+string(rune('0'+i)), []byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Join(ctx, "final.mp4", []string{"parts/0", "parts/1", "parts/2"}); err != nil {
		t.Fatalf("join: %v", err)
	}
	body, err := store.Read(ctx, "final.mp4")
	if err != nil || string(body) != "aabbcc" {
		t.Fatalf("joined = %q, %v", body, err)
	}
	if err := store.Join(ctx, "final2.mp4", nil); err == nil {
		t.Fatal("join without parts accepted")
	}
	if err := store.Join(ctx, "final3.mp4", []string{"parts/missing"}); err == nil {
		t.Fatal("join with missing part accepted")
	}
}

func TestLocalStore_RejectsEscapingKeys(t *testing.T) {
	store := newLocal(t, 0)
	ctx := context.Background()
	bad := []string{"", "  ", "../etc/passwd", "a/../../b", "/abs/path", "parts/../../../x"}
	for _, key := range bad {
		if err := store.Put(ctx, key, []byte("x")); err == nil {
			t.Errorf("Put(%q) escaped the root", key)
		}
		if _, err := store.Read(ctx, key); err == nil {
			t.Errorf("Read(%q) escaped the root", key)
		}
		if _, err := store.FreeBytes(ctx, key); err == nil {
			t.Errorf("FreeBytes(%q) escaped the root", key)
		}
	}
}

func TestLocalStore_FreeSpaceBudgetFailsClosed(t *testing.T) {
	ctx := context.Background()
	unknown := newLocal(t, 0)
	if _, err := unknown.FreeBytes(ctx, ""); !errors.Is(err, ErrFreeSpaceUnknown) {
		t.Fatalf("undeclared budget must fail closed: %v", err)
	}
	declared := newLocal(t, 5<<30)
	free, err := declared.FreeBytes(ctx, "tmp")
	if err != nil || free != 5<<30 {
		t.Fatalf("declared budget = %d, %v", free, err)
	}
}

func TestNewLocalStore_RejectsBadRoot(t *testing.T) {
	if _, err := NewLocalStore("", "", 0); !errors.Is(err, ErrLocalStorage) {
		t.Fatalf("empty root accepted: %v", err)
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewLocalStore(file, "", 0); err == nil {
		t.Fatal("file path accepted as root")
	}
}

// PublicURL joins the validated public base URL to the object key, escapes
// per segment, prevents double slashes, and rejects traversal-shaped keys.
func TestLocalStore_PublicURL(t *testing.T) {
	store := newLocal(t, 0)

	got, err := store.PublicURL("users/u1/img.png")
	if err != nil {
		t.Fatalf("PublicURL: %v", err)
	}
	if want := "https://local.example.com/users/u1/img.png"; got != want {
		t.Fatalf("PublicURL = %q, want %q", got, want)
	}

	// A trailing slash on the base and a leading slash on the key must not
	// produce a double slash.
	trimmed, err := NewLocalStore(filepath.Join(t.TempDir(), "objects"), "https://cdn.example.com/", 0)
	if err != nil {
		t.Fatalf("new local store: %v", err)
	}
	got, err = trimmed.PublicURL("dir/f.png")
	if err != nil {
		t.Fatalf("PublicURL: %v", err)
	}
	if want := "https://cdn.example.com/dir/f.png"; got != want {
		t.Fatalf("PublicURL = %q, want %q", got, want)
	}

	// Reserved characters are escaped; spaces cannot break the URL.
	got, err = store.PublicURL("avatars/name with space.png")
	if err != nil {
		t.Fatalf("PublicURL: %v", err)
	}
	if want := "https://local.example.com/avatars/name%20with%20space.png"; got != want {
		t.Fatalf("PublicURL = %q, want %q", got, want)
	}

	// No configured base URL yields an empty link rather than a relative one.
	plain, err := NewLocalStore(filepath.Join(t.TempDir(), "objects"), "", 0)
	if err != nil {
		t.Fatalf("new local store: %v", err)
	}
	if got, err := plain.PublicURL("dir/f.png"); err != nil || got != "" {
		t.Fatalf("PublicURL without base = %q, %v, want empty", got, err)
	}

	// Traversal-shaped keys are rejected before any URL is built.
	for _, key := range []string{"", "  ", "../etc/passwd", "a/../../b", "/abs/path", "parts/../../../x"} {
		if _, err := store.PublicURL(key); !errors.Is(err, ErrLocalStorage) {
			t.Errorf("PublicURL(%q) = %v, want ErrLocalStorage", key, err)
		}
	}
}

// TestLocalStore_VerifyRoundTrip proves the self-check writes a probe, reads it
// back byte-for-byte, drops the probe object and reports the sample digest.
func TestLocalStore_VerifyRoundTrip(t *testing.T) {
	store := newLocal(t, 0)
	ctx := context.Background()
	sample := []byte("local self-check probe")
	digest := sha256.Sum256(sample)
	wantDigest := hex.EncodeToString(digest[:])

	ok, gotDigest, gotBytes, err := store.Verify(ctx, "probe/round-trip", sample)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !ok {
		t.Fatal("Verify reported a read-back mismatch")
	}
	if gotDigest != wantDigest {
		t.Fatalf("digest = %q, want %q", gotDigest, wantDigest)
	}
	if gotBytes != int64(len(sample)) {
		t.Fatalf("bytes = %d, want %d", gotBytes, len(sample))
	}
	if _, err := store.Read(ctx, "probe/round-trip"); err == nil {
		t.Fatal("probe object was not removed after Verify")
	}
}
