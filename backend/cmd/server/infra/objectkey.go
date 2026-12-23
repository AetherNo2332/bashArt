package infra

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// ErrInvalidObjectKey is the shared rejection sentinel for the object-key
// namespace invariant. Every store wraps it with its own error family, so a
// caller can classify a rejection with errors.Is against either the family
// sentinel (ErrLocalStorage / ErrObjectStorage) or this common one.
var ErrInvalidObjectKey = errors.New("infra: invalid object key")

// validateObjectKey is the single path-traversal check shared by every object
// store in this package. It rejects empty/blank keys, NUL bytes (raw or
// percent-encoded), absolute paths (POSIX, UNC and Windows drive forms), and
// any ".." segment — including backslash- or percent-encoded spellings that
// could hide a segment escape.
//
// The key is never rewritten: each store keeps its own resolution on top of
// this check. LocalStore joins it under its root and re-checks with filepath.Rel;
// S3Store uses it verbatim as the object key. Only the traversal invariant is
// shared, so the two backends cannot drift into inconsistent key semantics.
func validateObjectKey(key string) error {
	if strings.TrimSpace(key) == "" {
		return fmt.Errorf("%w: empty key", ErrInvalidObjectKey)
	}
	if strings.IndexByte(key, 0) >= 0 {
		return fmt.Errorf("%w: key %q contains NUL", ErrInvalidObjectKey, key)
	}
	// Decode once so %2e%2e / %2E%2E cannot smuggle a ".." segment through the
	// check. A malformed escape fails closed rather than being passed through.
	decoded, err := url.PathUnescape(key)
	if err != nil {
		return fmt.Errorf("%w: key %q has an invalid escape", ErrInvalidObjectKey, key)
	}
	if strings.IndexByte(decoded, 0) >= 0 {
		return fmt.Errorf("%w: key %q decodes to NUL", ErrInvalidObjectKey, key)
	}
	// Both separators count as segment boundaries in every store, so a
	// backslash traversal cannot slip past the S3 check.
	normalized := strings.ReplaceAll(decoded, "\\", "/")
	if normalized == "" || normalized[0] == '/' {
		return fmt.Errorf("%w: key %q must not be absolute", ErrInvalidObjectKey, key)
	}
	if len(normalized) >= 2 && normalized[1] == ':' && isASCIILetter(normalized[0]) {
		return fmt.Errorf("%w: key %q must not be a drive path", ErrInvalidObjectKey, key)
	}
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return fmt.Errorf("%w: key %q must not contain a .. segment", ErrInvalidObjectKey, key)
		}
	}
	return nil
}

func isASCIILetter(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}
