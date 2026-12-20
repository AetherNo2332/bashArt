package infra

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ErrLocalStorage is the local object-store error family.
var ErrLocalStorage = errors.New("infra: local object storage")

// ErrFreeSpaceUnknown is returned when no disk budget was declared: Slice 1 uses
// an operator-declared budget because the standard library exposes no portable
// statfs. A caller that cannot know free space must not offload.
var ErrFreeSpaceUnknown = errors.New("infra: free space budget is not declared")

// LocalStore is a filesystem object store implementing the assets capability's
// Objects and Local ports. Keys are always relative names; absolute paths and
// ".." traversal are rejected, so a request cannot escape the root.
type LocalStore struct {
	root       string
	freeBudget int64
}

// NewLocalStore prepares the root directory and freezes the optional budget.
func NewLocalStore(root string, freeBudgetBytes int64) (*LocalStore, error) {
	if strings.TrimSpace(root) == "" {
		return nil, fmt.Errorf("%w: root is required", ErrLocalStorage)
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("%w: resolve root: %v", ErrLocalStorage, err)
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return nil, fmt.Errorf("%w: create root: %v", ErrLocalStorage, err)
	}
	return &LocalStore{root: abs, freeBudget: freeBudgetBytes}, nil
}

// Put writes the whole object atomically (temp file then rename).
func (s *LocalStore) Put(_ context.Context, key string, data []byte) error {
	dest, err := s.resolve(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o750); err != nil {
		return fmt.Errorf("%w: mkdir: %v", ErrLocalStorage, err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".put-*")
	if err != nil {
		return fmt.Errorf("%w: temp: %v", ErrLocalStorage, err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return fmt.Errorf("%w: write: %v", ErrLocalStorage, err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("%w: close: %v", ErrLocalStorage, err)
	}
	if err := os.Rename(tmpName, dest); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("%w: rename: %v", ErrLocalStorage, err)
	}
	return nil
}

// Delete removes one object (missing objects are not an error: deletion is
// idempotent so a retried outbox job does not fail forever).
func (s *LocalStore) Delete(_ context.Context, key string) error {
	dest, err := s.resolve(key)
	if err != nil {
		return err
	}
	if err := os.Remove(dest); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: delete: %v", ErrLocalStorage, err)
	}
	return nil
}

// Join concatenates chunk objects into the destination object.
func (s *LocalStore) Join(ctx context.Context, destKey string, partKeys []string) error {
	if len(partKeys) == 0 {
		return fmt.Errorf("%w: no parts to join", ErrLocalStorage)
	}
	dest, err := s.resolve(destKey)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o750); err != nil {
		return fmt.Errorf("%w: mkdir: %v", ErrLocalStorage, err)
	}
	out, err := os.CreateTemp(filepath.Dir(dest), ".join-*")
	if err != nil {
		return fmt.Errorf("%w: temp: %v", ErrLocalStorage, err)
	}
	tmpName := out.Name()
	cleanup := func() {
		out.Close()
		os.Remove(tmpName)
	}
	for _, part := range partKeys {
		src, err := s.resolve(part)
		if err != nil {
			cleanup()
			return err
		}
		in, err := os.Open(src)
		if err != nil {
			cleanup()
			return fmt.Errorf("%w: open part %q: %v", ErrLocalStorage, part, err)
		}
		_, copyErr := io.Copy(out, in)
		closeErr := in.Close()
		if copyErr != nil || closeErr != nil {
			cleanup()
			return fmt.Errorf("%w: join part %q: %v %v", ErrLocalStorage, part, copyErr, closeErr)
		}
	}
	if err := out.Close(); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("%w: close joined: %v", ErrLocalStorage, err)
	}
	if err := os.Rename(tmpName, dest); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("%w: rename joined: %v", ErrLocalStorage, err)
	}
	return nil
}

// Read returns the whole object. The returned error wraps both ErrLocalStorage
// and the underlying OS error, so a caller can distinguish a missing object
// (errors.Is(err, os.ErrNotExist)) from a real IO failure.
func (s *LocalStore) Read(_ context.Context, path string) ([]byte, error) {
	dest, err := s.resolve(path)
	if err != nil {
		return nil, err
	}
	body, err := os.ReadFile(dest)
	if err != nil {
		return nil, fmt.Errorf("%w: read: %w", ErrLocalStorage, err)
	}
	return body, nil
}

// ReadHead returns at most limit leading bytes of the object. It is the bounded
// read of the probe backfill: a large video is never loaded whole into memory
// just to inspect its header (a 20 GiB upload must not OOM the worker).
func (s *LocalStore) ReadHead(_ context.Context, path string, limit int64) ([]byte, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("%w: read limit %d must be positive", ErrLocalStorage, limit)
	}
	dest, err := s.resolve(path)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(dest)
	if err != nil {
		return nil, fmt.Errorf("%w: read head: %w", ErrLocalStorage, err)
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, limit))
	if err != nil {
		return nil, fmt.Errorf("%w: read head: %w", ErrLocalStorage, err)
	}
	return body, nil
}

// Verify writes the probe sample, reads it back, compares the bytes and drops
// the probe object. A read-back mismatch reports ok=false; a backing-store
// failure is returned as a classified error. The probe object is never left
// behind, whether the round-trip succeeded or not.
func (s *LocalStore) Verify(ctx context.Context, key string, sample []byte) (bool, string, int64, error) {
	digest := sha256.Sum256(sample)
	hexDigest := hex.EncodeToString(digest[:])
	size := int64(len(sample))
	if err := s.Put(ctx, key, sample); err != nil {
		return false, hexDigest, size, err
	}
	readBack, err := s.Read(ctx, key)
	if err != nil {
		_ = s.Delete(ctx, key)
		return false, hexDigest, size, err
	}
	ok := bytes.Equal(readBack, sample)
	if err := s.Delete(ctx, key); err != nil {
		return ok, hexDigest, size, err
	}
	return ok, hexDigest, size, nil
}

// Remove drops a local copy (retention window expiry).
func (s *LocalStore) Remove(_ context.Context, path string) error {
	return s.Delete(context.Background(), path)
}

// FreeBytes reports the declared budget. Without a declared budget it fails
// closed, which keeps the offload fallback from writing to a full disk.
func (s *LocalStore) FreeBytes(_ context.Context, dir string) (int64, error) {
	if dir != "" {
		if _, err := s.resolve(dir); err != nil {
			return 0, err
		}
	}
	if s.freeBudget <= 0 {
		return 0, ErrFreeSpaceUnknown
	}
	return s.freeBudget, nil
}

// Root reports the absolute root (startup logging and health output).
func (s *LocalStore) Root() string { return s.root }

func (s *LocalStore) resolve(key string) (string, error) {
	if strings.TrimSpace(key) == "" {
		return "", fmt.Errorf("%w: empty key", ErrLocalStorage)
	}
	if filepath.IsAbs(key) || filepath.VolumeName(key) != "" ||
		strings.HasPrefix(key, "/") || strings.HasPrefix(key, "\\") ||
		strings.Contains(key, "..") {
		return "", fmt.Errorf("%w: key %q escapes the root", ErrLocalStorage, key)
	}
	dest := filepath.Join(s.root, filepath.FromSlash(key))
	rel, err := filepath.Rel(s.root, dest)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: key %q escapes the root", ErrLocalStorage, key)
	}
	return dest, nil
}
