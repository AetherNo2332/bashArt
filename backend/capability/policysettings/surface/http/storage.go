// Package http is the administrative HTTP surface of capability/policysettings.
// The storage file serves the platform storage.system configuration admin axis:
// a masked read, a CAS save that re-mirrors the platform location snapshot, and
// a draft connectivity self-check. It holds no storage rule of its own; every
// check is also enforced for in-process callers.
package http

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"bashart/backend/capability/policysettings/api"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/httpx"
)

const (
	// StorageRoute is the platform storage configuration mount point.
	StorageRoute = "/admin/settings/storage"
	// StorageTestRoute is the draft connectivity self-check mount point.
	StorageTestRoute = "/admin/settings/storage/test"

	// testLimitPerWindow bounds one administrator's storage self-checks per
	// window. The limiter is in-process only: a clustered rollout needs a
	// shared KV/Redis counter (DEBT-ADMIN-LIMIT-01).
	testLimitPerWindow = 6
	testWindow         = time.Minute
)

// StorageService is the narrow contract the platform storage admin axis calls.
type StorageService interface {
	// MaskedPlatformStorageConfig reads the admin-safe projection without secret material.
	MaskedPlatformStorageConfig(ctx context.Context) (api.MaskedPlatformStorageConfig, error)
	// SavePlatformStorageConfig validates, seals credentials and persists the
	// row under the revision CAS; it returns the masked projection of the row.
	SavePlatformStorageConfig(ctx context.Context, actorID string, in api.PlatformStorageConfigInput, expectedRevision int64) (api.MaskedPlatformStorageConfig, error)
	// RecordPlatformStorageTest writes the self-check digest and timestamp onto
	// the existing platform row; an absent row fails closed.
	RecordPlatformStorageTest(ctx context.Context, actorID, digest string, expectedRevision int64) (api.Setting, error)
	// ProbePlatformStorageDraft merges the submission with the stored row, opens
	// the effective credentials and returns the runtime for a temporary probe
	// driver. Nothing is persisted.
	ProbePlatformStorageDraft(ctx context.Context, in api.PlatformStorageConfigInput) (api.PlatformStorageRuntime, error)
}

// ProbeRunner runs one write → read-back → delete connectivity probe over a
// temporary driver built from the draft runtime.
type ProbeRunner interface {
	Verify(ctx context.Context, key string, sample []byte) (ok bool, digest string, bytes int64, err error)
}

// ProbeBuilder builds the temporary probe driver from the draft runtime. A nil
// builder fails closed: the admin axis never invents an OK verdict.
type ProbeBuilder func(api.PlatformStorageRuntime) (ProbeRunner, error)

// reasonClassifier is the optional driver seam that maps a backing-store failure
// onto a stable probe reason token without the surface importing a driver package.
type reasonClassifier interface {
	ClassifyReason(error) string
}

// StorageDeps wires the surface to the capability and the assembly seams.
type StorageDeps struct {
	Service StorageService
	// Authorize resolves the acting administrator. It returns a classified
	// error: ClassUnauthenticated for no resolvable session, ClassDenied for a
	// non-admin session; the transport maps them to 401 and 403.
	Authorize func(context.Context, *http.Request) (string, error)
	// ProbeBuilder builds the one-shot probe driver for the draft configuration.
	// Optional: nil fails closed with 503 on the test axis.
	ProbeBuilder ProbeBuilder
	// Reconcile re-mirrors the persisted platform configuration onto its platform
	// location snapshot after a successful save. Optional: nil skips the step.
	Reconcile func(context.Context) error
	// NewID mints the probe object key. Optional: a constant key is used when nil.
	NewID func() (string, error)
	// Now is the clock for the in-process self-check rate window. Optional: nil
	// falls back to time.Now().UTC(). The counter is in-process only and the
	// window is not persisted; the injected clock keeps the limit judgment
	// deterministic in tests.
	Now func() time.Time
}

// StorageHandler serves the platform storage configuration admin axis.
type StorageHandler struct {
	service      StorageService
	authorize    func(context.Context, *http.Request) (string, error)
	probeBuilder ProbeBuilder
	reconcile    func(context.Context) error
	newID        func() (string, error)
	now          func() time.Time
	limiter      *limiter

	// mu serializes saves and self-checks so two concurrent admin writes cannot
	// race the snapshot reconcile; the row's own revision CAS still rejects a
	// stale write.
	mu sync.Mutex
}

// NewStorageHandler validates the ports.
func NewStorageHandler(deps StorageDeps) (*StorageHandler, error) {
	if deps.Service == nil {
		return nil, errors.New("policysettings/http: StorageDeps.Service is required")
	}
	if deps.Authorize == nil {
		return nil, errors.New("policysettings/http: StorageDeps.Authorize is required")
	}
	now := deps.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &StorageHandler{
		service:      deps.Service,
		authorize:    deps.Authorize,
		probeBuilder: deps.ProbeBuilder,
		reconcile:    deps.Reconcile,
		newID:        deps.NewID,
		now:          now,
		limiter:      newLimiter(),
	}, nil
}

// ServeHTTP routes the three supported verbs.
func (h *StorageHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	actor, err := h.authorize(r.Context(), r)
	if err != nil {
		writeClassified(w, err)
		return
	}
	actor = strings.TrimSpace(actor)
	if actor == "" {
		writeError(w, http.StatusForbidden, "policysettings.forbidden", "administrator authorization is required")
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.read(w, r)
	case http.MethodPut:
		h.save(w, r, actor)
	case http.MethodPost:
		h.test(w, r, actor)
	default:
		w.Header().Set("Allow", "GET, PUT, POST")
		writeError(w, http.StatusMethodNotAllowed, "policysettings.method", "method not allowed")
	}
}

// read serves GET /admin/settings/storage: the masked configuration, never a
// secret. A missing row projects as the zero value.
func (h *StorageHandler) read(w http.ResponseWriter, r *http.Request) {
	masked, err := h.service.MaskedPlatformStorageConfig(r.Context())
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, masked)
}

// save serves PUT /admin/settings/storage: the CAS save, then the platform
// location snapshot reconcile. The saved row is the authority for later uploads
// and token signing; this batch does not hot-reload the in-process active
// backend, so a restart adopts the persisted configuration.
func (h *StorageHandler) save(w http.ResponseWriter, r *http.Request, actor string) {
	var in api.PlatformStorageConfigInput
	if err := decodeStorageBody(w, r, &in); err != nil {
		return
	}
	expectedRevision, ok := parseRevision(w, r)
	if !ok {
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	masked, err := h.service.SavePlatformStorageConfig(r.Context(), actor, in, expectedRevision)
	if err != nil {
		writeClassified(w, err)
		return
	}
	if h.reconcile != nil {
		if err := h.reconcile(r.Context()); err != nil {
			writeClassified(w, errclass.Wrap(errclass.ClassUnavailable, "policysettings.reconcile", "platform location snapshot reconcile failed", err))
			return
		}
	}
	writeJSON(w, http.StatusOK, masked)
}

// test serves POST /admin/settings/storage/test: the draft configuration is probed
// over a temporary driver. A successful round-trip records the digest on the
// persisted row; a failure keeps the previous tested digest untouched.
func (h *StorageHandler) test(w http.ResponseWriter, r *http.Request, actor string) {
	var in api.PlatformStorageConfigInput
	if err := decodeStorageBody(w, r, &in); err != nil {
		return
	}
	if !h.limiter.allow(actor, h.now()) {
		writeError(w, http.StatusTooManyRequests, "policysettings.rate_limited", "too many storage probes, try again later")
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	runtime, err := h.service.ProbePlatformStorageDraft(r.Context(), in)
	if err != nil {
		writeClassified(w, err)
		return
	}

	// The local driver serves the local volume; its verify cycle is not a remote
	// backing-store self-check, so the verdict is skipped rather than OK.
	if runtime.Driver == api.DriverLocal {
		writeJSON(w, http.StatusOK, probeVerdict{
			OK:      false,
			Reason:  api.StorageProbeSkipped,
			Message: "local backend: no remote backing store to self-check",
		})
		return
	}

	if h.probeBuilder == nil {
		writeClassified(w, errclass.NewError(errclass.ClassUnavailable, "policysettings.probe", "probe builder is not wired"))
		return
	}
	runner, err := h.probeBuilder(runtime)
	if err != nil {
		writeClassified(w, err)
		return
	}

	id, err := h.probeKey()
	if err != nil {
		writeClassified(w, err)
		return
	}
	sample := []byte("bashart storage self-check probe")
	ok, digest, size, err := runner.Verify(r.Context(), "probe/"+id, sample)
	if err != nil {
		reason := ""
		if c, ok := runner.(reasonClassifier); ok {
			reason = c.ClassifyReason(err)
		}
		writeClassified(w, errclass.Wrap(errclass.ClassUnavailable, "policysettings.probe", reason, err))
		return
	}
	if !ok {
		writeJSON(w, http.StatusBadRequest, probeVerdict{
			OK:      false,
			Reason:  api.StorageProbeReadBackMismatch,
			Message: "read-back mismatch: probe object bytes did not match the sample",
		})
		return
	}

	// Q5: the self-check digest and timestamp are written onto the persisted
	// platform row; the probe object itself is removed by the runner.
	masked, err := h.service.MaskedPlatformStorageConfig(r.Context())
	if err != nil {
		writeClassified(w, err)
		return
	}
	if _, err := h.service.RecordPlatformStorageTest(r.Context(), actor, digest, masked.Revision); err != nil {
		writeClassified(w, err)
		return
	}
	after, err := h.service.MaskedPlatformStorageConfig(r.Context())
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, probeVerdict{
		OK:       true,
		Reason:   api.StorageProbeOK,
		Digest:   digest,
		Bytes:    size,
		TestedAt: after.TestedAt,
	})
}

// probeVerdict is the wire projection of one self-check. Secrets never appear;
// only the round-trip digest, byte count and stable reason ride along.
type probeVerdict struct {
	OK       bool   `json:"ok"`
	Reason   string `json:"reason,omitempty"`
	Message  string `json:"message,omitempty"`
	Digest   string `json:"digest,omitempty"`
	Bytes    int64  `json:"bytes,omitempty"`
	TestedAt string `json:"tested_at,omitempty"`
}

// decodeStorageBody decodes the bounded strict JSON body. Unknown fields are
// refused rather than silently dropped.
func decodeStorageBody(w http.ResponseWriter, r *http.Request, dst *api.PlatformStorageConfigInput) error {
	if err := httpx.DecodeJSON(w, r, dst, maxRequestBody); err != nil {
		if errors.Is(err, httpx.ErrTrailingData) {
			writeError(w, http.StatusBadRequest, "policysettings.json", "trailing content after JSON body")
		} else if httpx.IsTooLarge(err) {
			writeError(w, http.StatusRequestEntityTooLarge, "policysettings.body", "request body is too large")
		} else {
			writeError(w, http.StatusBadRequest, "policysettings.json", "invalid JSON body")
		}
		return err
	}
	return nil
}

// parseRevision reads the expected_revision query parameter, defaulting to 0.
func parseRevision(w http.ResponseWriter, r *http.Request) (int64, bool) {
	raw := r.URL.Query().Get("expected_revision")
	if raw == "" {
		return 0, true
	}
	parsed, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || parsed < 0 {
		writeError(w, http.StatusBadRequest, "policysettings.revision", "expected_revision must be a non-negative integer")
		return 0, false
	}
	return parsed, true
}

// probeKey mints the probe object key through the injected id generator, falling
// back to a constant key when no generator is wired.
func (h *StorageHandler) probeKey() (string, error) {
	if h.newID == nil {
		return "self-check", nil
	}
	return h.newID()
}

// limiter is the in-process per-actor storage self-check rate guard. It is
// deliberately single-instance: a clustered rollout needs a shared KV/Redis
// counter (DEBT-ADMIN-LIMIT-01).
type limiter struct {
	mu     sync.Mutex
	hits   map[string][]time.Time
	window time.Duration
}

func newLimiter() *limiter {
	return &limiter{hits: map[string][]time.Time{}, window: testWindow}
}

func (l *limiter) allow(actor string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-l.window)
	kept := l.hits[actor][:0]
	for _, at := range l.hits[actor] {
		if at.After(cutoff) {
			kept = append(kept, at)
		}
	}
	if len(kept) >= testLimitPerWindow {
		l.hits[actor] = kept
		return false
	}
	kept = append(kept, now)
	l.hits[actor] = kept
	return true
}
