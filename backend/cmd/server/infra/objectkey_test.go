package infra

import (
	"context"
	"errors"
	"testing"
)

// unsafeObjectKeys is the shared corpus used by both the helper unit test and
// the cross-store comparison. Keeping one corpus for every backend makes the
// "same key, same verdict" invariant directly testable: a divergence between
// LocalStore and S3Store becomes a test failure instead of a silent risk.
var unsafeObjectKeys = []string{
	"",                    // empty
	"   ",                 // blank
	"../",                 // parent segment
	"a/../../b",           // nested parent escape
	"..",                  // bare parent
	"%2e%2e",              // percent-encoded parent
	"%2e%2e%2fetc/passwd", // encoded parent + encoded separator
	"/abs/path",           // POSIX absolute
	"\\windows\\path",     // Windows-style rooted
	"C:\\drive\\path",     // drive path
	"bad\x00key",          // raw NUL
	"bad%00key",           // percent-encoded NUL
}

// TestValidateObjectKey_UnsafeKeys proves the shared helper rejects the whole
// corpus and tags every rejection with the common sentinel.
func TestValidateObjectKey_UnsafeKeys(t *testing.T) {
	for _, key := range unsafeObjectKeys {
		if err := validateObjectKey(key); !errors.Is(err, ErrInvalidObjectKey) {
			t.Errorf("validateObjectKey(%q) = %v, want ErrInvalidObjectKey", key, err)
		}
	}
}

// TestValidateObjectKey_SafeKeys guards against over-rejection: ordinary nested
// object names must still pass so neither store loses valid keys.
func TestValidateObjectKey_SafeKeys(t *testing.T) {
	for _, key := range []string{
		"a.png",
		"users/u1/a.png",
		"parts/0",
		"dir/sub/file.mp4",
		"report_2026-01-02.csv",
	} {
		if err := validateObjectKey(key); err != nil {
			t.Errorf("validateObjectKey(%q) = %v, want nil", key, err)
		}
	}
}

// TestObjectStores_RejectUnsafeKeysConsistently is the comparison test: the
// same malicious keys are handed to LocalStore and S3Store. Both must reject
// them through the shared validator (ErrInvalidObjectKey), so a backend that
// drifts back to its own check is caught immediately.
func TestObjectStores_RejectUnsafeKeysConsistently(t *testing.T) {
	ctx := context.Background()
	_, endpoint := newFakeS3(t)
	s3 := newTestS3Store(t, endpoint)
	local := newLocal(t, 0)

	for _, key := range unsafeObjectKeys {
		errLocal := local.Put(ctx, key, []byte("x"))
		errS3 := s3.Put(ctx, key, []byte("x"))
		if !errors.Is(errLocal, ErrInvalidObjectKey) {
			t.Errorf("LocalStore.Put(%q) err = %v, want ErrInvalidObjectKey", key, errLocal)
		}
		if !errors.Is(errS3, ErrInvalidObjectKey) {
			t.Errorf("S3Store.Put(%q) err = %v, want ErrInvalidObjectKey", key, errS3)
		}
		// Each store still classifies the rejection under its own family.
		if !errors.Is(errLocal, ErrLocalStorage) {
			t.Errorf("LocalStore.Put(%q) err = %v, want ErrLocalStorage", key, errLocal)
		}
		if !errors.Is(errS3, ErrObjectStorage) {
			t.Errorf("S3Store.Put(%q) err = %v, want ErrObjectStorage", key, errS3)
		}
	}
}
