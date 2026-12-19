package infra

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// ErrObjectStorage is the remote object-store error family. Every S3Store
// failure wraps this sentinel so callers classify with errors.Is.
var ErrObjectStorage = errors.New("infra: object storage")

// S3Store adapts an S3-compatible endpoint (minio-go v7.4.1) to the assets
// Objects port. It holds only immutable configuration, so one instance is safe
// for concurrent use.
//
// FreeBytes has no S3 analogue: free-space budgeting for local staging and the
// offload fallback stays with LocalStore; this driver deliberately does not
// implement an empty FreeBytes stub.
type S3Store struct {
	client *minio.Client
	bucket string
}

// NewS3Store validates the S3 block and builds the minio client. No network
// call is made here; endpoint/credential problems surface on the first IO call.
func NewS3Store(cfg S3Config) (*S3Store, error) {
	switch {
	case strings.TrimSpace(cfg.Endpoint) == "":
		return nil, fmt.Errorf("%w: S3.Endpoint is required", ErrInvalidConfig)
	case strings.TrimSpace(cfg.Bucket) == "":
		return nil, fmt.Errorf("%w: S3.Bucket is required", ErrInvalidConfig)
	case strings.TrimSpace(cfg.AccessKeyID) == "":
		return nil, fmt.Errorf("%w: S3.AccessKeyID is required", ErrInvalidConfig)
	case strings.TrimSpace(cfg.SecretAccessKey) == "":
		return nil, fmt.Errorf("%w: S3.SecretAccessKey is required", ErrInvalidConfig)
	}
	region := cfg.Region
	if region == "" {
		region = DefaultS3Region
	}
	lookup := minio.BucketLookupAuto
	if cfg.PathStyle {
		lookup = minio.BucketLookupPath
	}
	client, err := minio.New(cfg.Endpoint, &minio.Options{
		Creds:        credentials.NewStaticV4(cfg.AccessKeyID, cfg.SecretAccessKey, ""),
		Secure:       cfg.Secure,
		Region:       region,
		BucketLookup: lookup,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: build S3 client: %v", ErrObjectStorage, err)
	}
	return &S3Store{client: client, bucket: cfg.Bucket}, nil
}

// Put writes one object.
func (s *S3Store) Put(ctx context.Context, key string, data []byte) error {
	if err := validateObjectKey(key); err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	_, err := s.client.PutObject(ctx, s.bucket, key, bytes.NewReader(data), int64(len(data)),
		minio.PutObjectOptions{ContentType: "application/octet-stream"})
	if err != nil {
		return fmt.Errorf("%w: put %q: %v", ErrObjectStorage, key, err)
	}
	return nil
}

// Delete removes one object. A missing object is not an error: deletion is
// idempotent so a retried outbox job does not fail forever.
func (s *S3Store) Delete(ctx context.Context, key string) error {
	if err := validateObjectKey(key); err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	err := s.client.RemoveObject(ctx, s.bucket, key, minio.RemoveObjectOptions{})
	if err != nil && minio.ToErrorResponse(err).Code != minio.NoSuchKey {
		return fmt.Errorf("%w: delete %q: %v", ErrObjectStorage, key, err)
	}
	return nil
}

// Join concatenates part objects into the destination object. Parts are
// StatObject'd for their sizes, then fetched in order and streamed into the
// destination; the whole joined object is never held in memory. On any error
// every opened body is closed early. An empty part list is rejected.
func (s *S3Store) Join(ctx context.Context, destKey string, partKeys []string) error {
	if err := validateObjectKey(destKey); err != nil {
		return err
	}
	if len(partKeys) == 0 {
		return fmt.Errorf("%w: no parts to join", ErrObjectStorage)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	type part struct {
		key  string
		size int64
	}
	parts := make([]part, 0, len(partKeys))
	total := int64(0)
	for _, pk := range partKeys {
		if err := validateObjectKey(pk); err != nil {
			return err
		}
		info, err := s.client.StatObject(ctx, s.bucket, pk, minio.StatObjectOptions{})
		if err != nil {
			return fmt.Errorf("%w: stat part %q: %v", ErrObjectStorage, pk, err)
		}
		parts = append(parts, part{key: pk, size: info.Size})
		total += info.Size
	}

	bodies := make([]*minio.Object, 0, len(parts))
	defer func() {
		for _, body := range bodies {
			_ = body.Close()
		}
	}()
	for _, p := range parts {
		obj, err := s.client.GetObject(ctx, s.bucket, p.key, minio.GetObjectOptions{})
		if err != nil {
			return fmt.Errorf("%w: get part %q: %v", ErrObjectStorage, p.key, err)
		}
		bodies = append(bodies, obj)
	}

	joined := &joinedPartsReader{bodies: bodies}
	_, err := s.client.PutObject(ctx, s.bucket, destKey, joined, total,
		minio.PutObjectOptions{ContentType: "application/octet-stream"})
	if err != nil {
		return fmt.Errorf("%w: join into %q: %v", ErrObjectStorage, destKey, err)
	}
	return nil
}

// Read returns the whole object.
func (s *S3Store) Read(ctx context.Context, key string) ([]byte, error) {
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	obj, err := s.client.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, fmt.Errorf("%w: get %q: %v", ErrObjectStorage, key, err)
	}
	defer obj.Close()
	data, err := io.ReadAll(obj)
	if err != nil {
		return nil, fmt.Errorf("%w: read %q: %v", ErrObjectStorage, key, err)
	}
	return data, nil
}

// ReadHead returns at most limit leading bytes of the object. It issues a Range
// GET and wraps the body in a client-side LimitReader so the bound holds even
// when the endpoint ignores the Range header and returns the whole object as
// 200. limit must be positive. The body is always closed.
func (s *S3Store) ReadHead(ctx context.Context, key string, limit int64) ([]byte, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("%w: read limit %d must be positive", ErrObjectStorage, limit)
	}
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	opts := minio.GetObjectOptions{}
	if err := opts.SetRange(0, limit-1); err != nil {
		return nil, fmt.Errorf("%w: range: %v", ErrObjectStorage, err)
	}
	obj, err := s.client.GetObject(ctx, s.bucket, key, opts)
	if err != nil {
		return nil, fmt.Errorf("%w: get head %q: %v", ErrObjectStorage, key, err)
	}
	defer obj.Close()
	data, err := io.ReadAll(io.LimitReader(obj, limit))
	if err != nil {
		return nil, fmt.Errorf("%w: read head %q: %v", ErrObjectStorage, key, err)
	}
	return data, nil
}

// Verify writes the probe sample, reads it back, compares the bytes and drops
// the probe object. A read-back mismatch reports ok=false; a backing-store
// failure is returned as a classified error. The probe object is removed on
// every path so the bucket holds no test residue.
func (s *S3Store) Verify(ctx context.Context, key string, sample []byte) (bool, string, int64, error) {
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

// joinedPartsReader streams part bodies in order, concatenated without
// buffering the joined object. It moves to the next body at EOF and returns
// io.EOF only after the last body.
type joinedPartsReader struct {
	bodies []*minio.Object
	idx    int
}

func (r *joinedPartsReader) Read(p []byte) (int, error) {
	for r.idx < len(r.bodies) {
		n, err := r.bodies[r.idx].Read(p)
		if n > 0 {
			return n, nil
		}
		if err == io.EOF {
			r.idx++
			continue
		}
		return n, err
	}
	return 0, io.EOF
}

// validateObjectKey rejects empty keys, absolute-looking keys and ".." segments
// so a request cannot reference a sibling key outside the intended namespace.
func validateObjectKey(key string) error {
	if strings.TrimSpace(key) == "" {
		return fmt.Errorf("%w: empty key", ErrObjectStorage)
	}
	if strings.HasPrefix(key, "/") || strings.HasPrefix(key, "\\") {
		return fmt.Errorf("%w: key %q must not start with a slash", ErrObjectStorage, key)
	}
	normalized := strings.ReplaceAll(key, "\\", "/")
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return fmt.Errorf("%w: key %q must not contain a .. segment", ErrObjectStorage, key)
		}
	}
	return nil
}
