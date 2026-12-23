package infra

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestParseRange(t *testing.T) {
	const total = 100
	cases := []struct {
		header     string
		wantStart  int64
		wantLength int64
		ok         bool
	}{
		{"bytes=10-19", 10, 10, true},
		{"bytes=10-", 10, 0, true}, // length 0 means to EOF
		{"bytes=-20", 80, 20, true},
		{"bytes=0-99", 0, 100, true},
		{"bytes=50-200", 50, 50, true}, // clamped to EOF
		{"bytes=-200", 0, 100, true},   // suffix past the whole object
		{"bytes=100-", 0, 0, false},    // start past EOF
		{"bytes=30-10", 0, 0, false},   // end before start
		{"bytes=abc-", 0, 0, false},
		{"", 0, 0, false},
		{"interval=10-19", 0, 0, false},
	}
	for _, tc := range cases {
		start, length, ok := ParseRange(tc.header, total)
		if ok != tc.ok {
			t.Errorf("ParseRange(%q) ok = %v, want %v", tc.header, ok, tc.ok)
			continue
		}
		if ok && (start != tc.wantStart || length != tc.wantLength) {
			t.Errorf("ParseRange(%q) = %d/%d, want %d/%d", tc.header, start, length, tc.wantStart, tc.wantLength)
		}
	}
}

func TestLocalStore_ReadStreamPartialAndWhole(t *testing.T) {
	store := newLocal(t, 0)
	ctx := context.Background()
	payload := []byte(strings.Repeat("abcdefgh", 13)) // 104 bytes
	if err := store.Put(ctx, "users/u1/clip.mp4", payload); err != nil {
		t.Fatalf("put: %v", err)
	}

	// Partial window: bytes 10..29.
	reader, size, err := store.ReadStream(ctx, "users/u1/clip.mp4", 10, 20)
	if err != nil {
		t.Fatalf("read stream: %v", err)
	}
	if size != int64(len(payload)) {
		t.Fatalf("size = %d, want %d", size, len(payload))
	}
	body, err := io.ReadAll(reader)
	_ = reader.Close()
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if string(body) != string(payload[10:30]) {
		t.Fatalf("partial body = %d bytes", len(body))
	}

	// Whole object: length <= 0 reads to EOF.
	whole, size, err := store.ReadStream(ctx, "users/u1/clip.mp4", 0, 0)
	if err != nil {
		t.Fatalf("read whole: %v", err)
	}
	if size != int64(len(payload)) {
		t.Fatalf("size = %d, want %d", size, len(payload))
	}
	all, err := io.ReadAll(whole)
	_ = whole.Close()
	if err != nil {
		t.Fatalf("read whole body: %v", err)
	}
	if string(all) != string(payload) {
		t.Fatal("whole stream does not match payload")
	}
}

func TestLocalStore_ReadStreamPastObjectRejected(t *testing.T) {
	store := newLocal(t, 0)
	ctx := context.Background()
	if err := store.Put(ctx, "users/u1/clip.mp4", []byte("1234567890")); err != nil {
		t.Fatalf("put: %v", err)
	}
	_, _, err := store.ReadStream(ctx, "users/u1/clip.mp4", 10, 5)
	if !errors.Is(err, ErrLocalStorage) {
		t.Fatalf("want ErrLocalStorage, got %v", err)
	}
}
