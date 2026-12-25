package infra

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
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
	// ReadStream opens a bounded reader for the object range [start,
	// start+length). length <= 0 reads to EOF. The caller owns the returned
	// io.ReadCloser. size is the whole object size when known, negative
	// otherwise. A range outside the object surfaces as an unsatisfiable
	// classified error.
	ReadStream(ctx context.Context, key string, start, length int64) (io.ReadCloser, int64, error)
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
	_ ObjectStore = (*AliyunStore)(nil)
	_ ObjectStore = (*TencentStore)(nil)
	_ ObjectStore = (*VolcengineStore)(nil)
	_ ObjectStore = (*QiniuStore)(nil)
)

// Storage wires the final-object backend (Objects) to the local staging volume
// (Local). FreeBytes and Remove are Local-only: S3 has no free-space analogue,
// so local staging and the offload fallback stay with LocalStore. Delivery
// carries the resolved read-exit policy for the active placement.
type Storage struct {
	Objects  ObjectStore
	Local    *LocalStore
	Delivery Delivery
}

// transferHTTPClient builds the HTTP client every hand-signed driver uses. A
// zero TransferTimeout keeps today's timeout-free client; any positive value
// becomes http.Client.Timeout, which bounds one whole round-trip (connect,
// headers, body).
func (t StorageTuning) transferHTTPClient() *http.Client {
	if t.TransferTimeout > 0 {
		return &http.Client{Timeout: t.TransferTimeout}
	}
	return &http.Client{}
}

// errorBodyLimit resolves the non-2xx error body ceiling: a positive setting
// wins, a zero (or negative) setting falls back to the driver's internal
// constant.
func (t StorageTuning) errorBodyLimit(fallback int64) int64 {
	if t.MaxErrorBodyBytes > 0 {
		return t.MaxErrorBodyBytes
	}
	return fallback
}

// bufferedUploadLimit resolves the non-seekable S3 upload buffering ceiling: a
// positive setting wins, a zero (or negative) setting falls back to
// DefaultS3MaxBufferedUploadSize.
func (t StorageTuning) bufferedUploadLimit() int64 {
	if t.MaxBufferedUploadBytes > 0 {
		return t.MaxBufferedUploadBytes
	}
	return DefaultS3MaxBufferedUploadSize
}

// NewStorage builds the local staging volume and the configured object backend.
// driver=local shares the same *LocalStore as both Objects and Local; driver=s3
// and driver=aliyun pair their remote driver with the local staging volume. The
// local driver requires a public base URL; remote drivers leave it empty.
func NewStorage(cfg StorageConfig, localRoot string, freeBudgetBytes int64) (*Storage, error) {
	driver := cfg.Driver
	if driver == "" {
		driver = "local"
	}
	if driver == "local" && strings.TrimSpace(cfg.Local.PublicBaseURL) == "" {
		return nil, fmt.Errorf("%w: Local.PublicBaseURL is required for driver=local", ErrInvalidConfig)
	}
	local, err := NewLocalStore(localRoot, cfg.Local.PublicBaseURL, freeBudgetBytes)
	if err != nil {
		return nil, err
	}
	delivery := cfg.Delivery
	tuning := cfg.Tuning
	switch driver {
	case "local":
		return &Storage{Objects: local, Local: local, Delivery: delivery}, nil
	case "s3":
		s3Store, err := newS3Store(cfg.S3, tuning)
		if err != nil {
			return nil, err
		}
		return &Storage{Objects: s3Store, Local: local, Delivery: delivery}, nil
	case "aliyun":
		aliyunStore, err := newAliyunStore(cfg.Aliyun, tuning)
		if err != nil {
			return nil, err
		}
		return &Storage{Objects: aliyunStore, Local: local, Delivery: delivery}, nil
	case "tencent":
		tencentStore, err := newTencentStore(cfg.Tencent, tuning)
		if err != nil {
			return nil, err
		}
		return &Storage{Objects: tencentStore, Local: local, Delivery: delivery}, nil
	case "volcengine":
		volcStore, err := NewVolcengineStore(cfg.Volcengine)
		if err != nil {
			return nil, err
		}
		return &Storage{Objects: volcStore, Local: local, Delivery: delivery}, nil
	case "qiniu":
		qiniuStore, err := newQiniuStore(cfg.Qiniu, tuning)
		if err != nil {
			return nil, err
		}
		return &Storage{Objects: qiniuStore, Local: local, Delivery: delivery}, nil
	default:
		return nil, fmt.Errorf("%w: Storage.Driver %q must be local, s3, aliyun, tencent, volcengine or qiniu", ErrInvalidConfig, driver)
	}
}
