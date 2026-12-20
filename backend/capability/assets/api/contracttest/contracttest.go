// Package contracttest runs the assets capability contract against any
// implementation. It depends only on api/ plus in-memory fakes, so it is the
// consumer-side proof that the contract is implementable without a database, a
// cache, a disk or an object store.
package contracttest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

// Deps is the dependency statement of the capability. It is an alias of the
// contract type so a consumer outside the api/ subtree can hand its fakes to
// the implementation without naming the port declarations directly.
type Deps = api.Deps

// Domain is the full contract surface of the capability.
type Domain interface {
	api.ResourceManager
	api.ResourceReader
	api.QuotaChecker
	api.AssetCatalog
	api.MediaProber
	api.AdminResources
}

// SettingLevel is one of the two object-storage setting levels: the
// storage-specific setting and the system default (D12 dropped the user
// history level).
type SettingLevel struct {
	Bucket   string
	Endpoint string
	CDN      string
	OK       bool
	Err      error
}

// State is one fake user_storage_states row plus its grant.
type State struct {
	Used      int64
	Granted   int64
	OverSince time.Time
}

// Fake is a zero-IO implementation of the api.Deps ports. NewFake returns it
// for every port and wraps it as api.Objects so the object-storage read and the
// local-disk read can stay on separate simulated stores. Two Module instances
// built over one Fake share every fact, which is exactly what the multi-instance
// contract needs to prove.
type Fake struct {
	mu sync.Mutex
	// auditMu is separate from mu: DeleteResourceRowThen holds mu while it runs
	// the audit callback, and the callback must not deadlock on the same lock.
	auditMu sync.Mutex

	Objects      map[string][]byte
	KV           map[string]int64
	Reservations []api.Reservation
	Resources    map[string]api.Resource
	Sessions     map[string]api.ChunkState
	DeletionJobs map[string]api.DeletionJob
	OffloadJobs  map[string]api.OffloadJob
	Assets       map[string]api.Asset
	Versions     map[string]api.AssetVersion
	Reps         map[string][]api.AssetRepresentation
	Folders      map[string]api.AssetFolder
	States       map[string]State
	AssetRefs    map[string]fakeAssetRef
	Sealed       map[string]string
	// ResourceScopes maps one resource id to the set of opaque scope kinds
	// ("scope:<type>:<id>") bound to it. Scope bindings are ownership index rows,
	// not content references: they never appear in AssetRefs and never block a
	// delete/trash arbitration.
	ResourceScopes map[string]map[string]bool

	// Failure injection and local-disk simulation for the negative cases.
	DeleteErr      error
	PutErr         error
	VerifyErr      error
	VerifyMismatch bool
	RefSet         map[string]bool
	RefErr         error
	DiskFree       int64
	LocalFiles     map[string][]byte
	NowTime        time.Time
	StorageSet     [2]SettingLevel
	seq            int

	// AuditEntries are the governance entries appended so far; FailAudit makes
	// the next AppendTx fail (and therefore the caller's row write roll back).
	AuditEntries []auditmodel.Entry
	FailAudit    error
}

// fakeTx is the non-nil transaction token the fake hands its audit callback.
type fakeTx struct{}

func (fakeTx) Exec(context.Context, string, ...any) (int64, error) { return 0, nil }
func (fakeTx) Query(context.Context, string, ...any) (tx.Rows, error) {
	return nil, errors.New("assets fake: no query expected")
}

// AppendTx implements the audit sink: it records the entry, or fails when
// FailAudit is set, which makes DeleteResourceRowThen roll its delete back.
func (f *Fake) AppendTx(_ context.Context, txn tx.Tx, entry auditmodel.Entry) error {
	if txn == nil {
		return errors.New("assets fake: AppendTx requires an open transaction")
	}
	f.auditMu.Lock()
	defer f.auditMu.Unlock()
	if f.FailAudit != nil {
		err := f.FailAudit
		f.FailAudit = nil
		return err
	}
	f.AuditEntries = append(f.AuditEntries, entry)
	return nil
}

// Audits returns a copy of the recorded audit entries.
func (f *Fake) Audits() []auditmodel.Entry {
	f.auditMu.Lock()
	defer f.auditMu.Unlock()
	out := make([]auditmodel.Entry, len(f.AuditEntries))
	copy(out, f.AuditEntries)
	return out
}

// NewFake returns an empty fake plus the api.Deps wired to it.
func NewFake() (*Fake, api.Deps) {
	f := &Fake{
		Objects:        map[string][]byte{},
		KV:             map[string]int64{},
		Resources:      map[string]api.Resource{},
		Sessions:       map[string]api.ChunkState{},
		DeletionJobs:   map[string]api.DeletionJob{},
		OffloadJobs:    map[string]api.OffloadJob{},
		Assets:         map[string]api.Asset{},
		Versions:       map[string]api.AssetVersion{},
		Reps:           map[string][]api.AssetRepresentation{},
		Folders:        map[string]api.AssetFolder{},
		States:         map[string]State{},
		AssetRefs:      map[string]fakeAssetRef{},
		Sealed:         map[string]string{},
		ResourceScopes: map[string]map[string]bool{},
		RefSet:         map[string]bool{},
		LocalFiles:     map[string][]byte{},
		NowTime:        time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC),
		DiskFree:       100 << 30,
		StorageSet: [2]SettingLevel{
			{Bucket: "assets", Endpoint: "https://oss.example.com", CDN: "https://cdn.example.com", OK: true},
			{Bucket: "assets", Endpoint: "https://oss.example.com", CDN: "https://cdn.example.com", OK: true},
		},
	}
	deps := api.Deps{
		Objects:      fakeObjects{f: f},
		KV:           f,
		Reservations: f,
		Store:        f,
		Refs:         f,
		Clock:        f,
		IDGen:        f,
		Local:        localPort{f: f},
		StorageSetting: func(_ context.Context, _ string) (string, string, string, bool, error) {
			level := f.StorageSet[0]
			return level.Bucket, level.Endpoint, level.CDN, level.OK, level.Err
		},
		SystemStorageSetting: func(_ context.Context) (string, string, string, bool, error) {
			level := f.StorageSet[1]
			return level.Bucket, level.Endpoint, level.CDN, level.OK, level.Err
		},
		SealKey: sealKey(),
		Audit:   f,
	}
	return f, deps
}

// fakeObjects adapts Fake to api.Objects. Fake keeps its local-disk read
// (api.Local.Read) on LocalFiles; the object-storage read is a distinct port
// over the Objects map, so the adapter separates the two read paths just like a
// real object store does.
type fakeObjects struct{ f *Fake }

func (o fakeObjects) Put(_ context.Context, key string, data []byte) error {
	o.f.mu.Lock()
	defer o.f.mu.Unlock()
	if o.f.PutErr != nil {
		return o.f.PutErr
	}
	o.f.Objects[key] = append([]byte(nil), data...)
	return nil
}

// Read returns the whole object stored under key in the object-store map.
func (o fakeObjects) Read(_ context.Context, key string) ([]byte, error) {
	o.f.mu.Lock()
	defer o.f.mu.Unlock()
	data, ok := o.f.Objects[key]
	if !ok {
		return nil, api.ErrNotFound
	}
	return append([]byte(nil), data...), nil
}

func (o fakeObjects) Delete(_ context.Context, key string) error {
	o.f.mu.Lock()
	defer o.f.mu.Unlock()
	if o.f.DeleteErr != nil {
		return o.f.DeleteErr
	}
	delete(o.f.Objects, key)
	return nil
}

func (o fakeObjects) Join(_ context.Context, destKey string, partKeys []string) error {
	o.f.mu.Lock()
	defer o.f.mu.Unlock()
	var joined []byte
	for _, part := range partKeys {
		joined = append(joined, o.f.Objects[part]...)
	}
	o.f.Objects[destKey] = joined
	return nil
}

// ReadHead returns at most limit leading bytes of the object in the object-store
// map: the bounded read the probe backfill performs instead of loading a whole
// video into memory.
func (o fakeObjects) ReadHead(_ context.Context, key string, limit int64) ([]byte, error) {
	o.f.mu.Lock()
	defer o.f.mu.Unlock()
	if limit <= 0 {
		return nil, api.ErrInvalidInput
	}
	data, ok := o.f.Objects[key]
	if !ok {
		return nil, api.ErrNotFound
	}
	if int64(len(data)) > limit {
		data = data[:limit]
	}
	return append([]byte(nil), data...), nil
}

// Verify runs one write → read-back → delete cycle over the sample and reports
// the digest, mirroring the real drivers' round-trip self-check.
func (o fakeObjects) Verify(ctx context.Context, key string, sample []byte) (bool, string, int64, error) {
	digest := sha256.Sum256(sample)
	hexDigest := hex.EncodeToString(digest[:])
	size := int64(len(sample))
	if o.f.VerifyErr != nil {
		return false, "", 0, o.f.VerifyErr
	}
	if o.f.VerifyMismatch {
		return false, hexDigest, size, nil
	}
	if err := o.Put(ctx, key, sample); err != nil {
		return false, hexDigest, size, err
	}
	readBack, err := o.Read(ctx, key)
	if err != nil {
		_ = o.Delete(ctx, key)
		return false, hexDigest, size, err
	}
	ok := bytes.Equal(readBack, sample)
	_ = o.Delete(ctx, key)
	return ok, hexDigest, size, nil
}

// sealKey is a deterministic 32-byte test key.
func sealKey() []byte {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	return key
}

func key(userID, uploadKey string) string { return userID + "|" + uploadKey }

func duplicate() error { return errors.New("duplicate key") }

// --------------------------------------------------------------------- api.KV

// Incr atomically adds to a shared counter.
func (f *Fake) Incr(_ context.Context, key string, delta int64, _ time.Duration) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.KV[key] += delta
	return f.KV[key], nil
}

// Get reads a shared counter.
func (f *Fake) Get(_ context.Context, key string) (int64, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.KV[key]
	return v, ok, nil
}

// Del invalidates shared counters.
func (f *Fake) Del(_ context.Context, keys ...string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, k := range keys {
		delete(f.KV, k)
	}
	return nil
}

// ------------------------------------------------------------- api.Reservations

// Insert records one reservation.
func (f *Fake) Insert(_ context.Context, r api.Reservation) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Reservations = append(f.Reservations, r)
	return nil
}

// Usage sums the live reservations of a user.
func (f *Fake) Usage(_ context.Context, userID, day string, now time.Time) (int64, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var capacity, daily int64
	for _, r := range f.Reservations {
		if r.UserID != userID || !r.ExpiresAt.After(now) {
			continue
		}
		capacity += r.Size
		if r.Day == day {
			daily += r.Size
		}
	}
	return capacity, daily, nil
}

// State reads the storage state of a user.
func (f *Fake) State(_ context.Context, userID string) (int64, int64, time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	state := f.States[userID]
	return state.Used, state.Granted, state.OverSince, nil
}

// Reservation reads the reservation of one upload identity.
func (f *Fake) Reservation(_ context.Context, userID, uploadKey string) (api.Reservation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.Reservations {
		if r.UserID == userID && r.UploadKey == uploadKey {
			return r, nil
		}
	}
	return api.Reservation{}, api.ErrNotFound
}

// Release removes the reservation of one upload identity and returns it.
func (f *Fake) Release(_ context.Context, userID, uploadKey string, _ time.Time) (api.Reservation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, r := range f.Reservations {
		if r.UserID == userID && r.UploadKey == uploadKey {
			f.Reservations = append(f.Reservations[:i], f.Reservations[i+1:]...)
			return r, nil
		}
	}
	return api.Reservation{}, api.ErrNotFound
}

// Grant upserts the user's storage grant and reconciles the grace clock.
func (f *Fake) Grant(_ context.Context, userID string, grantedBytes int64, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	state := f.States[userID]
	state.Granted = grantedBytes
	reconcileOverLimit(&state, now)
	f.States[userID] = state
	return nil
}

// ------------------------------------------------------------------ api.Store

// InsertResource appends one resource row.
func (f *Fake) InsertResource(_ context.Context, r api.Resource) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.Resources[key(r.UserID, r.UploadKey)]; exists {
		return duplicate()
	}
	f.Resources[key(r.UserID, r.UploadKey)] = r
	return nil
}

// Resource reads one resource of a user.
func (f *Fake) Resource(_ context.Context, userID, resourceID string) (api.Resource, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.Resources {
		if r.ID == resourceID && r.UserID == userID {
			return f.enrichResource(r), nil
		}
	}
	return api.Resource{}, api.ErrNotFound
}

// ResourceByUploadKey reads the resource of an upload identity.
func (f *Fake) ResourceByUploadKey(_ context.Context, userID, uploadKey string) (api.Resource, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.Resources[key(userID, uploadKey)]
	if !ok {
		return api.Resource{}, api.ErrNotFound
	}
	return f.enrichResource(r), nil
}

// ResourceByID reads one resource by its own identity, with no owner filter.
func (f *Fake) ResourceByID(_ context.Context, resourceID string) (api.Resource, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.Resources {
		if r.ID == resourceID {
			return f.enrichResource(r), nil
		}
	}
	return api.Resource{}, api.ErrNotFound
}

// enrichResource overlays the derived trash/deletion state the real store
// reads from delete_sealed_at and the deletion outbox. The caller holds f.mu.
func (f *Fake) enrichResource(r api.Resource) api.Resource {
	if sealed := f.Sealed[r.ID]; sealed != "" {
		if ts, err := time.Parse(time.RFC3339Nano, sealed); err == nil {
			r.TrashedAt = ts
		}
	}
	for _, job := range f.DeletionJobs {
		if job.ResourceID != r.ID {
			continue
		}
		switch job.Status {
		case "pending", "failed":
			r.DeletionPending = true
		}
		if job.Status == "failed" {
			r.DeletionError = job.LastError
		}
	}
	return r
}

// DeleteResourceRow removes one resource row and reclaims its bytes, clearing
// the over-limit clock when the account is back within its effective grant. A
// missing row is a no-op (the store contract makes delete idempotent).
func (f *Fake) DeleteResourceRow(_ context.Context, resourceID string) error {
	return f.DeleteResourceRowThen(context.Background(), resourceID, nil)
}

// DeleteResourceRowThen removes one resource row, reclaims its bytes and runs
// the governance callback last in the same (in-memory) transaction. A missing
// row is a no-op that never calls the callback; a callback error restores the
// row and its usage.
func (f *Fake) DeleteResourceRowThen(_ context.Context, resourceID string, then func(tx.Tx) error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, r := range f.Resources {
		if r.ID != resourceID {
			continue
		}
		state := f.States[r.UserID]
		if then != nil {
			if err := then(fakeTx{}); err != nil {
				return err
			}
		}
		delete(f.Resources, k)
		delete(f.ResourceScopes, resourceID)
		state.Used -= r.StoredBytes
		if state.Used < 0 {
			state.Used = 0
		}
		reconcileOverLimit(&state, f.NowTime)
		f.States[r.UserID] = state
		return nil
	}
	return nil
}

// CommitUsage moves the used counter and starts the grace clock.
func (f *Fake) CommitUsage(_ context.Context, userID string, size int64, now time.Time) (time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	state := f.States[userID]
	state.Used += size
	if state.Used > effectiveGrant(state.Granted) && state.OverSince.IsZero() {
		state.OverSince = now
	}
	f.States[userID] = state
	return state.OverSince, nil
}

// effectiveGrant mirrors quota/internal.EffectiveGrant: a zero/missing grant
// selects the finite default base grant, never unlimited capacity.
func effectiveGrant(granted int64) int64 {
	if granted > 0 {
		return granted
	}
	return api.DefaultStorageGrantBytes
}

// reconcileOverLimit clears or starts the grace clock for one state after the
// used bytes or the grant changed.
func reconcileOverLimit(state *State, now time.Time) {
	if state.Used <= effectiveGrant(state.Granted) {
		state.OverSince = time.Time{}
		return
	}
	if state.OverSince.IsZero() {
		state.OverSince = now
	}
}

// CommitResource is the atomic registration commit of the fake: resource row,
// used counter, grace clock and reservation consumption together.
func (f *Fake) CommitResource(_ context.Context, r api.Resource, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.Resources[key(r.UserID, r.UploadKey)]; exists {
		return duplicate()
	}
	f.Resources[key(r.UserID, r.UploadKey)] = r
	state := f.States[r.UserID]
	state.Used += r.StoredBytes
	reconcileOverLimit(&state, now)
	f.States[r.UserID] = state
	if r.UploadKey != "" {
		kept := f.Reservations[:0]
		for _, res := range f.Reservations {
			if res.UserID == r.UserID && res.UploadKey == r.UploadKey {
				continue
			}
			kept = append(kept, res)
		}
		f.Reservations = kept
	}
	return nil
}

// Session reads one chunk session.
func (f *Fake) Session(_ context.Context, userID, uploadKey string) (api.ChunkState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.Sessions[key(userID, uploadKey)]
	if !ok {
		return api.ChunkState{}, api.ErrNotFound
	}
	return s, nil
}

// InsertSession appends one chunk session.
func (f *Fake) InsertSession(_ context.Context, s api.ChunkState) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.Sessions[key(s.UserID, s.UploadKey)]; exists {
		return duplicate()
	}
	f.Sessions[key(s.UserID, s.UploadKey)] = s
	return nil
}

// UpdateSessionParts rewrites the parts (with their per-part sizes) of a session.
func (f *Fake) UpdateSessionParts(_ context.Context, sessionID string, parts []int32, partSizes map[int32]int64, receivedBytes int64, status string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, s := range f.Sessions {
		if s.SessionID != sessionID {
			continue
		}
		s.Parts = append([]int32{}, parts...)
		s.PartSizes = cloneSizes(partSizes)
		s.ReceivedBytes = receivedBytes
		s.Status = status
		f.Sessions[k] = s
		return nil
	}
	return api.ErrNotFound
}

func cloneSizes(sizes map[int32]int64) map[int32]int64 {
	if sizes == nil {
		return nil
	}
	out := make(map[int32]int64, len(sizes))
	for index, size := range sizes {
		out[index] = size
	}
	return out
}

// ActiveSessionCount counts the live sessions of a user.
func (f *Fake) ActiveSessionCount(_ context.Context, userID string, now time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	count := 0
	for _, s := range f.Sessions {
		if s.UserID == userID && s.Status == "open" && s.ExpiresAt.After(now) {
			count++
		}
	}
	return count, nil
}

// DeleteSession removes one chunk session row.
func (f *Fake) DeleteSession(_ context.Context, sessionID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, s := range f.Sessions {
		if s.SessionID == sessionID {
			delete(f.Sessions, k)
			return nil
		}
	}
	return nil
}

// FailDeletionJob upserts a failed deletion job.
func (f *Fake) FailDeletionJob(_ context.Context, job api.DeletionJob) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.DeletionJobs[job.ResourceID] = job
	return nil
}

// DoneDeletionJob marks the deletion job of a resource done.
func (f *Fake) DoneDeletionJob(_ context.Context, resourceID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	job := f.DeletionJobs[resourceID]
	job.ResourceID = resourceID
	job.Status = "done"
	f.DeletionJobs[resourceID] = job
	return nil
}

// ClaimDeletionJobs leases due deletion jobs to one owner.
func (f *Fake) ClaimDeletionJobs(_ context.Context, owner string, now time.Time, limit int, lease time.Duration) ([]api.DeletionJob, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []api.DeletionJob
	for k, job := range f.DeletionJobs {
		if len(out) >= limit {
			break
		}
		if job.Status != "pending" && job.Status != "failed" {
			continue
		}
		if job.NextAttemptAt.After(now) {
			continue
		}
		if job.LeaseOwner != "" && job.LeaseExpiresAt.After(now) {
			continue
		}
		job.LeaseOwner = owner
		job.LeaseExpiresAt = now.Add(lease)
		f.DeletionJobs[k] = job
		out = append(out, job)
	}
	return out, nil
}

// EnqueueOffloadJob upserts the one offload job of a resource (a new local
// fallback for the same copy replaces the previous record).
func (f *Fake) EnqueueOffloadJob(_ context.Context, job api.OffloadJob) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, existing := range f.OffloadJobs {
		if existing.ResourceID == job.ResourceID {
			delete(f.OffloadJobs, id)
		}
	}
	f.OffloadJobs[job.ID] = job
	return nil
}

// ClaimOffloadJobs leases due offload jobs to one owner.
func (f *Fake) ClaimOffloadJobs(_ context.Context, owner string, now time.Time, limit int, lease time.Duration) ([]api.OffloadJob, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []api.OffloadJob
	for k, job := range f.OffloadJobs {
		if len(out) >= limit {
			break
		}
		if job.NextAttemptAt.After(now) {
			continue
		}
		if job.LeaseOwner != "" && job.LeaseExpiresAt.After(now) {
			continue
		}
		job.LeaseOwner = owner
		job.LeaseExpiresAt = now.Add(lease)
		f.OffloadJobs[k] = job
		out = append(out, job)
	}
	return out, nil
}

// FinishOffloadJob closes one offload job.
func (f *Fake) FinishOffloadJob(_ context.Context, id, status, lastError string, attempts int, next time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	job, ok := f.OffloadJobs[id]
	if !ok {
		return api.ErrNotFound
	}
	job.Status = status
	job.LastError = lastError
	job.Attempts = attempts
	job.NextAttemptAt = next
	job.LeaseOwner = ""
	f.OffloadJobs[id] = job
	return nil
}

// InsertAsset appends one asset row.
func (f *Fake) InsertAsset(_ context.Context, a api.Asset) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Assets[a.ID] = a
	return nil
}

// InsertAssetFolder appends one asset folder row.
func (f *Fake) InsertAssetFolder(_ context.Context, folder api.AssetFolder) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Folders[folder.ID] = folder
	return nil
}

// Asset reads one asset row.
func (f *Fake) Asset(_ context.Context, assetID string) (api.Asset, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a, ok := f.Assets[assetID]
	if !ok {
		return api.Asset{}, api.ErrNotFound
	}
	return a, nil
}

// AssetVersion reads one version of an asset.
func (f *Fake) AssetVersion(_ context.Context, assetID string, version int32) (api.AssetVersion, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, v := range f.Versions {
		if v.AssetID == assetID && v.Version == version {
			return v, nil
		}
	}
	return api.AssetVersion{}, api.ErrNotFound
}

// AssetVersionByID reads one version by its own identity.
func (f *Fake) AssetVersionByID(_ context.Context, versionID string) (api.AssetVersion, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	version, ok := f.Versions[versionID]
	if !ok {
		return api.AssetVersion{}, api.ErrNotFound
	}
	return version, nil
}

// AssetVersionByResource reads the earliest owner-scoped version linked to a
// resource. A foreign asset owner is indistinguishable from no link.
func (f *Fake) AssetVersionByResource(_ context.Context, ownerUserID, resourceID string) (api.AssetVersion, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var best *api.AssetVersion
	for _, version := range f.Versions {
		if version.ResourceID != resourceID {
			continue
		}
		asset, ok := f.Assets[version.AssetID]
		if !ok || asset.OwnerUserID != ownerUserID {
			continue
		}
		candidate := version
		if best == nil || candidate.CreatedAt.Before(best.CreatedAt) ||
			(candidate.CreatedAt.Equal(best.CreatedAt) && candidate.ID < best.ID) {
			best = &candidate
		}
	}
	if best == nil {
		return api.AssetVersion{}, api.ErrNotFound
	}
	return *best, nil
}

// NextAssetVersion returns the current maximum version number of an asset.
func (f *Fake) NextAssetVersion(_ context.Context, assetID string) (int32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var max int32
	for _, version := range f.Versions {
		if version.AssetID == assetID && version.Version > max {
			max = version.Version
		}
	}
	return max, nil
}

// InsertAssetVersion appends one version row, enforcing the unique identity and
// the unique (asset_id, version) pair.
func (f *Fake) InsertAssetVersion(_ context.Context, version api.AssetVersion) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.Versions[version.ID]; exists {
		return duplicate()
	}
	for _, existing := range f.Versions {
		if existing.AssetID == version.AssetID && existing.Version == version.Version {
			return duplicate()
		}
	}
	f.Versions[version.ID] = version
	return nil
}

// Representations lists the derivatives of a version.
func (f *Fake) Representations(_ context.Context, versionID string) ([]api.AssetRepresentation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Reps[versionID], nil
}

// InsertAssetRepresentation appends one representation of a version.
func (f *Fake) InsertAssetRepresentation(_ context.Context, rep api.AssetRepresentation) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Reps[rep.AssetVersionID] = append(f.Reps[rep.AssetVersionID], rep)
	return nil
}

// AssetFolder reads one folder row.
func (f *Fake) AssetFolder(_ context.Context, folderID string) (api.AssetFolder, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	folder, ok := f.Folders[folderID]
	if !ok {
		return api.AssetFolder{}, api.ErrNotFound
	}
	return folder, nil
}

// UpdateResourceProbe writes one probe verdict back to a resource row.
func (f *Fake) UpdateResourceProbe(_ context.Context, r api.Resource) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, existing := range f.Resources {
		if existing.ID != r.ID {
			continue
		}
		existing.Container = r.Container
		existing.VideoCodec = r.VideoCodec
		existing.AudioCodec = r.AudioCodec
		existing.Width = r.Width
		existing.Height = r.Height
		existing.DurationMillis = r.DurationMillis
		existing.FastStart = r.FastStart
		existing.NeedsTranscode = r.NeedsTranscode
		existing.ProbedAt = r.ProbedAt
		existing.ProbeError = r.ProbeError
		f.Resources[k] = existing
		return nil
	}
	return api.ErrNotFound
}

// ListProbeCandidates returns the next batch of unprobed video/image resources
// ordered by id.
func (f *Fake) ListProbeCandidates(_ context.Context, afterID string, limit int) ([]api.Resource, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var rows []api.Resource
	for _, r := range f.Resources {
		if (r.Kind != "video" && r.Kind != "image") || r.ObjectKey == "" || !r.ProbedAt.IsZero() || r.ID <= afterID {
			continue
		}
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	if limit >= 0 && len(rows) > limit {
		rows = rows[:limit]
	}
	return rows, nil
}

// SwitchResourceToObjectStorage switches a local resource that still points at
// expectedObjectKey to object storage.
func (f *Fake) SwitchResourceToObjectStorage(_ context.Context, userID, resourceID, expectedObjectKey string, _ time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, r := range f.Resources {
		if r.ID != resourceID || r.UserID != userID {
			continue
		}
		location := r.StorageLocation
		if location == "" {
			location = "local"
		}
		if location != "local" || r.ObjectKey != expectedObjectKey {
			return false, nil
		}
		r.StorageLocation = "object_storage"
		r.PlaybackStatus = "none"
		r.PlaybackObjectKey = ""
		f.Resources[k] = r
		return true, nil
	}
	return false, nil
}

// LocalOffloadBytes sums the outbox rows that still own a local copy on disk.
func (f *Fake) LocalOffloadBytes(_ context.Context) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var total int64
	for _, job := range f.OffloadJobs {
		switch job.Status {
		case "pending", "failed", "done":
			total += job.Size
		}
	}
	return total, nil
}

// ListResourcesAdmin mirrors the store filter, state/scope constraints, sort
// whitelist and page in memory.
func (f *Fake) ListResourcesAdmin(_ context.Context, filter api.AdminResourceFilter) (api.AdminResourcePage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch filter.State {
	case "", api.ResourceStateActive, api.ResourceStateTrashed:
	default:
		return api.AdminResourcePage{}, fmt.Errorf("%w: unknown resource state %q", api.ErrInvalidInput, filter.State)
	}
	switch filter.Sort {
	case "", api.SortCreatedAtDesc, api.SortCreatedAtAsc, api.SortStoredBytesDesc, api.SortStoredBytesAsc:
	default:
		return api.AdminResourcePage{}, fmt.Errorf("%w: unknown resource sort %q", api.ErrInvalidInput, filter.Sort)
	}
	scopeKinds := make([]string, 0, len(filter.Scopes))
	for _, scope := range filter.Scopes {
		scope.Type, scope.ID = strings.TrimSpace(scope.Type), strings.TrimSpace(scope.ID)
		if scope.Type == "" || scope.ID == "" {
			return api.AdminResourcePage{}, fmt.Errorf("%w: scope_type and scope_id are required", api.ErrInvalidInput)
		}
		scopeKinds = append(scopeKinds, "scope:"+scope.Type+":"+scope.ID)
	}
	page, pageSize := filter.Page, filter.PageSize
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	matched := make([]api.Resource, 0, len(f.Resources))
	for _, r := range f.Resources {
		r = f.enrichResource(r)
		if filter.UserID != "" && r.UserID != filter.UserID {
			continue
		}
		if filter.Kind != "" && r.Kind != filter.Kind {
			continue
		}
		if filter.Location != "" && r.StorageLocation != filter.Location {
			continue
		}
		if filter.Keyword != "" && !strings.Contains(r.ID, filter.Keyword) && !strings.Contains(r.ObjectKey, filter.Keyword) {
			continue
		}
		switch filter.State {
		case api.ResourceStateActive:
			if !r.TrashedAt.IsZero() {
				continue
			}
		case api.ResourceStateTrashed:
			if r.TrashedAt.IsZero() {
				continue
			}
		}
		scopeOK := true
		for _, kind := range scopeKinds {
			if !f.ResourceScopes[r.ID][kind] {
				scopeOK = false
				break
			}
		}
		if !scopeOK {
			continue
		}
		matched = append(matched, r)
	}
	sort.Slice(matched, func(i, j int) bool {
		switch filter.Sort {
		case api.SortCreatedAtAsc:
			if !matched[i].CreatedAt.Equal(matched[j].CreatedAt) {
				return matched[i].CreatedAt.Before(matched[j].CreatedAt)
			}
			return matched[i].ID < matched[j].ID
		case api.SortStoredBytesDesc:
			if matched[i].StoredBytes != matched[j].StoredBytes {
				return matched[i].StoredBytes > matched[j].StoredBytes
			}
			return matched[i].ID > matched[j].ID
		case api.SortStoredBytesAsc:
			if matched[i].StoredBytes != matched[j].StoredBytes {
				return matched[i].StoredBytes < matched[j].StoredBytes
			}
			return matched[i].ID < matched[j].ID
		default:
			if !matched[i].CreatedAt.Equal(matched[j].CreatedAt) {
				return matched[i].CreatedAt.After(matched[j].CreatedAt)
			}
			return matched[i].ID > matched[j].ID
		}
	})
	total := int64(len(matched))
	start := (page - 1) * pageSize
	end := start + pageSize
	if start > len(matched) {
		start = len(matched)
	}
	if end > len(matched) {
		end = len(matched)
	}
	items := make([]api.Resource, 0, end-start)
	items = append(items, matched[start:end]...)
	return api.AdminResourcePage{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

// ListAssetFolders mirrors the store's owner-scoped folder page in memory.
func (f *Fake) ListAssetFolders(_ context.Context, filter api.AssetFolderFilter) (api.AssetFolderPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	owner := strings.TrimSpace(filter.OwnerUserID)
	if owner == "" {
		return api.AssetFolderPage{}, fmt.Errorf("%w: owner_user_id is required", api.ErrInvalidInput)
	}
	switch filter.Sort {
	case "", api.SortCreatedAtDesc, api.SortCreatedAtAsc, api.SortNameAsc, api.SortNameDesc:
	default:
		return api.AssetFolderPage{}, fmt.Errorf("%w: unknown folder sort %q", api.ErrInvalidInput, filter.Sort)
	}
	page, pageSize := filter.Page, filter.PageSize
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	parent := strings.TrimSpace(filter.ParentID)
	keyword := strings.TrimSpace(filter.Keyword)
	matched := make([]api.AssetFolder, 0, len(f.Folders))
	for _, folder := range f.Folders {
		if folder.OwnerUserID != owner {
			continue
		}
		if parent != "" && folder.ParentID != parent {
			continue
		}
		if parent == "" && filter.RootOnly && folder.ParentID != "" {
			continue
		}
		if keyword != "" && !strings.Contains(folder.Name, keyword) {
			continue
		}
		matched = append(matched, folder)
	}
	sort.Slice(matched, func(i, j int) bool {
		switch filter.Sort {
		case api.SortCreatedAtAsc:
			if !matched[i].CreatedAt.Equal(matched[j].CreatedAt) {
				return matched[i].CreatedAt.Before(matched[j].CreatedAt)
			}
			return matched[i].ID < matched[j].ID
		case api.SortNameAsc:
			if matched[i].Name != matched[j].Name {
				return matched[i].Name < matched[j].Name
			}
			return matched[i].ID < matched[j].ID
		case api.SortNameDesc:
			if matched[i].Name != matched[j].Name {
				return matched[i].Name > matched[j].Name
			}
			return matched[i].ID > matched[j].ID
		default:
			if !matched[i].CreatedAt.Equal(matched[j].CreatedAt) {
				return matched[i].CreatedAt.After(matched[j].CreatedAt)
			}
			return matched[i].ID > matched[j].ID
		}
	})
	total := int64(len(matched))
	start := (page - 1) * pageSize
	end := start + pageSize
	if start > len(matched) {
		start = len(matched)
	}
	if end > len(matched) {
		end = len(matched)
	}
	items := make([]api.AssetFolder, 0, end-start)
	items = append(items, matched[start:end]...)
	return api.AssetFolderPage{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

// RestoreResource mirrors the store's unseal transaction: missing/foreign is
// ErrNotFound, a failed/pending deletion job is ErrDeletionPending and an
// already active row is an idempotent no-op.
func (f *Fake) RestoreResource(_ context.Context, ownerUserID, resourceID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	owned := false
	for _, r := range f.Resources {
		if r.ID == resourceID && r.UserID == ownerUserID {
			owned = true
			break
		}
	}
	if !owned {
		return api.ErrNotFound
	}
	for _, job := range f.DeletionJobs {
		if job.ResourceID == resourceID && (job.Status == "pending" || job.Status == "failed") {
			return api.ErrDeletionPending
		}
	}
	if f.Sealed[resourceID] == "" {
		return nil
	}
	delete(f.Sealed, resourceID)
	return nil
}

// BindResourceScope records one scope binding on an owned, unsealed resource.
func (f *Fake) BindResourceScope(_ context.Context, ownerUserID, resourceID, scopeType, scopeID string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	owned := false
	for _, r := range f.Resources {
		if r.ID == resourceID && r.UserID == ownerUserID {
			owned = true
			break
		}
	}
	if !owned {
		return api.ErrNotFound
	}
	if f.Sealed[resourceID] != "" {
		return fmt.Errorf("%w: resource %s is trashed or sealed for deletion", api.ErrReferenced, resourceID)
	}
	kind := "scope:" + scopeType + ":" + scopeID
	if f.ResourceScopes[resourceID] == nil {
		f.ResourceScopes[resourceID] = map[string]bool{}
	}
	f.ResourceScopes[resourceID][kind] = true
	return nil
}

// UnbindResourceScope removes one scope binding of an owned resource.
func (f *Fake) UnbindResourceScope(_ context.Context, ownerUserID, resourceID, scopeType, scopeID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	owned := false
	for _, r := range f.Resources {
		if r.ID == resourceID && r.UserID == ownerUserID {
			owned = true
			break
		}
	}
	if !owned {
		return api.ErrNotFound
	}
	delete(f.ResourceScopes[resourceID], "scope:"+scopeType+":"+scopeID)
	return nil
}

// AdminStorageStats mirrors the store aggregation in memory.
func (f *Fake) AdminStorageStats(_ context.Context) (api.AdminStorageStats, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	stats := api.AdminStorageStats{
		ByKind:     []api.AdminResourceStat{},
		ByLocation: []api.AdminResourceStat{},
	}
	kindIdx := map[string]int{}
	locationIdx := map[string]int{}
	for _, r := range f.Resources {
		stats.TotalResources++
		stats.TotalStoredBytes += r.StoredBytes
		k := r.Kind
		i, ok := kindIdx[k]
		if !ok {
			stats.ByKind = append(stats.ByKind, api.AdminResourceStat{Key: k})
			i = len(stats.ByKind) - 1
			kindIdx[k] = i
		}
		stats.ByKind[i].Resources++
		stats.ByKind[i].StoredBytes += r.StoredBytes
		loc := r.StorageLocation
		j, ok := locationIdx[loc]
		if !ok {
			stats.ByLocation = append(stats.ByLocation, api.AdminResourceStat{Key: loc})
			j = len(stats.ByLocation) - 1
			locationIdx[loc] = j
		}
		stats.ByLocation[j].Resources++
		stats.ByLocation[j].StoredBytes += r.StoredBytes
	}
	for _, job := range f.OffloadJobs {
		if job.Status == "pending" || job.Status == "failed" {
			stats.PendingOffload++
		}
	}
	for _, job := range f.DeletionJobs {
		if job.Status == "failed" {
			stats.FailedDeletion++
		}
	}
	return stats, nil
}

// CatalogReferenced reports whether an asset version or representation still
// points at the resource.
func (f *Fake) CatalogReferenced(_ context.Context, resourceID string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, version := range f.Versions {
		if version.ResourceID == resourceID {
			return true, nil
		}
	}
	for _, reps := range f.Reps {
		for _, rep := range reps {
			if rep.ResourceID == resourceID {
				return true, nil
			}
		}
	}
	for _, ref := range f.AssetRefs {
		if ref.ResourceID == resourceID {
			return true, nil
		}
	}
	return false, nil
}

type fakeAssetRef struct {
	OwnerUserID, RefID, ResourceID, Kind, AssetID, VersionID string
}

func fakeRefKey(ownerUserID, refID string) string { return ownerUserID + "\x00" + refID }

// AcquireAssetReference records one durable reference ledger row in the fake.
func (f *Fake) AcquireAssetReference(_ context.Context, ownerUserID, refID, resourceID, kind, assetID, versionID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	owned := false
	for _, r := range f.Resources {
		if r.ID == resourceID && r.UserID == ownerUserID {
			owned = true
			break
		}
	}
	if !owned {
		return api.ErrNotFound
	}
	if f.Sealed[resourceID] != "" {
		return fmt.Errorf("%w: resource is sealed for deletion", api.ErrReferenced)
	}
	key := fakeRefKey(ownerUserID, refID)
	if existing, ok := f.AssetRefs[key]; ok {
		if existing.ResourceID == resourceID && existing.Kind == kind && existing.AssetID == assetID && existing.VersionID == versionID {
			return nil
		}
		return fmt.Errorf("%w: asset reference %q already points at another target", api.ErrInvalidInput, refID)
	}
	f.AssetRefs[key] = fakeAssetRef{OwnerUserID: ownerUserID, RefID: refID, ResourceID: resourceID,
		Kind: kind, AssetID: assetID, VersionID: versionID}
	return nil
}

// ReleaseAssetReference removes exactly one ledger row.
func (f *Fake) ReleaseAssetReference(_ context.Context, ownerUserID, refID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.AssetRefs, fakeRefKey(ownerUserID, refID))
	return nil
}

// SealResourceForDelete claims a resource for delete in the fake: a live
// ledger or catalog binding answers referenced, otherwise the row is sealed.
func (f *Fake) SealResourceForDelete(_ context.Context, userID, resourceID string, now time.Time) (bool, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	owned := false
	for _, r := range f.Resources {
		if r.ID == resourceID && r.UserID == userID {
			owned = true
			break
		}
	}
	if !owned {
		return false, false, nil
	}
	if f.Sealed[resourceID] != "" {
		return true, false, nil
	}
	for _, ref := range f.AssetRefs {
		if ref.ResourceID == resourceID {
			return false, true, nil
		}
	}
	for _, version := range f.Versions {
		if version.ResourceID == resourceID {
			return false, true, nil
		}
	}
	for _, reps := range f.Reps {
		for _, rep := range reps {
			if rep.ResourceID == resourceID {
				return false, true, nil
			}
		}
	}
	f.Sealed[resourceID] = now.UTC().Format(time.RFC3339Nano)
	return true, false, nil
}

// ------------------------------------------------------------ api.RefChecker

// Referenced reports whether a resource is still referenced elsewhere.
func (f *Fake) Referenced(_ context.Context, resourceID string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.RefErr != nil {
		return false, f.RefErr
	}
	return f.RefSet[resourceID], nil
}

// ------------------------------------------------------------------ api.Clock

// Now is the injected clock.
func (f *Fake) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.NowTime
}

// ------------------------------------------------------------------ api.IDGen

// NewID mints a deterministic identity.
func (f *Fake) NewID() (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq++
	return "id-" + itoa(f.seq), nil
}

// localPort is the in-memory api.Local adapter: it keeps the staging-disk
// copies in Fake.LocalFiles, separate from the final-object store.
type localPort struct{ f *Fake }

// FreeBytes reports the simulated free space.
func (l localPort) FreeBytes(_ context.Context, _ string) (int64, error) {
	l.f.mu.Lock()
	defer l.f.mu.Unlock()
	return l.f.DiskFree, nil
}

// Read reads one simulated local file.
func (l localPort) Read(_ context.Context, path string) ([]byte, error) {
	l.f.mu.Lock()
	defer l.f.mu.Unlock()
	data, ok := l.f.LocalFiles[path]
	if !ok {
		return nil, api.ErrNotFound
	}
	return append([]byte{}, data...), nil
}

// ReadHead returns at most limit leading bytes of one simulated local file.
func (l localPort) ReadHead(_ context.Context, path string, limit int64) ([]byte, error) {
	l.f.mu.Lock()
	defer l.f.mu.Unlock()
	if limit <= 0 {
		return nil, api.ErrInvalidInput
	}
	data, ok := l.f.LocalFiles[path]
	if !ok {
		return nil, api.ErrNotFound
	}
	if int64(len(data)) > limit {
		data = data[:limit]
	}
	return append([]byte{}, data...), nil
}

// Remove drops one simulated local file.
func (l localPort) Remove(_ context.Context, path string) error {
	l.f.mu.Lock()
	defer l.f.mu.Unlock()
	delete(l.f.LocalFiles, path)
	return nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// Run exercises every contract method with one positive and one decisive
// negative case. newDomain is the implementation under test.
func Run(t *testing.T, newDomain func(Deps) (Domain, error)) {
	t.Helper()
	ctx := context.Background()

	t.Run("reserve_upload_records_one_reservation", func(t *testing.T) {
		fake, deps := NewFake()
		fake.States["u1"] = State{Granted: 1 << 20}
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		reservation, err := domain.ReserveUpload(ctx, api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 1024, Mode: "direct"})
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if reservation.ID == "" || reservation.Size != 1024 || reservation.Day == "" {
			t.Fatalf("reservation = %+v", reservation)
		}
		if reservation.UploadKey != "k1" {
			t.Fatalf("reservation is not bound to its upload: %+v", reservation)
		}
		if len(fake.Reservations) != 1 {
			t.Fatalf("reservations = %d", len(fake.Reservations))
		}
		status, err := domain.Status(ctx, "u1")
		if err != nil {
			t.Fatalf("status: %v", err)
		}
		if status.ReservedBytes != 1024 {
			t.Fatalf("status reserved = %d", status.ReservedBytes)
		}
		// Reserving the same upload identity again is idempotent: the live row
		// is returned unchanged and nothing is charged twice.
		again, err := domain.ReserveUpload(ctx, api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 1024, Mode: "direct"})
		if err != nil || again.ID != reservation.ID || len(fake.Reservations) != 1 {
			t.Fatalf("second reserve = %+v, %v (rows=%d)", again, err, len(fake.Reservations))
		}
	})

	t.Run("reservation_is_consumed_once_on_registration_and_released_on_cancel", func(t *testing.T) {
		fake, deps := NewFake()
		fake.States["u1"] = State{Granted: 1 << 20}
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		if _, err := domain.ReserveUpload(ctx, api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 1000, Mode: "direct"}); err != nil {
			t.Fatalf("reserve: %v", err)
		}
		req := api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 1000, Mode: "direct"}
		if _, err := domain.RegisterDirect(ctx, req); err != nil {
			t.Fatalf("register: %v", err)
		}
		status, err := domain.Status(ctx, "u1")
		if err != nil {
			t.Fatalf("status: %v", err)
		}
		if status.ReservedBytes != 0 || status.UsedBytes != 1000 {
			t.Fatalf("after registration reserved/used = %d/%d, want 0/1000", status.ReservedBytes, status.UsedBytes)
		}
		// A retried registration returns the same row and charges nothing again.
		if _, err := domain.RegisterDirect(ctx, req); err != nil {
			t.Fatalf("second register: %v", err)
		}
		status, err = domain.Status(ctx, "u1")
		if err != nil || status.UsedBytes != 1000 || len(fake.Reservations) != 0 {
			t.Fatalf("after retry used=%d reservations=%d err=%v", status.UsedBytes, len(fake.Reservations), err)
		}
		// Cancel: release restores reserved but must NOT wipe the 1000 bytes that
		// were already consumed today by k1's registration.
		if _, err := domain.ReserveUpload(ctx, api.UploadRequest{UserID: "u1", UploadKey: "k2", TotalSize: 500, Mode: "chunk"}); err != nil {
			t.Fatalf("reserve k2: %v", err)
		}
		if err := domain.ReleaseUpload(ctx, "u1", "k2"); err != nil {
			t.Fatalf("release: %v", err)
		}
		status, err = domain.Status(ctx, "u1")
		if err != nil {
			t.Fatalf("status after release: %v", err)
		}
		if status.ReservedBytes != 0 || status.DailyUsedBytes != 1000 {
			t.Fatalf("after release reserved/daily = %d/%d, want 0/1000 (k1's consumed bytes stay counted)", status.ReservedBytes, status.DailyUsedBytes)
		}
	})

	t.Run("reserve_after_completion_is_idempotent", func(t *testing.T) {
		fake, deps := NewFake()
		fake.States["u1"] = State{Granted: 1 << 20}
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		req := api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 1000, Mode: "direct"}
		if _, err := domain.ReserveUpload(ctx, req); err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if _, err := domain.RegisterDirect(ctx, req); err != nil {
			t.Fatalf("register: %v", err)
		}
		again, err := domain.ReserveUpload(ctx, req)
		if err != nil {
			t.Fatalf("reserve after completion: %v", err)
		}
		if again.ID != "" || again.Size != 0 {
			t.Fatalf("a completed upload got a ghost reservation: %+v", again)
		}
		status, err := domain.Status(ctx, "u1")
		if err != nil {
			t.Fatalf("status: %v", err)
		}
		if status.ReservedBytes != 0 || status.UsedBytes != 1000 || status.DailyUsedBytes != 1000 {
			t.Fatalf("after reserve-after-complete reserved/used/daily = %d/%d/%d, want 0/1000/1000",
				status.ReservedBytes, status.UsedBytes, status.DailyUsedBytes)
		}
		if len(fake.Reservations) != 0 {
			t.Fatalf("ghost reservation rows = %d, want 0", len(fake.Reservations))
		}
	})

	t.Run("can_write_refuses_after_the_grace_window", func(t *testing.T) {
		fake, deps := NewFake()
		fake.States["u1"] = State{Used: 1000, Granted: 1000, OverSince: fake.NowTime.Add(-8 * 24 * time.Hour)}
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		if err := domain.CanWrite(ctx, "u1", 10); !errors.Is(err, api.ErrOverLimit) {
			t.Fatalf("want ErrOverLimit, got %v", err)
		}
		fake.States["u1"] = State{Used: 1000, Granted: 1000, OverSince: fake.NowTime.Add(-api.StorageOverLimitGracePeriod + time.Second)}
		if err := domain.CanWrite(ctx, "u1", 10); err != nil {
			t.Fatalf("write refused one second before the grace ended: %v", err)
		}
	})

	t.Run("chunked_upload_completes_once", func(t *testing.T) {
		fake, deps := NewFake()
		fake.States["u1"] = State{Granted: 32 << 20}
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		total := int64(8 << 20)
		state, err := domain.UploadChunk(ctx, api.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: total, Data: make([]byte, total)})
		if err != nil {
			t.Fatalf("chunk: %v", err)
		}
		if len(state.Parts) != 1 || state.SessionID == "" {
			t.Fatalf("state = %+v", state)
		}
		resource, err := domain.CompleteChunk(ctx, api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: total})
		if err != nil {
			t.Fatalf("complete: %v", err)
		}
		if resource.StoredBytes != total || resource.IngestMode != "chunk" {
			t.Fatalf("resource = %+v", resource)
		}
		if _, err := domain.CompleteChunk(ctx, api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: total}); err != nil {
			t.Fatalf("second complete: %v", err)
		}
		if len(fake.Resources) != 1 {
			t.Fatalf("resources = %d, want 1", len(fake.Resources))
		}
		status, err := domain.Status(ctx, "u1")
		if err != nil || status.UsedBytes != total || status.ReservedBytes != 0 {
			t.Fatalf("status after complete = %+v, %v", status, err)
		}
	})

	t.Run("register_direct_is_idempotent", func(t *testing.T) {
		fake, deps := NewFake()
		fake.States["u1"] = State{Granted: 1 << 20}
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		req := api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 10, Mode: "direct"}
		first, err := domain.RegisterDirect(ctx, req)
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		second, err := domain.RegisterDirect(ctx, req)
		if err != nil {
			t.Fatalf("second register: %v", err)
		}
		if first.ID != second.ID {
			t.Fatalf("duplicate resources: %q %q", first.ID, second.ID)
		}
		if len(fake.Resources) != 1 {
			t.Fatalf("resources = %d", len(fake.Resources))
		}
		status, err := domain.Status(ctx, "u1")
		if err != nil || status.UsedBytes != 10 {
			t.Fatalf("used after two registers = %+v, %v", status, err)
		}
	})

	t.Run("resource_read_is_owner_scoped", func(t *testing.T) {
		fake, deps := NewFake()
		fake.States["u1"] = State{Granted: 1 << 20}
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		data := []byte("owner-scoped-bytes")
		created, err := domain.PutBytes(ctx, api.UploadRequest{UserID: "u1", UploadKey: "k-read", Kind: "image"}, data)
		if err != nil {
			t.Fatalf("put bytes: %v", err)
		}
		got, err := domain.Resource(ctx, "u1", created.ID)
		if err != nil {
			t.Fatalf("resource: %v", err)
		}
		if got.ID != created.ID || got.UserID != "u1" || got.Kind != "image" || got.StoredBytes != int64(len(data)) || got.ObjectKey != created.ObjectKey {
			t.Fatalf("resource = %+v, want the registered image row", got)
		}
		if _, err := domain.Resource(ctx, "u2", created.ID); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("foreign resource read = %v, want ErrNotFound", err)
		}
		if _, err := domain.Resource(ctx, "u1", "missing"); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("missing resource read = %v, want ErrNotFound", err)
		}
	})

	t.Run("read_resource_follows_storage_location", func(t *testing.T) {
		fake, deps := NewFake()
		fake.States["u1"] = State{Granted: 1 << 20}
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		data := []byte("stored-resource-bytes")
		created, err := domain.PutBytes(ctx, api.UploadRequest{UserID: "u1", UploadKey: "k-read-location", Kind: "video"}, data)
		if err != nil {
			t.Fatalf("put bytes: %v", err)
		}
		// A local resource is served by the local port.
		fake.LocalFiles[created.ObjectKey] = append([]byte(nil), data...)
		got, err := domain.ReadResource(ctx, "u1", created.ID)
		if err != nil || string(got) != string(data) {
			t.Fatalf("local read = %q, %v; want %q", got, err, data)
		}
		// Once offloaded, the same resource is served by the object-storage port
		// even after the local copy is gone.
		switched, err := fake.SwitchResourceToObjectStorage(ctx, "u1", created.ID, created.ObjectKey, fake.NowTime)
		if err != nil || !switched {
			t.Fatalf("switch to object storage = %v, %v", switched, err)
		}
		delete(fake.LocalFiles, created.ObjectKey)
		got, err = domain.ReadResource(ctx, "u1", created.ID)
		if err != nil || string(got) != string(data) {
			t.Fatalf("object-storage read = %q, %v; want %q", got, err, data)
		}
		// A missing object fails closed as an unavailable store, not as an empty read.
		delete(fake.Objects, created.ObjectKey)
		if _, err := domain.ReadResource(ctx, "u1", created.ID); !errors.Is(err, api.ErrStoreUnavailable) {
			t.Fatalf("missing object read = %v, want ErrStoreUnavailable", err)
		}
		// Ownership is checked before location dispatch.
		if _, err := domain.ReadResource(ctx, "u2", created.ID); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("foreign resource read = %v, want ErrNotFound", err)
		}
		// An unknown storage location never falls back to a guessed store.
		fake.Resources[key("u1", "k-unknown-location")] = api.Resource{
			ID: "r-unknown-location", UserID: "u1", ObjectKey: "objects/u1/k-unknown-location",
			UploadKey: "k-unknown-location", StorageLocation: "archive",
		}
		fake.Objects["objects/u1/k-unknown-location"] = data
		fake.LocalFiles["objects/u1/k-unknown-location"] = data
		if _, err := domain.ReadResource(ctx, "u1", "r-unknown-location"); !errors.Is(err, api.ErrStoreUnavailable) {
			t.Fatalf("unknown storage location read = %v, want ErrStoreUnavailable", err)
		}
	})

	t.Run("put_bytes_stores_the_object_and_is_idempotent", func(t *testing.T) {
		fake, deps := NewFake()
		fake.States["u1"] = State{Granted: 1 << 20}
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		data := []byte("result-bytes")
		req := api.UploadRequest{UserID: "u1", UploadKey: "result:task-1:0"}
		first, err := domain.PutBytes(ctx, req, data)
		if err != nil {
			t.Fatalf("put bytes: %v", err)
		}
		if first.ID == "" || first.UserID != "u1" || first.UploadKey != req.UploadKey ||
			first.Kind != "file" || first.IngestMode != "store" || first.StoredBytes != int64(len(data)) || first.ObjectKey == "" {
			t.Fatalf("resource = %+v", first)
		}
		if len(fake.Resources) != 1 || len(fake.Objects) != 1 {
			t.Fatalf("resources=%d objects=%d, want 1/1", len(fake.Resources), len(fake.Objects))
		}
		if string(fake.Objects[first.ObjectKey]) != string(data) {
			t.Fatalf("stored object = %q, want %q", fake.Objects[first.ObjectKey], data)
		}
		status, err := domain.Status(ctx, "u1")
		if err != nil || status.UsedBytes != int64(len(data)) || status.ReservedBytes != 0 {
			t.Fatalf("status after put = %+v, %v", status, err)
		}
		// A replay with the same upload key returns the first resource and
		// leaves both the object and the usage untouched, even when the retry
		// carries different bytes of the same length.
		replay := []byte("other-result")
		if len(replay) != len(data) {
			t.Fatalf("test bug: replay length %d, first %d", len(replay), len(data))
		}
		second, err := domain.PutBytes(ctx, req, replay)
		if err != nil {
			t.Fatalf("replay: %v", err)
		}
		if second.ID != first.ID {
			t.Fatalf("replay created a second resource: %q vs %q", second.ID, first.ID)
		}
		if string(fake.Objects[first.ObjectKey]) != string(data) {
			t.Fatalf("replay rewrote the object: %q", fake.Objects[first.ObjectKey])
		}
		status, err = domain.Status(ctx, "u1")
		if err != nil || status.UsedBytes != int64(len(data)) || len(fake.Resources) != 1 || len(fake.Objects) != 1 {
			t.Fatalf("replay charged twice: status=%+v resources=%d objects=%d err=%v", status, len(fake.Resources), len(fake.Objects), err)
		}
		// Invalid input is refused before any byte or row is written.
		if _, err := domain.PutBytes(ctx, api.UploadRequest{UserID: "u1", UploadKey: "k-size", TotalSize: 3}, data); !errors.Is(err, api.ErrInvalidInput) {
			t.Fatalf("mismatched total size = %v, want ErrInvalidInput", err)
		}
		if _, err := domain.PutBytes(ctx, api.UploadRequest{UserID: "u1", UploadKey: "k-empty"}, nil); !errors.Is(err, api.ErrInvalidInput) {
			t.Fatalf("empty data = %v, want ErrInvalidInput", err)
		}
		if len(fake.Resources) != 1 || len(fake.Objects) != 1 {
			t.Fatalf("refused put wrote resources=%d objects=%d", len(fake.Resources), len(fake.Objects))
		}
	})

	t.Run("grant_storage_clears_the_over_limit_clock", func(t *testing.T) {
		fake, deps := NewFake()
		fake.States["u1"] = State{Used: 1200, Granted: 1000, OverSince: fake.NowTime.Add(-8 * 24 * time.Hour)}
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		if err := domain.CanWrite(ctx, "u1", 10); !errors.Is(err, api.ErrOverLimit) {
			t.Fatalf("want ErrOverLimit before the grant, got %v", err)
		}
		if err := domain.GrantStorage(ctx, "u1", 2000); err != nil {
			t.Fatalf("grant: %v", err)
		}
		if err := domain.CanWrite(ctx, "u1", 10); err != nil {
			t.Fatalf("write refused after the grant raised capacity: %v", err)
		}
		status, err := domain.Status(ctx, "u1")
		if err != nil || status.GrantedBytes != 2000 || status.OverLimit {
			t.Fatalf("status after grant = %+v, %v", status, err)
		}
	})

	t.Run("resolve_url_is_stable_and_owner_scoped", func(t *testing.T) {
		fake, deps := NewFake()
		fake.Resources[key("u1", "k1")] = api.Resource{ID: "r1", UserID: "u1", ObjectKey: "objects/u1/k1", UploadKey: "k1"}
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		first, err := domain.ResolveURL(ctx, "u1", "r1", "file")
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		second, err := domain.ResolveURL(ctx, "u1", "r1", "file")
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if first.URL == "" || first.URL != second.URL {
			t.Fatalf("urls differ inside one window:\n%s\n%s", first.URL, second.URL)
		}
		if _, err := domain.ResolveURL(ctx, "intruder", "r1", "file"); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("foreign resource resolved: %v", err)
		}
	})

	t.Run("delete_refuses_a_referenced_resource", func(t *testing.T) {
		fake, deps := NewFake()
		fake.Resources[key("u1", "k1")] = api.Resource{ID: "r1", UserID: "u1", ObjectKey: "objects/u1/k1", UploadKey: "k1"}
		fake.Objects["objects/u1/k1"] = []byte("x")
		fake.RefSet["r1"] = true
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		result, err := domain.DeleteResources(ctx, "u1", []string{"r1"})
		if err != nil {
			t.Fatalf("delete: %v", err)
		}
		if len(result.Deleted) != 0 || len(result.Referenced) != 1 || result.Referenced[0] != "r1" {
			t.Fatalf("result = %+v, want r1 only in Referenced", result)
		}
		if _, ok := fake.Objects["objects/u1/k1"]; !ok {
			t.Fatal("physical object deleted although the resource is referenced")
		}
		if len(fake.Resources) != 1 {
			t.Fatal("resource row deleted although the resource is referenced")
		}
	})

	t.Run("delete_skips_shared_resources_and_deletes_the_rest", func(t *testing.T) {
		fake, deps := NewFake()
		fake.Resources[key("u1", "k1")] = api.Resource{ID: "r1", UserID: "u1", ObjectKey: "objects/u1/k1", UploadKey: "k1"}
		fake.Resources[key("u1", "k2")] = api.Resource{ID: "r2", UserID: "u1", ObjectKey: "objects/u1/k2", UploadKey: "k2"}
		fake.Objects["objects/u1/k1"] = []byte("shared")
		fake.Objects["objects/u1/k2"] = []byte("free")
		fake.RefSet["r1"] = true
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		result, err := domain.DeleteResources(ctx, "u1", []string{"r1", "r2"})
		if err != nil {
			t.Fatalf("delete: %v", err)
		}
		if len(result.Deleted) != 1 || result.Deleted[0] != "r2" {
			t.Fatalf("deleted = %v, want only r2", result.Deleted)
		}
		if len(result.Referenced) != 1 || result.Referenced[0] != "r1" {
			t.Fatalf("referenced = %v, want r1", result.Referenced)
		}
		if _, ok := fake.Objects["objects/u1/k1"]; !ok {
			t.Fatal("shared object was deleted")
		}
		if _, ok := fake.Objects["objects/u1/k2"]; ok {
			t.Fatal("free object survived")
		}
	})

	t.Run("delete_keeps_the_row_when_the_object_delete_fails", func(t *testing.T) {
		fake, deps := NewFake()
		fake.Resources[key("u1", "k1")] = api.Resource{ID: "r1", UserID: "u1", ObjectKey: "objects/u1/k1", UploadKey: "k1"}
		fake.DeleteErr = errors.New("oss down")
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		result, err := domain.DeleteResources(ctx, "u1", []string{"r1"})
		if err != nil {
			t.Fatalf("delete: %v", err)
		}
		if len(result.Failed) != 1 {
			t.Fatalf("result = %+v", result)
		}
		if len(fake.Resources) != 1 {
			t.Fatal("resource row removed although the physical delete failed")
		}
		job := fake.DeletionJobs["r1"]
		if job.Status != "failed" || job.Attempts != 1 {
			t.Fatalf("job = %+v", job)
		}
	})

	t.Run("pin_rejects_a_version_that_does_not_exist", func(t *testing.T) {
		fake, deps := NewFake()
		fake.Assets["a1"] = api.Asset{ID: "a1", OwnerUserID: "u1", Kind: "image", Status: "active"}
		fake.Versions["v1"] = api.AssetVersion{ID: "v1", AssetID: "a1", Version: 1, ResourceID: "r1"}
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		if _, err := domain.Pin(ctx, "u1", "a1", 2); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("want ErrNotFound, got %v", err)
		}
		pinned, err := domain.Pin(ctx, "u1", "a1", 1)
		if err != nil {
			t.Fatalf("pin: %v", err)
		}
		if pinned.ResourceID != "r1" {
			t.Fatalf("pinned = %+v", pinned)
		}
	})

	t.Run("catalog_create_and_get", func(t *testing.T) {
		_, deps := NewFake()
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		created, err := domain.Create(ctx, "u1", "", "hero", "image")
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		got, err := domain.Get(ctx, "u1", created.ID)
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		if got.ID != created.ID || got.Kind != "image" {
			t.Fatalf("asset = %+v", got)
		}
		if _, err := domain.Get(ctx, "intruder", created.ID); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("foreign asset read = %v, want ErrNotFound", err)
		}
	})

	t.Run("catalog_add_version_and_pin", func(t *testing.T) {
		fake, deps := NewFake()
		fake.Resources[key("u1", "k1")] = api.Resource{ID: "r1", UserID: "u1", ObjectKey: "objects/u1/k1", UploadKey: "k1"}
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		asset, err := domain.Create(ctx, "u1", "", "hero", "image")
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		version, err := domain.AddVersion(ctx, "u1", asset.ID, "r1")
		if err != nil {
			t.Fatalf("add version: %v", err)
		}
		if version.Version != 1 || version.AssetID != asset.ID || version.ResourceID != "r1" {
			t.Fatalf("version = %+v", version)
		}
		if _, err := domain.AddRepresentation(ctx, "u1", version.ID, "thumbnail", "r1"); err != nil {
			t.Fatalf("add representation: %v", err)
		}
		pinned, err := domain.Pin(ctx, "u1", asset.ID, 1)
		if err != nil {
			t.Fatalf("pin: %v", err)
		}
		if len(pinned.Representations) != 1 || pinned.Representations[0].Kind != "thumbnail" {
			t.Fatalf("pinned = %+v", pinned)
		}
		if _, err := domain.Pin(ctx, "intruder", asset.ID, 1); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("foreign pin = %v, want ErrNotFound", err)
		}
	})

	t.Run("probe_accepts_a_minimal_mp4_and_rejects_garbage", func(t *testing.T) {
		_, deps := NewFake()
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		info, err := domain.Probe(minimalMP4("avc1"))
		if err != nil {
			t.Fatalf("probe: %v", err)
		}
		if info.VideoCodec != "avc1" || info.NeedsTranscode {
			t.Fatalf("info = %+v", info)
		}
		if _, err := domain.Probe([]byte("not media")); !errors.Is(err, api.ErrInvalidInput) {
			t.Fatalf("garbage accepted: %v", err)
		}
	})

	t.Run("resource_library_listing_scopes_and_recycle_bin", func(t *testing.T) {
		fake, deps := NewFake()
		fake.States["u1"] = State{Granted: 1 << 20}
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		put := func(key string, data []byte) api.Resource {
			resource, err := domain.PutBytes(ctx, api.UploadRequest{UserID: "u1", UploadKey: key, Kind: "image"}, data)
			if err != nil {
				t.Fatalf("put %s: %v", key, err)
			}
			fake.NowTime = fake.NowTime.Add(time.Minute)
			return resource
		}
		r1 := put("k1", []byte("one"))
		r2 := put("k2", []byte("two"))
		r3 := put("k3", []byte("three"))

		// Opaque scope binding: r2 belongs to project p1 and canvas c1; r3 only
		// to p1. Listing filters by every scope and never crosses the owner.
		if err := domain.BindResourceScope(ctx, "u1", r2.ID, api.ResourceScope{Type: "project", ID: "p1"}); err != nil {
			t.Fatalf("bind p1: %v", err)
		}
		if err := domain.BindResourceScope(ctx, "u1", r2.ID, api.ResourceScope{Type: "canvas", ID: "c1"}); err != nil {
			t.Fatalf("bind c1: %v", err)
		}
		if err := domain.BindResourceScope(ctx, "u1", r3.ID, api.ResourceScope{Type: "project", ID: "p1"}); err != nil {
			t.Fatalf("bind r3 p1: %v", err)
		}
		if err := domain.BindResourceScope(ctx, "u1", r2.ID, api.ResourceScope{Type: "project", ID: "p1"}); err != nil {
			t.Fatalf("idempotent bind: %v", err)
		}
		if err := domain.BindResourceScope(ctx, "u1", r2.ID, api.ResourceScope{Type: "Bad Type", ID: "p1"}); !errors.Is(err, api.ErrInvalidInput) {
			t.Fatalf("malformed scope err=%v, want ErrInvalidInput", err)
		}
		if err := domain.BindResourceScope(ctx, "u2", r2.ID, api.ResourceScope{Type: "project", ID: "p1"}); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("foreign bind err=%v, want ErrNotFound", err)
		}
		scoped, err := domain.ListResources(ctx, api.AdminResourceFilter{
			UserID: "u1", Scopes: []api.ResourceScope{{Type: "project", ID: "p1"}, {Type: "canvas", ID: "c1"}},
		})
		if err != nil {
			t.Fatalf("list scoped: %v", err)
		}
		if scoped.Total != 1 || len(scoped.Items) != 1 || scoped.Items[0].ID != r2.ID {
			t.Fatalf("scoped list = %+v, want [r2]", scoped.Items)
		}
		if _, err := domain.ListResources(ctx, api.AdminResourceFilter{Sort: "size; DROP TABLE resources"}); !errors.Is(err, api.ErrInvalidInput) {
			t.Fatalf("invalid sort err=%v, want ErrInvalidInput", err)
		}
		if _, err := domain.ListResources(ctx, api.AdminResourceFilter{State: "deleted"}); !errors.Is(err, api.ErrInvalidInput) {
			t.Fatalf("invalid state err=%v, want ErrInvalidInput", err)
		}

		// Trash: r1 is referenced (stays active), r2+r3 move to the recycle bin
		// and their usage stays charged. Outcomes classify every requested id.
		fake.RefSet[r1.ID] = true
		trashed, err := domain.TrashResources(ctx, "u1", []string{r1.ID, r2.ID, r3.ID, "missing"})
		if err != nil {
			t.Fatalf("trash: %v", err)
		}
		if len(trashed.Trashed) != 2 || len(trashed.Referenced) != 1 || len(trashed.NotFound) != 1 || len(trashed.Failed) != 0 {
			t.Fatalf("trash result = %+v", trashed)
		}
		if len(trashed.Outcomes) != 4 ||
			trashed.Outcomes[0] != (api.ResourceOutcome{ResourceID: r1.ID, Outcome: api.OutcomeReferenced, Reason: api.ReasonReferenced}) ||
			trashed.Outcomes[1] != (api.ResourceOutcome{ResourceID: r2.ID, Outcome: api.OutcomeTrashed}) ||
			trashed.Outcomes[2] != (api.ResourceOutcome{ResourceID: r3.ID, Outcome: api.OutcomeTrashed}) ||
			trashed.Outcomes[3] != (api.ResourceOutcome{ResourceID: "missing", Outcome: api.OutcomeNotFound, Reason: api.ReasonNotFound}) {
			t.Fatalf("trash outcomes = %+v", trashed.Outcomes)
		}
		status, err := domain.Status(ctx, "u1")
		if err != nil || status.UsedBytes != 11 || status.ReservedBytes != 0 {
			t.Fatalf("status after trash = %+v err=%v, want used 11 untouched", status, err)
		}
		active, err := domain.ListResources(ctx, api.AdminResourceFilter{UserID: "u1", State: api.ResourceStateActive})
		if err != nil || active.Total != 1 || active.Items[0].ID != r1.ID {
			t.Fatalf("active after trash = %+v err=%v, want [r1]", active.Items, err)
		}
		trash, err := domain.ListResources(ctx, api.AdminResourceFilter{UserID: "u1", State: api.ResourceStateTrashed})
		if err != nil || trash.Total != 2 || trash.Items[0].ID != r3.ID || trash.Items[0].TrashedAt.IsZero() || trash.Items[1].ID != r2.ID {
			t.Fatalf("trash page = %+v err=%v, want [r3 r2]", trash.Items, err)
		}
		// A trashed resource refuses a new scope binding (sealed).
		if err := domain.BindResourceScope(ctx, "u1", r2.ID, api.ResourceScope{Type: "project", ID: "p2"}); !errors.Is(err, api.ErrReferenced) {
			t.Fatalf("bind on trashed err=%v, want ErrReferenced", err)
		}

		// Restore brings r2 back in its scopes; restoring an active row is an
		// idempotent success; a foreign row is not found.
		restored, err := domain.RestoreResources(ctx, "u1", []string{r2.ID, r1.ID, "missing"})
		if err != nil {
			t.Fatalf("restore: %v", err)
		}
		if len(restored.Restored) != 2 || len(restored.NotFound) != 1 || len(restored.Failed) != 0 {
			t.Fatalf("restore result = %+v", restored)
		}
		if restored.Outcomes[0].Outcome != api.OutcomeRestored || restored.Outcomes[0].Reason != "" ||
			restored.Outcomes[1].Reason != api.ReasonAlreadyActive || restored.Outcomes[2].Outcome != api.OutcomeNotFound {
			t.Fatalf("restore outcomes = %+v", restored.Outcomes)
		}
		restoredScoped, err := domain.ListResources(ctx, api.AdminResourceFilter{
			UserID: "u1", State: api.ResourceStateActive,
			Scopes: []api.ResourceScope{{Type: "project", ID: "p1"}},
		})
		if err != nil || restoredScoped.Total != 1 || restoredScoped.Items[0].ID != r2.ID {
			t.Fatalf("restored scoped = %+v err=%v, want [r2]", restoredScoped.Items, err)
		}

		// Purge r2: hard delete reclaims its bytes, removes its scope bindings
		// (they are not content references) and records the audit entry. A
		// referenced purge stays referenced and leaves row/object/usage alone.
		purged, err := domain.DeleteResources(ctx, "u1", []string{r2.ID})
		if err != nil {
			t.Fatalf("purge r2: %v", err)
		}
		if len(purged.Deleted) != 1 || purged.Deleted[0] != r2.ID || len(purged.Outcomes) != 1 ||
			purged.Outcomes[0].Outcome != api.OutcomeDeleted {
			t.Fatalf("purge result = %+v", purged)
		}
		status, err = domain.Status(ctx, "u1")
		if err != nil || status.UsedBytes != 8 {
			t.Fatalf("status after purge = %+v err=%v, want used 8", status, err)
		}
		if got := fake.ResourceScopes[r2.ID]; len(got) != 0 {
			t.Fatalf("scope bindings left after purge: %v", got)
		}
		referenced, err := domain.DeleteResources(ctx, "u1", []string{r1.ID})
		if err != nil {
			t.Fatalf("purge referenced: %v", err)
		}
		if len(referenced.Referenced) != 1 || referenced.Referenced[0] != r1.ID || len(referenced.Deleted) != 0 ||
			len(referenced.Outcomes) != 1 || referenced.Outcomes[0].Outcome != api.OutcomeReferenced || referenced.Outcomes[0].Reason != api.ReasonReferenced {
			t.Fatalf("referenced purge result = %+v", referenced)
		}

		// A failed physical delete keeps the row, reports failure with reason,
		// exposes the failure on the trash listing and refuses restore while the
		// outbox retry owns it.
		r4 := put("k4", []byte("four"))
		if _, err := domain.TrashResources(ctx, "u1", []string{r4.ID}); err != nil {
			t.Fatalf("trash r4: %v", err)
		}
		fake.DeleteErr = errors.New("oss down")
		failed, err := domain.DeleteResources(ctx, "u1", []string{r4.ID})
		if err != nil {
			t.Fatalf("failed purge: %v", err)
		}
		if len(failed.Failed) != 1 || failed.Failed[0] != r4.ID || len(failed.Deleted) != 0 ||
			len(failed.Outcomes) != 1 || failed.Outcomes[0].Outcome != api.OutcomeFailed || failed.Outcomes[0].Reason != api.ReasonDeleteFailed {
			t.Fatalf("failed purge result = %+v", failed)
		}
		pending, err := domain.ListResources(ctx, api.AdminResourceFilter{UserID: "u1", State: api.ResourceStateTrashed})
		if err != nil || pending.Total != 2 {
			t.Fatalf("pending trash = %+v err=%v, want r3+r4", pending.Items, err)
		}
		var r4Row api.Resource
		for _, item := range pending.Items {
			if item.ID == r4.ID {
				r4Row = item
			}
		}
		if !r4Row.DeletionPending || r4Row.DeletionError != "oss down" {
			t.Fatalf("pending row = %+v, want DeletionPending + DeleteError", r4Row)
		}
		blocked, err := domain.RestoreResources(ctx, "u1", []string{r4.ID})
		if err != nil || len(blocked.Failed) != 1 || len(blocked.Restored) != 0 ||
			len(blocked.Outcomes) != 1 || blocked.Outcomes[0].Reason != api.ReasonDeletionPending {
			t.Fatalf("restore pending = %+v err=%v", blocked, err)
		}
		blockedTrash, err := domain.TrashResources(ctx, "u1", []string{r4.ID})
		if err != nil || len(blockedTrash.Failed) != 1 || blockedTrash.Outcomes[0].Reason != api.ReasonDeletionPending {
			t.Fatalf("trash pending = %+v err=%v", blockedTrash, err)
		}
	})

	t.Run("folder_listing_is_owner_scoped_and_paginated", func(t *testing.T) {
		fake, deps := NewFake()
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		base := fake.NowTime
		fake.Folders["f1"] = api.AssetFolder{ID: "f1", OwnerUserID: "u1", Name: "Inbox", CreatedAt: base}
		fake.Folders["f2"] = api.AssetFolder{ID: "f2", OwnerUserID: "u1", Name: "Archive", CreatedAt: base.Add(time.Minute)}
		fake.Folders["f3"] = api.AssetFolder{ID: "f3", OwnerUserID: "u1", ParentID: "f1", Name: "Shots", CreatedAt: base.Add(2 * time.Minute)}
		fake.Folders["fx"] = api.AssetFolder{ID: "fx", OwnerUserID: "u2", Name: "Inbox", CreatedAt: base}

		all, err := domain.ListFolders(ctx, "u1", api.AssetFolderFilter{})
		if err != nil {
			t.Fatalf("list folders: %v", err)
		}
		if all.Total != 3 || len(all.Items) != 3 || all.Items[0].ID != "f3" || all.Items[2].ID != "f1" {
			t.Fatalf("u1 folders = %+v, want [f3 f2 f1]", all)
		}
		roots, err := domain.ListFolders(ctx, "u1", api.AssetFolderFilter{RootOnly: true})
		if err != nil || roots.Total != 2 || roots.Items[0].ID != "f2" || roots.Items[1].ID != "f1" {
			t.Fatalf("roots = %+v err=%v, want [f2 f1]", roots.Items, err)
		}
		children, err := domain.ListFolders(ctx, "u1", api.AssetFolderFilter{ParentID: "f1"})
		if err != nil || children.Total != 1 || children.Items[0].ID != "f3" {
			t.Fatalf("children = %+v err=%v, want [f3]", children.Items, err)
		}
		page, err := domain.ListFolders(ctx, "u1", api.AssetFolderFilter{Page: 2, PageSize: 2, Sort: api.SortNameAsc})
		if err != nil || page.Total != 3 || len(page.Items) != 1 || page.Items[0].ID != "f3" {
			t.Fatalf("name asc page 2 = %+v err=%v, want [f3]", page, err)
		}
		foreign, err := domain.ListFolders(ctx, "u2", api.AssetFolderFilter{})
		if err != nil || foreign.Total != 1 || foreign.Items[0].ID != "fx" {
			t.Fatalf("u2 folders = %+v err=%v, want [fx]", foreign.Items, err)
		}
		if _, err := domain.ListFolders(ctx, "", api.AssetFolderFilter{}); !errors.Is(err, api.ErrInvalidInput) {
			t.Fatalf("empty owner err=%v, want ErrInvalidInput", err)
		}
		if _, err := domain.ListFolders(ctx, "u1", api.AssetFolderFilter{ParentID: "f1", RootOnly: true}); !errors.Is(err, api.ErrInvalidInput) {
			t.Fatalf("parent_id+root err=%v, want ErrInvalidInput", err)
		}
		if _, err := domain.ListFolders(ctx, "u1", api.AssetFolderFilter{Sort: api.SortStoredBytesAsc}); !errors.Is(err, api.ErrInvalidInput) {
			t.Fatalf("unsupported folder sort err=%v, want ErrInvalidInput", err)
		}
	})

	t.Run("storage_connection_probe_reports_verdict_and_errors", func(t *testing.T) {
		fake, deps := NewFake()
		domain, err := newDomain(deps)
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		probe, err := domain.TestPlatformStorage(ctx)
		if err != nil {
			t.Fatalf("probe: %v", err)
		}
		if !probe.OK || probe.Reason != api.StorageProbeOK || probe.Digest == "" || probe.Bytes <= 0 || probe.TestedAt.IsZero() {
			t.Fatalf("probe = %+v, want OK with ok reason/digest/bytes/tested_at", probe)
		}
		if len(fake.Objects) != 0 {
			t.Fatalf("probe left test residue in the backing store: %d objects", len(fake.Objects))
		}

		fake.VerifyMismatch = true
		mismatch, err := domain.TestPlatformStorage(ctx)
		if err != nil {
			t.Fatalf("mismatch probe err: %v", err)
		}
		if mismatch.OK || mismatch.Reason != api.StorageProbeReadBackMismatch || mismatch.Message == "" {
			t.Fatalf("mismatch probe = %+v, want OK=false with read_back_mismatch and a message", mismatch)
		}
		fake.VerifyMismatch = false

		ossErr := errors.New("oss down")
		fake.VerifyErr = ossErr
		if _, err := domain.TestPlatformStorage(ctx); !errors.Is(err, api.ErrStorageConnectionFailed) {
			t.Fatalf("failed probe err=%v, want ErrStorageConnectionFailed", err)
		}
	})
}

// minimalMP4 builds the smallest structurally valid ftyp+moov+mdat with one
// video track. The contract test carries its own bytes so it never depends on a
// fixture file.
func minimalMP4(videoCodec string) []byte {
	u16 := func(v uint16) []byte { b := make([]byte, 2); binary.BigEndian.PutUint16(b, v); return b }
	u32 := func(v uint32) []byte { b := make([]byte, 4); binary.BigEndian.PutUint32(b, v); return b }
	box := func(typ string, parts ...[]byte) []byte {
		var body []byte
		for _, p := range parts {
			body = append(body, p...)
		}
		out := make([]byte, 8, 8+len(body))
		binary.BigEndian.PutUint32(out[:4], uint32(8+len(body)))
		copy(out[4:8], typ)
		return append(out, body...)
	}
	mvhd := make([]byte, 100)
	binary.BigEndian.PutUint32(mvhd[12:16], 1000)
	binary.BigEndian.PutUint32(mvhd[16:20], 5000)
	tkhd := make([]byte, 84)
	binary.BigEndian.PutUint32(tkhd[76:80], uint32(640)<<16)
	binary.BigEndian.PutUint32(tkhd[80:84], uint32(480)<<16)
	hdlr := make([]byte, 12)
	copy(hdlr[8:12], "vide")
	entry := make([]byte, 78)
	copy(entry[24:26], u16(640))
	copy(entry[26:28], u16(480))
	stsd := append([]byte{0, 0, 0, 0}, u32(1)...)
	stsd = append(stsd, box(videoCodec, entry)...)
	moov := box("moov",
		box("mvhd", mvhd),
		box("trak", box("tkhd", tkhd), box("mdia", box("hdlr", hdlr), box("minf", box("stbl", box("stsd", stsd))))),
	)
	out := box("ftyp", []byte("isom"), u32(0), []byte("isom"))
	out = append(out, moov...)
	return append(out, box("mdat", make([]byte, 32))...)
}
