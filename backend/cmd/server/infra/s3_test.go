package infra

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// fakeS3Server is an in-memory S3-compatible endpoint. It supports PUT/GET/
// HEAD/DELETE against path-style URLs. GET honors Range by default (206 +
// Content-Range); ignoreRange mimics an endpoint that ignores Range and
// returns the whole object as 200. Missing objects return the S3 XML error
// shape with Code NoSuchKey.
type fakeS3Server struct {
	mu          sync.Mutex
	objects     map[string][]byte
	ignoreRange bool
}

func newFakeS3(t *testing.T) (*fakeS3Server, string) {
	t.Helper()
	f := &fakeS3Server{objects: map[string][]byte{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv.URL
}

func (f *fakeS3Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 2)
	if len(parts) != 2 {
		http.NotFound(w, r)
		return
	}
	bucket, key := parts[0], parts[1]
	rid := bucket + "/" + key

	switch r.Method {
	case http.MethodPut:
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(r.Header.Get("Content-Encoding"), "aws-chunked") {
			body = decodeAwsChunked(body)
		}
		f.mu.Lock()
		f.objects[rid] = body
		f.mu.Unlock()
		w.WriteHeader(http.StatusOK)

	case http.MethodHead:
		f.mu.Lock()
		data, ok := f.objects[rid]
		f.mu.Unlock()
		if !ok {
			f.notFound(w, r)
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
		w.WriteHeader(http.StatusOK)

	case http.MethodGet:
		f.mu.Lock()
		data, ok := f.objects[rid]
		f.mu.Unlock()
		if !ok {
			f.notFound(w, r)
			return
		}
		w.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
		if !f.ignoreRange {
			if rng := r.Header.Get("Range"); rng != "" {
				start, end, ok := parseRange(rng, len(data))
				if !ok {
					f.notFound(w, r)
					return
				}
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
				w.Header().Set("Content-Length", strconv.Itoa(end-start+1))
				w.WriteHeader(http.StatusPartialContent)
				w.Write(data[start : end+1])
				return
			}
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.Write(data)

	case http.MethodDelete:
		f.mu.Lock()
		delete(f.objects, rid)
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}
}

func (f *fakeS3Server) notFound(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(http.StatusNotFound)
	_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>NoSuchKey</Code><Message>The specified key does not exist.</Message><Key>`+r.URL.Path+`</Key></Error>`)
}

// decodeAwsChunked unwraps the aws-chunked SigV4 streaming framing the SDK
// sends when the body cannot be buffered for a signed hash. Chunk signatures
// are ignored: this fake does not verify signatures, only reassembles bytes.
func decodeAwsChunked(body []byte) []byte {
	var out []byte
	rest := body
	for {
		nl := bytes.Index(rest, []byte("\r\n"))
		if nl < 0 {
			break
		}
		line := rest[:nl]
		if semi := bytes.Index(line, []byte(";")); semi >= 0 {
			line = line[:semi]
		}
		size, err := strconv.ParseInt(string(line), 16, 64)
		if err != nil {
			break
		}
		rest = rest[nl+2:]
		if size == 0 {
			break
		}
		if int64(len(rest)) < size {
			break
		}
		out = append(out, rest[:size]...)
		rest = rest[size:]
		if len(rest) >= 2 && rest[0] == '\r' && rest[1] == '\n' {
			rest = rest[2:]
		}
	}
	return out
}

func parseRange(header string, size int) (int, int, bool) {
	if !strings.HasPrefix(header, "bytes=") {
		return 0, 0, false
	}
	startStr, endStr, found := strings.Cut(strings.TrimPrefix(header, "bytes="), "-")
	if !found {
		return 0, 0, false
	}
	start, err1 := strconv.Atoi(startStr)
	end, err2 := strconv.Atoi(endStr)
	if err1 != nil || err2 != nil || start < 0 || end < start || start >= size {
		return 0, 0, false
	}
	if end >= size {
		end = size - 1
	}
	return start, end, true
}

func newTestS3Store(t *testing.T, endpoint string) *S3Store {
	t.Helper()
	store, err := NewS3Store(S3Config{
		Endpoint:        endpoint,
		Bucket:          "test-bucket",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
		Secure:          false,
		PathStyle:       true,
	})
	if err != nil {
		t.Fatalf("NewS3Store: %v", err)
	}
	return store
}

func TestS3Store_PutReadRoundtrip(t *testing.T) {
	_, endpoint := newFakeS3(t)
	store := newTestS3Store(t, endpoint)
	ctx := context.Background()

	payload := []byte("hello s3")
	if err := store.Put(ctx, "alpha/obj.bin", payload); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, err := store.Read(ctx, "alpha/obj.bin")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if string(got) != string(payload) {
		t.Fatalf("Read = %q, want %q", got, payload)
	}
}

func TestS3Store_DeleteIsIdempotent(t *testing.T) {
	_, endpoint := newFakeS3(t)
	store := newTestS3Store(t, endpoint)
	ctx := context.Background()

	if err := store.Put(ctx, "gone", []byte("x")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if err := store.Delete(ctx, "gone"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	// Deleting a missing object must not error: a retried outbox job keeps
	// succeeding.
	if err := store.Delete(ctx, "gone"); err != nil {
		t.Fatalf("Delete missing: %v", err)
	}
	_, err := store.Read(ctx, "gone")
	if !errors.Is(err, ErrObjectStorage) {
		t.Fatalf("Read missing err = %v, want ErrObjectStorage", err)
	}
}

func TestS3Store_JoinConcatenatesPartsInOrder(t *testing.T) {
	_, endpoint := newFakeS3(t)
	store := newTestS3Store(t, endpoint)
	ctx := context.Background()

	parts := map[string]string{"p1": "aaa", "p2": "bbb", "p3": "ccc"}
	for k, v := range parts {
		if err := store.Put(ctx, k, []byte(v)); err != nil {
			t.Fatalf("Put %s: %v", k, err)
		}
	}
	if err := store.Join(ctx, "joined", []string{"p1", "p2", "p3"}); err != nil {
		t.Fatalf("Join: %v", err)
	}
	got, err := store.Read(ctx, "joined")
	if err != nil {
		t.Fatalf("Read joined: %v", err)
	}
	if string(got) != "aaabbbccc" {
		t.Fatalf("joined = %q, want %q", got, "aaabbbccc")
	}
}

func TestS3Store_JoinMissingPartFails(t *testing.T) {
	_, endpoint := newFakeS3(t)
	store := newTestS3Store(t, endpoint)
	ctx := context.Background()

	if err := store.Put(ctx, "p1", []byte("aaa")); err != nil {
		t.Fatalf("Put p1: %v", err)
	}
	err := store.Join(ctx, "joined", []string{"p1", "missing"})
	if !errors.Is(err, ErrObjectStorage) {
		t.Fatalf("Join err = %v, want ErrObjectStorage", err)
	}
}

func TestS3Store_JoinRejectsEmptyParts(t *testing.T) {
	_, endpoint := newFakeS3(t)
	store := newTestS3Store(t, endpoint)
	err := store.Join(context.Background(), "joined", nil)
	if !errors.Is(err, ErrObjectStorage) {
		t.Fatalf("Join err = %v, want ErrObjectStorage", err)
	}
}

func TestS3Store_ReadHeadHonorsRange(t *testing.T) {
	_, endpoint := newFakeS3(t)
	store := newTestS3Store(t, endpoint)
	ctx := context.Background()

	if err := store.Put(ctx, "head", []byte("0123456789")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, err := store.ReadHead(ctx, "head", 4)
	if err != nil {
		t.Fatalf("ReadHead: %v", err)
	}
	if string(got) != "0123" {
		t.Fatalf("ReadHead = %q, want %q", got, "0123")
	}
}

// When the endpoint ignores Range and returns the whole object as 200, the
// client-side LimitReader still keeps the read to limit bytes.
func TestS3Store_ReadHeadIsBoundedWhenEndpointIgnoresRange(t *testing.T) {
	fake, endpoint := newFakeS3(t)
	fake.ignoreRange = true
	store := newTestS3Store(t, endpoint)
	ctx := context.Background()

	if err := store.Put(ctx, "head", []byte("0123456789")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, err := store.ReadHead(ctx, "head", 4)
	if err != nil {
		t.Fatalf("ReadHead: %v", err)
	}
	if len(got) != 4 {
		t.Fatalf("ReadHead length = %d, want 4 (endpoint ignored Range)", len(got))
	}
	if string(got) != "0123" {
		t.Fatalf("ReadHead = %q, want %q", got, "0123")
	}
}

func TestS3Store_ReadHeadRejectsNonPositiveLimit(t *testing.T) {
	_, endpoint := newFakeS3(t)
	store := newTestS3Store(t, endpoint)
	for _, limit := range []int64{0, -1} {
		_, err := store.ReadHead(context.Background(), "head", limit)
		if !errors.Is(err, ErrObjectStorage) {
			t.Fatalf("limit %d: err = %v, want ErrObjectStorage", limit, err)
		}
	}
}

func TestS3Store_RejectsUnsafeKeys(t *testing.T) {
	_, endpoint := newFakeS3(t)
	store := newTestS3Store(t, endpoint)
	ctx := context.Background()
	for _, key := range []string{"", "/abs", "\\abs", "a/../b", "..", "a/../../b"} {
		if err := store.Put(ctx, key, []byte("x")); !errors.Is(err, ErrObjectStorage) {
			t.Fatalf("Put key %q: err = %v, want ErrObjectStorage", key, err)
		}
	}
}

func TestNewStorage_LocalSharesLocalStore(t *testing.T) {
	st, err := NewStorage(StorageConfig{Local: LocalConfig{PublicBaseURL: "https://local.example.com"}}, t.TempDir(), 0)
	if err != nil {
		t.Fatalf("NewStorage: %v", err)
	}
	if st.Objects != st.Local {
		t.Fatalf("local backend: Objects = %p, Local = %p, want the same *LocalStore", st.Objects, st.Local)
	}
	if st.Local == nil {
		t.Fatalf("Local staging volume is nil")
	}
}

func TestNewStorage_S3PairsDriverWithLocalVolume(t *testing.T) {
	_, endpoint := newFakeS3(t)
	cfg := StorageConfig{Driver: "s3", S3: S3Config{
		Endpoint: endpoint, Bucket: "test-bucket",
		AccessKeyID: "ak", SecretAccessKey: "sk", Secure: false, PathStyle: true,
	}}
	st, err := NewStorage(cfg, t.TempDir(), 0)
	if err != nil {
		t.Fatalf("NewStorage: %v", err)
	}
	if _, ok := st.Objects.(*S3Store); !ok {
		t.Fatalf("Objects = %T, want *S3Store", st.Objects)
	}
	if st.Local == nil {
		t.Fatalf("Local staging volume is nil")
	}
	if st.Objects == st.Local {
		t.Fatalf("S3 backend must not share the LocalStore as Objects")
	}
}

func TestNewStorage_UnknownDriverRejected(t *testing.T) {
	_, err := NewStorage(StorageConfig{Driver: "ftp"}, t.TempDir(), 0)
	if !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("err = %v, want ErrInvalidConfig", err)
	}
}

func TestNewS3Store_RejectsIncompleteConfig(t *testing.T) {
	for _, cfg := range []S3Config{
		{},
		{Endpoint: "http://127.0.0.1:9000", Bucket: "b", AccessKeyID: "ak"},
		{Endpoint: "http://127.0.0.1:9000", Bucket: "b", SecretAccessKey: "sk"},
	} {
		if _, err := NewS3Store(cfg); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("cfg %+v: err = %v, want ErrInvalidConfig", cfg, err)
		}
	}
}

// TestS3Store_VerifyRoundTrip proves the S3 self-check writes a probe, reads it
// back byte-for-byte, removes the probe object and reports the sample digest.
func TestS3Store_VerifyRoundTrip(t *testing.T) {
	fake, endpoint := newFakeS3(t)
	store := newTestS3Store(t, endpoint)
	ctx := context.Background()
	sample := []byte("s3 self-check probe")
	digest := sha256.Sum256(sample)
	wantDigest := hex.EncodeToString(digest[:])

	ok, gotDigest, gotBytes, err := store.Verify(ctx, "probe/round-trip", sample)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !ok {
		t.Fatal("Verify reported a read-back mismatch")
	}
	if gotDigest != wantDigest {
		t.Fatalf("digest = %q, want %q", gotDigest, wantDigest)
	}
	if gotBytes != int64(len(sample)) {
		t.Fatalf("bytes = %d, want %d", gotBytes, len(sample))
	}
	fake.mu.Lock()
	_, probeStillPresent := fake.objects["test-bucket/probe/round-trip"]
	fake.mu.Unlock()
	if probeStillPresent {
		t.Fatal("probe object was not removed after Verify")
	}
}
