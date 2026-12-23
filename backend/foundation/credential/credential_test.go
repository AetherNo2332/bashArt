package credential

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func testKey(fill byte) []byte {
	return bytes.Repeat([]byte{fill}, KeySize)
}

func TestSealOpen_RoundTripsAndUsesFreshNonces(t *testing.T) {
	key := testKey(0x11)
	first, err := Seal(key, "mail_config.password", "smtp-secret")
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if !IsSealed(first) || !strings.HasPrefix(first, Prefix) {
		t.Fatalf("token %q lacks the version prefix %q", first, Prefix)
	}
	if strings.Contains(first, "smtp-secret") {
		t.Fatalf("token leaks the plaintext: %q", first)
	}
	plain, err := Open(key, "mail_config.password", first)
	if err != nil || plain != "smtp-secret" {
		t.Fatalf("open = (%q, %v), want the plaintext", plain, err)
	}
	second, err := Seal(key, "mail_config.password", "smtp-secret")
	if err != nil {
		t.Fatalf("seal again: %v", err)
	}
	if first == second {
		t.Fatal("two seals of the same plaintext produced the same token; the nonce is not fresh")
	}
	if plain2, err := Open(key, "mail_config.password", second); err != nil || plain2 != "smtp-secret" {
		t.Fatalf("open second = (%q, %v)", plain2, err)
	}
}

func TestSealOpen_EmptyPlaintextRoundTrips(t *testing.T) {
	token, err := Seal(testKey(0x22), "assoc", "")
	if err != nil {
		t.Fatalf("seal empty: %v", err)
	}
	plain, err := Open(testKey(0x22), "assoc", token)
	if err != nil || plain != "" {
		t.Fatalf("open empty = (%q, %v)", plain, err)
	}
}

func TestOpen_RejectsWrongKeyAssociationAndTampering(t *testing.T) {
	key := testKey(0x33)
	token, err := Seal(key, "assoc-a", "secret")
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if _, err := Open(testKey(0x44), "assoc-a", token); !errors.Is(err, ErrAuthFailed) {
		t.Fatalf("wrong key error = %v, want ErrAuthFailed", err)
	}
	if _, err := Open(key, "assoc-b", token); !errors.Is(err, ErrAuthFailed) {
		t.Fatalf("wrong association error = %v, want ErrAuthFailed", err)
	}

	// Flip one byte of the base64url payload without changing its length.
	payload := []byte(strings.TrimPrefix(token, Prefix))
	idx := len(payload) / 2
	if payload[idx] == 'A' {
		payload[idx] = 'B'
	} else {
		payload[idx] = 'A'
	}
	tampered := Prefix + string(payload)
	if _, err := Open(key, "assoc-a", tampered); !errors.Is(err, ErrAuthFailed) {
		t.Fatalf("tampered token error = %v, want ErrAuthFailed", err)
	}
}

func TestOpen_RejectsMalformedAndUnsealedValues(t *testing.T) {
	key := testKey(0x55)
	if _, err := Open(key, "assoc", "plain-secret"); !errors.Is(err, ErrNotSealed) {
		t.Fatalf("plaintext error = %v, want ErrNotSealed", err)
	}
	if IsSealed("plain-secret") {
		t.Fatal("plaintext reported as sealed")
	}
	if _, err := Open(key, "assoc", Prefix+"not base64!!!"); !errors.Is(err, ErrMalformed) {
		t.Fatalf("bad base64 error = %v, want ErrMalformed", err)
	}
	if _, err := Open(key, "assoc", Prefix+"AAAA"); !errors.Is(err, ErrMalformed) {
		t.Fatalf("truncated token error = %v, want ErrMalformed", err)
	}
}

func TestSealOpen_ValidatesKeyAndAssociation(t *testing.T) {
	if _, err := Seal([]byte("short"), "assoc", "secret"); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("short seal key error = %v, want ErrInvalidKey", err)
	}
	if _, err := Open([]byte("short"), "assoc", Prefix+"AAAA"); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("short open key error = %v, want ErrInvalidKey", err)
	}
	if _, err := Seal(testKey(1), "", "secret"); !errors.Is(err, ErrAssociation) {
		t.Fatalf("empty association seal error = %v, want ErrAssociation", err)
	}
	token, err := Seal(testKey(1), "assoc", "secret")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(testKey(1), "", token); !errors.Is(err, ErrAssociation) {
		t.Fatalf("empty association open error = %v, want ErrAssociation", err)
	}
}
