package infra

import (
	"context"
	"fmt"
)

// ObjectStore is the final-object backend port shared by the local volume and
// the S3-compatible driver. It mirrors the assets capability's Objects port
// without importing it: this leaf package must not depend on a capability.
type ObjectStore interface {
	Put(ctx context.Context, key string, data []byte) error
	Delete(ctx context.Context, key string) error
	Join(ctx context.Context, destKey string, partKeys []string) error
	Read(ctx context.Context, key string) ([]byte, error)
	ReadHead(ctx context.Context, key string, limit int64) ([]byte, error)
	// Verify exercises one write → read-back → delete cycle over a small probe
	// sample and reports the round-trip verdict: ok means the read-back bytes
	// matched, digest is the SHA-256 hex of the sample, bytes its length. The
	// probe object is removed on every path; the verdict is not persisted. A
	// backing-store failure surfaces as a classified error, not a false OK.
	Verify(ctx context.Context, key string, sample []byte) (ok bool, digest string, bytes int64, err error)
}

// Compile-time assertions: both backends satisfy the ObjectStore port.
var (
	_ ObjectStore = (*LocalStore)(nil)
	_ ObjectStore = (*S3Store)(nil)
)

// Storage wires the final-object backend (Objects) to the local staging volume
// (Local). FreeBytes and Remove are Local-only: S3 has no free-space analogue,
// so local staging and the offload fallback stay with LocalStore.
type Storage struct {
	Objects ObjectStore
	Local   *LocalStore
}

// NewStorage builds the local staging volume and the configured object backend.
// driver=local shares the same *LocalStore as both Objects and Local; driver=s3
// pairs the S3 driver with the local staging volume. The zero StorageConfig is
// the local backend.
func NewStorage(cfg StorageConfig, localRoot string, freeBudgetBytes int64) (*Storage, error) {
	local, err := NewLocalStore(localRoot, freeBudgetBytes)
	if err != nil {
		return nil, err
	}
	driver := cfg.Driver
	if driver == "" {
		driver = "local"
	}
	switch driver {
	case "local":
		return &Storage{Objects: local, Local: local}, nil
	case "s3":
		s3Store, err := NewS3Store(cfg.S3)
		if err != nil {
			return nil, err
		}
		return &Storage{Objects: s3Store, Local: local}, nil
	default:
		return nil, fmt.Errorf("%w: Storage.Driver %q must be local or s3", ErrInvalidConfig, driver)
	}
}
