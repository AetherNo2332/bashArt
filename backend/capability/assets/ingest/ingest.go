// Package ingest owns one invariant: every stored object is registered exactly
// once from an upload identity (user_id, upload_key), whether the bytes arrived
// directly, were fetched server-side, or were uploaded in chunks. The chunk
// session is a database row plus shared counters — never a process map — so a
// second instance continues the upload the first one started.
package ingest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/ingest/internal"
)

// sessions is the narrow chunk-session row port.
type sessions interface {
	Session(ctx context.Context, userID, uploadKey string) (api.ChunkState, error)
	InsertSession(ctx context.Context, s api.ChunkState) error
	UpdateSessionParts(ctx context.Context, sessionID string, parts []int32, receivedBytes int64, status string, now time.Time) error
}

// active is the narrow live-session counter port (satisfied by api.Store).
type active interface {
	ActiveSessionCount(ctx context.Context, userID string, now time.Time) (int, error)
}

// objects is the narrow object-storage port: store a chunk, join them.
type objects interface {
	Put(ctx context.Context, key string, data []byte) error
	Join(ctx context.Context, destKey string, partKeys []string) error
}

// resources is the narrow resource row port.
type resources interface {
	InsertResource(ctx context.Context, r api.Resource) error
	ResourceByUploadKey(ctx context.Context, userID, uploadKey string) (api.Resource, error)
}

// usage is the narrow storage-usage port: registering bytes moves the account's
// used counter and may start the seven day grace window.
type usage interface {
	CommitUsage(ctx context.Context, userID string, size int64, now time.Time) (time.Time, error)
}

// Deps is the subpackage's complete dependency statement.
type Deps struct {
	Sessions   sessions
	Active     active
	Objects    objects
	Resources  resources
	Usage      usage
	Now        func() time.Time
	NewID      func() (string, error)
	ChunkSize  int64
	Tolerance  int64
	SessionTTL time.Duration
	MaxActive  int
}

// T is the ingest facade. Its fields are frozen at construction.
type T struct {
	sessions   sessions
	active     active
	objects    objects
	resources  resources
	usage      usage
	now        func() time.Time
	newID      func() (string, error)
	chunkSize  int64
	tolerance  int64
	sessionTTL time.Duration
	maxActive  int
}

// Defaults are applied when the caller leaves a geometry value at zero.
const (
	defaultChunkSize  int64 = 8 << 20
	defaultTolerance  int64 = 64 << 10
	defaultSessionTTL       = 90 * time.Minute
	defaultMaxActive        = 32
)

// New validates the ports and freezes the geometry.
func New(deps Deps) (*T, error) {
	if deps.Sessions == nil || deps.Active == nil || deps.Objects == nil || deps.Resources == nil || deps.Usage == nil {
		return nil, fmt.Errorf("%w: ingest needs Sessions, Active, Objects, Resources and Usage", api.ErrInvalidInput)
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, fmt.Errorf("%w: ingest needs Now and NewID", api.ErrInvalidInput)
	}
	t := &T{
		sessions:   deps.Sessions,
		active:     deps.Active,
		objects:    deps.Objects,
		resources:  deps.Resources,
		usage:      deps.Usage,
		now:        deps.Now,
		newID:      deps.NewID,
		chunkSize:  deps.ChunkSize,
		tolerance:  deps.Tolerance,
		sessionTTL: deps.SessionTTL,
		maxActive:  deps.MaxActive,
	}
	if t.chunkSize <= 0 {
		t.chunkSize = defaultChunkSize
	}
	if t.tolerance <= 0 {
		t.tolerance = defaultTolerance
	}
	if t.sessionTTL <= 0 {
		t.sessionTTL = defaultSessionTTL
	}
	if t.maxActive <= 0 {
		t.maxActive = defaultMaxActive
	}
	return t, nil
}

// UploadChunk stores one chunk and returns the durable session state. Opening a
// session is idempotent on (user_id, upload_key): a retry or a second instance
// continues the same session instead of creating a second one.
func (t *T) UploadChunk(ctx context.Context, req api.ChunkRequest) (api.ChunkState, error) {
	if req.UserID == "" || req.UploadKey == "" {
		return api.ChunkState{}, fmt.Errorf("%w: user_id and upload_key are required", api.ErrInvalidInput)
	}
	if req.TotalSize <= 0 {
		return api.ChunkState{}, fmt.Errorf("%w: total_size must be positive", api.ErrInvalidInput)
	}
	if err := internal.ValidateChunk(req.Index, len(req.Data), req.TotalSize, t.chunkSize, t.tolerance); err != nil {
		return api.ChunkState{}, err
	}
	now := t.now()
	session, err := t.sessions.Session(ctx, req.UserID, req.UploadKey)
	switch {
	case errors.Is(err, api.ErrNotFound):
		session, err = t.open(ctx, req, now)
		if err != nil {
			return api.ChunkState{}, err
		}
	case err != nil:
		return api.ChunkState{}, internal.StoreError(err)
	default:
		if internal.SessionExpired(session.ExpiresAt, now) {
			return api.ChunkState{}, fmt.Errorf("%w: chunk session expired", api.ErrNotFound)
		}
		if session.TotalSize != req.TotalSize {
			return api.ChunkState{}, fmt.Errorf("%w: session total_size %d, request %d",
				api.ErrInvalidInput, session.TotalSize, req.TotalSize)
		}
		if session.Status == statusComplete {
			return session, nil
		}
	}

	if err := t.objects.Put(ctx, internal.PartKey(session.SessionID, req.Index), req.Data); err != nil {
		return api.ChunkState{}, internal.StoreError(err)
	}
	parts, received := internal.MergePart(session.Parts, session.ReceivedBytes, req.Index, int64(len(req.Data)))
	if err := t.sessions.UpdateSessionParts(ctx, session.SessionID, parts, received, statusOpen, now); err != nil {
		return api.ChunkState{}, internal.StoreError(err)
	}
	session.Parts = parts
	session.ReceivedBytes = received
	session.Status = statusOpen
	return session, nil
}

// CompleteChunk joins every stored part, registers the resource once and closes
// the session.
func (t *T) CompleteChunk(ctx context.Context, req api.UploadRequest) (api.Resource, error) {
	if req.UserID == "" || req.UploadKey == "" {
		return api.Resource{}, fmt.Errorf("%w: user_id and upload_key are required", api.ErrInvalidInput)
	}
	now := t.now()
	session, err := t.sessions.Session(ctx, req.UserID, req.UploadKey)
	if err != nil {
		return api.Resource{}, internal.StoreError(err)
	}
	if internal.SessionExpired(session.ExpiresAt, now) {
		return api.Resource{}, fmt.Errorf("%w: chunk session expired", api.ErrNotFound)
	}
	if req.TotalSize > 0 && session.TotalSize != req.TotalSize {
		return api.Resource{}, fmt.Errorf("%w: session total_size %d, request %d",
			api.ErrInvalidInput, session.TotalSize, req.TotalSize)
	}
	if missing := internal.MissingParts(session.Parts, session.TotalSize, t.chunkSize); len(missing) > 0 {
		return api.Resource{}, fmt.Errorf("%w: missing chunks %v", api.ErrInvalidInput, missing)
	}
	objectKey := req.ObjectKey
	if objectKey == "" {
		objectKey = internal.ObjectKey(req.UserID, req.UploadKey)
	}
	if err := t.objects.Join(ctx, objectKey, internal.PartKeys(session.SessionID, session.Parts)); err != nil {
		return api.Resource{}, internal.StoreError(err)
	}
	req.Mode = apiIngestChunk
	req.ObjectKey = objectKey
	resource, err := t.register(ctx, req, now)
	if err != nil {
		return api.Resource{}, err
	}
	if err := t.sessions.UpdateSessionParts(ctx, session.SessionID, session.Parts, session.ReceivedBytes, statusComplete, now); err != nil {
		return api.Resource{}, internal.StoreError(err)
	}
	return resource, nil
}

// Register records a direct or server-side stored resource. The same
// (user_id, upload_key) always returns the same resource row.
func (t *T) Register(ctx context.Context, req api.UploadRequest) (api.Resource, error) {
	if req.UserID == "" || req.UploadKey == "" {
		return api.Resource{}, fmt.Errorf("%w: user_id and upload_key are required", api.ErrInvalidInput)
	}
	if req.TotalSize <= 0 {
		return api.Resource{}, fmt.Errorf("%w: total_size must be positive", api.ErrInvalidInput)
	}
	if req.Mode != apiIngestDirect && req.Mode != apiIngestStore {
		return api.Resource{}, fmt.Errorf("%w: mode %q is not a registration mode", api.ErrInvalidInput, req.Mode)
	}
	return t.register(ctx, req, t.now())
}

// register is the single registration path: idempotent lookup, insert, then
// move the account's used counter.
func (t *T) register(ctx context.Context, req api.UploadRequest, now time.Time) (api.Resource, error) {
	existing, err := t.resources.ResourceByUploadKey(ctx, req.UserID, req.UploadKey)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, api.ErrNotFound) {
		return api.Resource{}, internal.StoreError(err)
	}
	id, err := t.newID()
	if err != nil {
		return api.Resource{}, err
	}
	objectKey := req.ObjectKey
	if objectKey == "" {
		objectKey = internal.ObjectKey(req.UserID, req.UploadKey)
	}
	kind := req.Kind
	if kind == "" {
		kind = "file"
	}
	resource := api.Resource{
		ID:          id,
		UserID:      req.UserID,
		Kind:        kind,
		ObjectKey:   objectKey,
		StoredBytes: req.TotalSize,
		IngestMode:  req.Mode,
		UploadKey:   req.UploadKey,
		CreatedAt:   now,
	}
	if err := t.resources.InsertResource(ctx, resource); err != nil {
		// A concurrent instance may have won the unique (user_id, upload_key)
		// index; the loser returns the winner's row instead of failing.
		if winner, readErr := t.resources.ResourceByUploadKey(ctx, req.UserID, req.UploadKey); readErr == nil {
			return winner, nil
		}
		return api.Resource{}, internal.StoreError(err)
	}
	if _, err := t.usage.CommitUsage(ctx, req.UserID, req.TotalSize, now); err != nil {
		return api.Resource{}, internal.StoreError(err)
	}
	return resource, nil
}

// open creates the one session of an upload identity, enforcing the per-user
// cap of live sessions.
func (t *T) open(ctx context.Context, req api.ChunkRequest, now time.Time) (api.ChunkState, error) {
	count, err := t.active.ActiveSessionCount(ctx, req.UserID, now)
	if err != nil {
		return api.ChunkState{}, internal.StoreError(err)
	}
	if count >= t.maxActive {
		return api.ChunkState{}, fmt.Errorf("%w: %d live sessions", api.ErrTooManySessions, count)
	}
	id, err := t.newID()
	if err != nil {
		return api.ChunkState{}, err
	}
	session := api.ChunkState{
		SessionID: id,
		UserID:    req.UserID,
		UploadKey: req.UploadKey,
		TotalSize: req.TotalSize,
		ChunkSize: t.chunkSize,
		Status:    statusOpen,
		ExpiresAt: now.Add(t.sessionTTL),
	}
	if err := t.sessions.InsertSession(ctx, session); err != nil {
		// The unique index on (user_id, upload_key) means a concurrent opener won.
		if winner, readErr := t.sessions.Session(ctx, req.UserID, req.UploadKey); readErr == nil {
			return winner, nil
		}
		return api.ChunkState{}, internal.StoreError(err)
	}
	return session, nil
}

// Session status values stored in chunk_upload_sessions.status.
const (
	statusOpen     = "open"
	statusComplete = "complete"
)

// Ingest modes mirrored from api (a string, not a type, so no import cycle).
const (
	apiIngestDirect = "direct"
	apiIngestStore  = "store"
	apiIngestChunk  = "chunk"
)
