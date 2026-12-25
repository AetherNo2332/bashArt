package infra

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestStorageTuning_TransferTimeoutBoundsTheDriverRoundTrip exercises the
// timeout through a real request against a deliberately slow OSS endpoint
// rather than only reading httpc.Timeout: the claim is that a stuck transfer is
// aborted, and only a round-trip proves it. The same endpoint answers a
// zero-tuning store normally, so the failure is the timeout and not the handler.
func TestStorageTuning_TransferTimeoutBoundsTheDriverRoundTrip(t *testing.T) {
	const endpointDelay = 500 * time.Millisecond
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(endpointDelay):
		case <-r.Context().Done():
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	cfg := AliyunConfig{Endpoint: srv.URL, Bucket: "tuning-bucket", AccessKeyID: "ak", SecretAccessKey: "sk"}
	store, err := newAliyunStore(cfg, StorageTuning{TransferTimeout: 20 * time.Millisecond})
	if err != nil {
		t.Fatalf("newAliyunStore: %v", err)
	}
	start := time.Now()
	err = store.Put(context.Background(), "k/obj.bin", []byte("x"))
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("Put = nil, want a timeout error")
	}
	if !errors.Is(err, ErrAliyunOSS) {
		t.Fatalf("err = %v, want ErrAliyunOSS", err)
	}
	if elapsed >= endpointDelay {
		t.Fatalf("Put returned after %s, want the %s timeout to fire first", elapsed, store.httpc.Timeout)
	}

	// Zero tuning on the same endpoint still waits for the slow answer: the
	// historical client has no timeout.
	unbounded, err := newAliyunStore(cfg, StorageTuning{})
	if err != nil {
		t.Fatalf("newAliyunStore: %v", err)
	}
	if unbounded.httpc.Timeout != 0 {
		t.Fatalf("zero tuning client timeout = %s, want 0", unbounded.httpc.Timeout)
	}
	if err := unbounded.Put(context.Background(), "k/obj.bin", []byte("x")); err != nil {
		t.Fatalf("Put with zero tuning = %v, want nil", err)
	}
}

// TestStorageTuning_TransferTimeoutReachesEveryHandSignedDriver pins the
// construction wiring for the two drivers the round-trip test does not drive.
func TestStorageTuning_TransferTimeoutReachesEveryHandSignedDriver(t *testing.T) {
	tuning := StorageTuning{TransferTimeout: 3 * time.Second, MaxErrorBodyBytes: 1024}

	cos, err := newTencentStore(TencentConfig{Endpoint: "https://cos.ap-guangzhou.myqcloud.com", Bucket: "b", AccessKeyID: "ak", SecretAccessKey: "sk"}, tuning)
	if err != nil {
		t.Fatalf("newTencentStore: %v", err)
	}
	if cos.httpc.Timeout != tuning.TransferTimeout || cos.errorBodyLimit != tuning.MaxErrorBodyBytes {
		t.Fatalf("tencent tuning = (%s, %d), want (%s, %d)", cos.httpc.Timeout, cos.errorBodyLimit, tuning.TransferTimeout, tuning.MaxErrorBodyBytes)
	}

	qn, err := newQiniuStore(QiniuConfig{AccessKeyID: "ak", SecretAccessKey: "sk", Bucket: "b", Region: "z0"}, tuning)
	if err != nil {
		t.Fatalf("newQiniuStore: %v", err)
	}
	if qn.httpc.Timeout != tuning.TransferTimeout || qn.errorBodyLimit != tuning.MaxErrorBodyBytes {
		t.Fatalf("qiniu tuning = (%s, %d), want (%s, %d)", qn.httpc.Timeout, qn.errorBodyLimit, tuning.TransferTimeout, tuning.MaxErrorBodyBytes)
	}
}

// TestStorageTuning_ErrorBodyTruncatedToTheConfiguredCeiling proves the non-2xx
// OSS error body is cut at MaxErrorBodyBytes bytes and that the zero value keeps
// the whole 64 KiB fallback window.
func TestStorageTuning_ErrorBodyTruncatedToTheConfiguredCeiling(t *testing.T) {
	const bodySize = 4096
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(strings.Repeat("e", bodySize)))
	}))
	t.Cleanup(srv.Close)

	cfg := AliyunConfig{Endpoint: srv.URL, Bucket: "tuning-bucket", AccessKeyID: "ak", SecretAccessKey: "sk"}

	truncated, err := newAliyunStore(cfg, StorageTuning{MaxErrorBodyBytes: 16})
	if err != nil {
		t.Fatalf("newAliyunStore: %v", err)
	}
	err = truncated.Put(context.Background(), "k/obj.bin", []byte("x"))
	var status *ossStatusError
	if !errors.As(err, &status) {
		t.Fatalf("err = %v, want *ossStatusError", err)
	}
	if len(status.detail) != 16 {
		t.Fatalf("detail length = %d, want 16", len(status.detail))
	}

	full, err := newAliyunStore(cfg, StorageTuning{})
	if err != nil {
		t.Fatalf("newAliyunStore: %v", err)
	}
	err = full.Put(context.Background(), "k/obj.bin", []byte("x"))
	if !errors.As(err, &status) {
		t.Fatalf("err = %v, want *ossStatusError", err)
	}
	if len(status.detail) != bodySize {
		t.Fatalf("detail length = %d, want %d under the 64 KiB fallback", len(status.detail), bodySize)
	}
}

// TestStorageTuning_NonSeekableBufferCeilingIsOverridden drives the non-seekable
// upload path against the fake S3 endpoint: a body above the tuned ceiling fails
// closed, a body at the ceiling uploads.
func TestStorageTuning_NonSeekableBufferCeilingIsOverridden(t *testing.T) {
	fake, endpoint := newFakeS3(t)
	store, err := newS3Store(S3Config{
		Endpoint: endpoint, Bucket: "tuning-bucket",
		AccessKeyID: "ak", SecretAccessKey: "sk", Secure: false, PathStyle: true,
	}, StorageTuning{MaxBufferedUploadBytes: 4})
	if err != nil {
		t.Fatalf("newS3Store: %v", err)
	}
	ctx := context.Background()

	oversized := &plainReader{data: []byte("too-long")}
	if err := store.putObject(ctx, "alpha/over.bin", oversized, -1); err == nil {
		t.Fatal("putObject above the tuned ceiling = nil, want a bounded-upload error")
	}

	within := &plainReader{data: []byte("abcd")}
	if err := store.putObject(ctx, "alpha/fits.bin", within, -1); err != nil {
		t.Fatalf("putObject at the tuned ceiling: %v", err)
	}
	fake.mu.Lock()
	stored := fake.objects["tuning-bucket/alpha/fits.bin"]
	fake.mu.Unlock()
	if string(stored) != "abcd" {
		t.Fatalf("stored = %q, want %q", stored, "abcd")
	}
}

// TestStorageTuning_ZeroValuesKeepTheHistoricalDefaults pins the fallback for
// every driver built through the exported constructors.
func TestStorageTuning_ZeroValuesKeepTheHistoricalDefaults(t *testing.T) {
	zero := StorageTuning{}

	if got := zero.errorBodyLimit(ossErrorBodyLimit); got != ossErrorBodyLimit {
		t.Fatalf("errorBodyLimit fallback = %d, want %d", got, ossErrorBodyLimit)
	}
	if got := zero.bufferedUploadLimit(); got != DefaultS3MaxBufferedUploadSize {
		t.Fatalf("bufferedUploadLimit fallback = %d, want %d", got, DefaultS3MaxBufferedUploadSize)
	}
	if got := zero.transferHTTPClient().Timeout; got != 0 {
		t.Fatalf("transferHTTPClient timeout = %s, want 0", got)
	}

	ali, err := NewAliyunStore(AliyunConfig{Endpoint: "https://oss-cn-hangzhou.aliyuncs.com", Bucket: "b", AccessKeyID: "ak", SecretAccessKey: "sk"})
	if err != nil {
		t.Fatalf("NewAliyunStore: %v", err)
	}
	if ali.httpc.Timeout != 0 || ali.errorBodyLimit != ossErrorBodyLimit {
		t.Fatalf("aliyun defaults = (%s, %d), want (0, %d)", ali.httpc.Timeout, ali.errorBodyLimit, ossErrorBodyLimit)
	}

	cos, err := NewTencentStore(TencentConfig{Endpoint: "https://cos.ap-guangzhou.myqcloud.com", Bucket: "b", AccessKeyID: "ak", SecretAccessKey: "sk"})
	if err != nil {
		t.Fatalf("NewTencentStore: %v", err)
	}
	if cos.httpc.Timeout != 0 || cos.errorBodyLimit != cosErrorBodyLimit {
		t.Fatalf("tencent defaults = (%s, %d), want (0, %d)", cos.httpc.Timeout, cos.errorBodyLimit, cosErrorBodyLimit)
	}

	qn, err := NewQiniuStore(QiniuConfig{AccessKeyID: "ak", SecretAccessKey: "sk", Bucket: "b", Region: "z0"})
	if err != nil {
		t.Fatalf("NewQiniuStore: %v", err)
	}
	if qn.httpc.Timeout != 0 || qn.errorBodyLimit != qiniuErrorBodyLimit {
		t.Fatalf("qiniu defaults = (%s, %d), want (0, %d)", qn.httpc.Timeout, qn.errorBodyLimit, qiniuErrorBodyLimit)
	}

	_, endpoint := newFakeS3(t)
	s3Store, err := NewS3Store(S3Config{
		Endpoint: endpoint, Bucket: "tuning-bucket",
		AccessKeyID: "ak", SecretAccessKey: "sk", Secure: false, PathStyle: true,
	})
	if err != nil {
		t.Fatalf("NewS3Store: %v", err)
	}
	if s3Store.maxBufferedUpload != DefaultS3MaxBufferedUploadSize {
		t.Fatalf("s3 buffered upload = %d, want %d", s3Store.maxBufferedUpload, DefaultS3MaxBufferedUploadSize)
	}
}

// TestStorageTuning_NewStorageForwardsTheTuning pins the single construction
// entry point the composition root calls.
func TestStorageTuning_NewStorageForwardsTheTuning(t *testing.T) {
	_, endpoint := newFakeS3(t)
	cfg := StorageConfig{
		Driver: "s3",
		S3: S3Config{
			Endpoint: endpoint, Bucket: "tuning-bucket",
			AccessKeyID: "ak", SecretAccessKey: "sk", Secure: false, PathStyle: true,
		},
		Tuning: StorageTuning{MaxBufferedUploadBytes: 8},
	}
	st, err := NewStorage(cfg, t.TempDir(), 0)
	if err != nil {
		t.Fatalf("NewStorage: %v", err)
	}
	s3Store, ok := st.Objects.(*S3Store)
	if !ok {
		t.Fatalf("Objects = %T, want *S3Store", st.Objects)
	}
	if s3Store.maxBufferedUpload != 8 {
		t.Fatalf("s3 buffered upload = %d, want 8", s3Store.maxBufferedUpload)
	}
}
