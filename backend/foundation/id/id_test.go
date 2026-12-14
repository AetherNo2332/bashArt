package id

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func fixedGen(t *testing.T) *Gen {
	t.Helper()
	g, err := New(Deps{
		Now:  func() time.Time { return time.UnixMilli(1_700_000_000_123) },
		Rand: bytes.NewReader(bytes.Repeat([]byte{0x5a}, 4096)),
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return g
}

func TestNew_RequiresBothSources(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("expected error")
	}
	if _, err := New(Deps{Now: time.Now}); err == nil {
		t.Fatal("expected error without Rand")
	}
}

func TestUUIDv7_IsTimeOrderedAndValid(t *testing.T) {
	g := fixedGen(t)
	first, err := g.UUIDv7()
	if err != nil {
		t.Fatalf("uuid: %v", err)
	}
	if !Valid(first) {
		t.Fatalf("invalid uuid %q", first)
	}
	if first[14] != '7' {
		t.Fatalf("version nibble = %c, want 7", first[14])
	}
	later, err := New(Deps{Now: func() time.Time { return time.UnixMilli(1_700_000_001_123) }, Rand: bytes.NewReader(make([]byte, 64))})
	if err != nil {
		t.Fatal(err)
	}
	second, _ := later.UUIDv7()
	if !(second > first) {
		t.Fatalf("uuidv7 not lexicographically ordered: %q vs %q", first, second)
	}
}

func TestUUIDv4_IsRandomButValid(t *testing.T) {
	g := fixedGen(t)
	u, err := g.UUIDv4()
	if err != nil {
		t.Fatal(err)
	}
	if !Valid(u) || u[14] != '4' {
		t.Fatalf("bad v4 %q", u)
	}
	if Valid(strings.ToUpper(u)) {
		t.Fatal("uppercase must not validate")
	}
	if Valid("not-a-uuid") || Valid("") {
		t.Fatal("garbage validated")
	}
}

func TestToken_RejectsOutOfRange(t *testing.T) {
	g := fixedGen(t)
	for _, n := range []int{0, -1, 65} {
		if _, err := g.Token(n); err == nil {
			t.Fatalf("Token(%d) should fail", n)
		}
	}
	tok, err := g.Token(16)
	if err != nil || len(tok) != 32 {
		t.Fatalf("Token(16) = %q, %v", tok, err)
	}
}

func TestHashHex_IsLengthPrefixed(t *testing.T) {
	if HashHex("ab", "c") == HashHex("a", "bc") {
		t.Fatal("hash is ambiguous across part boundaries")
	}
	if !IsHex64(HashHex("x")) {
		t.Fatal("not a hex digest")
	}
	if UploadKey("u1", "a.png", 10) != UploadKey("u1", "a.png", 10) {
		t.Fatal("upload key is not deterministic")
	}
	if UploadKey("u1", "a.png", 10) == UploadKey("u2", "a.png", 10) {
		t.Fatal("upload key ignores owner")
	}
	if IdempotencyKey("s", "op", "p", "k") != IdempotencyKey("s", "op", "p", "k") {
		t.Fatal("idempotency key is not deterministic")
	}
	if TrimKey("  k ") != "k" {
		t.Fatal("TrimKey")
	}
}
