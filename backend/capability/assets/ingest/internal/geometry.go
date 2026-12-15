// Package internal holds the pure ingest geometry of the ingest subpackage:
// chunk validation, part bookkeeping, object key layout and the completeness
// rule. No IO, no state.
package internal

import (
	"errors"
	"fmt"
	"sort"
	"time"

	"bashart/backend/capability/assets/api"
)

// ExpectedChunks is the number of chunks a total size needs.
func ExpectedChunks(totalSize, chunkSize int64) int32 {
	if chunkSize <= 0 || totalSize <= 0 {
		return 0
	}
	return int32((totalSize + chunkSize - 1) / chunkSize)
}

// ValidateChunk enforces the 8 MB +- 64 KiB geometry. Every chunk except the
// last must be a full chunk within tolerance; the last one may be short but
// never larger than a full chunk plus tolerance.
func ValidateChunk(index int32, size int, totalSize, chunkSize, tolerance int64) error {
	if index < 0 {
		return fmt.Errorf("%w: chunk index must be >= 0", api.ErrInvalidInput)
	}
	if size <= 0 {
		return fmt.Errorf("%w: chunk data is empty", api.ErrInvalidInput)
	}
	if totalSize <= 0 || chunkSize <= 0 {
		return fmt.Errorf("%w: total_size and chunk_size must be positive", api.ErrInvalidInput)
	}
	expected := ExpectedChunks(totalSize, chunkSize)
	if index >= expected {
		return fmt.Errorf("%w: chunk index %d beyond last chunk %d", api.ErrInvalidInput, index, expected-1)
	}
	limit := chunkSize + tolerance
	if int64(size) > limit {
		return fmt.Errorf("%w: chunk %d is %d bytes, limit is %d", api.ErrInvalidInput, index, size, limit)
	}
	if index == expected-1 {
		return nil
	}
	if int64(size) < chunkSize-tolerance {
		return fmt.Errorf("%w: chunk %d is %d bytes, expected %d +- %d",
			api.ErrInvalidInput, index, size, chunkSize, tolerance)
	}
	return nil
}

// HasPart reports whether an index was already received.
func HasPart(parts []int32, index int32) bool {
	for _, p := range parts {
		if p == index {
			return true
		}
	}
	return false
}

// MergePart records one part idempotently. Uploading the same index again
// replaces that part's length rather than keeping the old count: the returned
// received byte count is the sum of the lengths currently stored, so a shorter
// re-upload lowers it (CompleteChunk then refuses the short object) and a
// longer one raises it. The input parts and sizes are not mutated. A part that
// exists without a recorded size (a legacy session row) keeps the total
// unchanged; UploadChunk refuses to re-upload such a part before calling this.
func MergePart(parts []int32, sizes map[int32]int64, received int64, index int32, size int64) ([]int32, map[int32]int64, int64) {
	next := append([]int32{}, parts...)
	nextSizes := make(map[int32]int64, len(sizes)+1)
	for partIndex, partSize := range sizes {
		nextSizes[partIndex] = partSize
	}
	oldSize, sized := nextSizes[index]
	exists := HasPart(next, index)
	if !exists {
		next = append(next, index)
		sort.Slice(next, func(i, j int) bool { return next[i] < next[j] })
	}
	nextSizes[index] = size
	switch {
	case sized:
		received = received - oldSize + size
	case !exists:
		received += size
	}
	return next, nextSizes, received
}

// MissingParts lists the indices still absent from a session.
func MissingParts(parts []int32, totalSize, chunkSize int64) []int32 {
	have := make(map[int32]bool, len(parts))
	for _, p := range parts {
		have[p] = true
	}
	var missing []int32
	for i := int32(0); i < ExpectedChunks(totalSize, chunkSize); i++ {
		if !have[i] {
			missing = append(missing, i)
		}
	}
	return missing
}

// PartKey is the object key of one stored chunk.
func PartKey(sessionID string, index int32) string {
	return "chunks/" + sessionID + "/" + itoa(index)
}

// PartKeys maps the received parts (already ordered) to their object keys.
func PartKeys(sessionID string, parts []int32) []string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, PartKey(sessionID, p))
	}
	return out
}

// ObjectKey is the default final object key of an upload.
func ObjectKey(userID, uploadKey string) string {
	return "objects/" + userID + "/" + uploadKey
}

// SessionExpired reports whether a chunk session is past its TTL.
func SessionExpired(expiresAt, now time.Time) bool {
	return expiresAt.IsZero() || !expiresAt.After(now)
}

// StoreError wraps a persistence failure in the capability sentinel.
func StoreError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, api.ErrStoreUnavailable) || errors.Is(err, api.ErrNotFound) {
		return err
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}

func itoa(n int32) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
