package internal

import (
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

const (
	chunk     int64 = 8 << 20
	tolerance int64 = 64 << 10
)

func TestValidateChunk_TableDriven(t *testing.T) {
	total := int64(20 << 20) // three chunks: 8 + 8 + 4
	cases := []struct {
		name      string
		index     int32
		size      int
		totalSize int64
		want      error
	}{
		{name: "full_first_chunk", index: 0, size: int(chunk), totalSize: total},
		{name: "full_first_chunk_plus_tolerance", index: 0, size: int(chunk + tolerance), totalSize: total},
		{name: "short_middle_chunk", index: 0, size: int(chunk - tolerance - 1), totalSize: total, want: api.ErrInvalidInput},
		{name: "oversized_chunk", index: 1, size: int(chunk + tolerance + 1), totalSize: total, want: api.ErrInvalidInput},
		{name: "short_last_chunk_is_fine", index: 2, size: int(4 << 20), totalSize: total},
		{name: "index_beyond_last", index: 3, size: int(chunk), totalSize: total, want: api.ErrInvalidInput},
		{name: "negative_index", index: -1, size: int(chunk), totalSize: total, want: api.ErrInvalidInput},
		{name: "empty_chunk", index: 0, size: 0, totalSize: total, want: api.ErrInvalidInput},
		{name: "zero_total", index: 0, size: int(chunk), totalSize: 0, want: api.ErrInvalidInput},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateChunk(tc.index, tc.size, tc.totalSize, chunk, tolerance)
			if tc.want == nil {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("want %v, got %v", tc.want, err)
			}
		})
	}
}

func TestExpectedAndMissingChunks(t *testing.T) {
	if got := ExpectedChunks(20<<20, chunk); got != 3 {
		t.Fatalf("ExpectedChunks = %d", got)
	}
	if got := ExpectedChunks(8<<20, chunk); got != 1 {
		t.Fatalf("single chunk = %d", got)
	}
	if got := ExpectedChunks(0, chunk); got != 0 {
		t.Fatalf("zero total = %d", got)
	}
	missing := MissingParts([]int32{0, 2}, 20<<20, chunk)
	if len(missing) != 1 || missing[0] != 1 {
		t.Fatalf("missing = %v", missing)
	}
	if got := MissingParts([]int32{0, 1, 2}, 20<<20, chunk); len(got) != 0 {
		t.Fatalf("complete upload reports missing %v", got)
	}
}

func TestMergePart_IsIdempotent(t *testing.T) {
	parts, sizes, received := MergePart(nil, nil, 0, 0, 100)
	if len(parts) != 1 || received != 100 || sizes[0] != 100 {
		t.Fatalf("first merge = %v %v %d", parts, sizes, received)
	}
	parts, sizes, received = MergePart(parts, sizes, received, 0, 100)
	if len(parts) != 1 || received != 100 || sizes[0] != 100 {
		t.Fatalf("replayed merge = %v %v %d", parts, sizes, received)
	}
}

func TestMergePart_ReuploadReplacesThePartLength(t *testing.T) {
	parts, sizes, received := MergePart(nil, nil, 0, 0, 16<<20)
	if received != 16<<20 || sizes[0] != 16<<20 || !HasPart(parts, 0) || HasPart(parts, 1) {
		t.Fatalf("first merge = %v %v %d", parts, sizes, received)
	}
	// A shorter re-upload of the same index lowers the received count to the
	// new length: the old length must not be kept.
	parts, sizes, received = MergePart(parts, sizes, received, 0, 1)
	if len(parts) != 1 || received != 1 || sizes[0] != 1 {
		t.Fatalf("short re-upload = %v %v %d, want received 1", parts, sizes, received)
	}
	// A longer re-upload raises it again, and the input sizes map is untouched.
	before := sizes[0]
	parts, grown, received := MergePart(parts, sizes, received, 0, 8<<20)
	if received != 8<<20 || grown[0] != 8<<20 {
		t.Fatalf("long re-upload = %v %v %d, want received %d", parts, grown, received, 8<<20)
	}
	if sizes[0] != before {
		t.Fatalf("MergePart mutated its input sizes: %d -> %d", before, sizes[0])
	}
	// A new index adds its length to the total.
	parts, grown, received = MergePart(parts, grown, received, 1, 4<<20)
	if len(parts) != 2 || received != 12<<20 || grown[1] != 4<<20 {
		t.Fatalf("second index = %v %v %d", parts, grown, received)
	}
}

func TestKeysAreNamespaced(t *testing.T) {
	if got := PartKey("s1", 7); got != "chunks/s1/7" {
		t.Fatalf("PartKey = %q", got)
	}
	if got := PartKeys("s1", []int32{0, 2}); len(got) != 2 || got[1] != "chunks/s1/2" {
		t.Fatalf("PartKeys = %v", got)
	}
	if got := ObjectKey("u1", "k1"); got != "objects/u1/k1" {
		t.Fatalf("ObjectKey = %q", got)
	}
}

func TestSessionExpired(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	if SessionExpired(now.Add(time.Second), now) {
		t.Fatal("live session reported expired")
	}
	if !SessionExpired(now, now) {
		t.Fatal("session expiring exactly now is not expired")
	}
	if !SessionExpired(time.Time{}, now) {
		t.Fatal("zero expiry not treated as expired")
	}
}

func TestStoreError_WrapsOnce(t *testing.T) {
	if StoreError(nil) != nil {
		t.Fatal("nil wrapped")
	}
	wrapped := StoreError(errors.New("boom"))
	if !errors.Is(wrapped, api.ErrStoreUnavailable) {
		t.Fatalf("wrapped = %v", wrapped)
	}
	if again := StoreError(wrapped); !errors.Is(again, api.ErrStoreUnavailable) {
		t.Fatalf("second wrap = %v", again)
	}
}
