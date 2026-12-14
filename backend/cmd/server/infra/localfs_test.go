package infra

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func newLocal(t *testing.T, budget int64) *LocalStore {
	t.Helper()
	store, err := NewLocalStore(filepath.Join(t.TempDir(), "objects"), budget)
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
	if _, err := NewLocalStore("", 0); !errors.Is(err, ErrLocalStorage) {
		t.Fatalf("empty root accepted: %v", err)
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewLocalStore(file, 0); err == nil {
		t.Fatal("file path accepted as root")
	}
}
