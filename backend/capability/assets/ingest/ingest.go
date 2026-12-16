// Package ingest owns one invariant: every stored object is registered exactly
// once from an upload identity (user_id, upload_key), whether the bytes arrived
// directly, were fetched server-side, or were uploaded in chunks. The chunk
// session is a database row plus shared counters — never a process map — so a
// second instance continues the upload the first one started.
//
// Accounting is one atomic store commit: the resource row, the used_bytes
// increment and the consumption of the upload's reservation land together
// (api.Store.CommitResource). Every write path asks api.QuotaChecker.CanWrite
// before any byte moves or any row is written, passing only the bytes that the
// upload's own live reservation does not already cover (reserved and dailyUsed
// already count it, so asking for the full TotalSize would charge twice).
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
	UpdateSessionParts(ctx context.Context, sessionID string, parts []int32, partSizes map[int32]int64, receivedBytes int64, status string, now time.Time) error
	DeleteSession(ctx context.Context, sessionID string) error
}

// active is the narrow live-session counter port (satisfied by api.Store).
type active interface {
	ActiveSessionCount(ctx context.Context, userID string, now time.Time) (int, error)
}

// objects is the narrow object-storage port: store a chunk, join them, and drop
// the parts of a completed or discarded session.
type objects interface {
	Put(ctx context.Context, key string, data []byte) error
	Join(ctx context.Context, destKey string, partKeys []string) error
	Delete(ctx context.Context, key string) error
}

// resources is the narrow resource row port plus the single atomic commit that
// inserts the row, moves used_bytes and consumes the upload's reservation.
type resources interface {
	CommitResource(ctx context.Context, r api.Resource, now time.Time) error
	ResourceByUploadKey(ctx context.Context, userID, uploadKey string) (api.Resource, error)
}

// quota is the narrow admission port (satisfied by api.QuotaChecker): CanWrite
// for the bytes a write may add, and Reserve for renewing an expired
// reservation of the same upload before admitting it (see additionalBytes).
type quota interface {
	CanWrite(ctx context.Context, userID string, size int64) error
	Reserve(ctx context.Context, req api.UploadRequest) (api.Reservation, error)
}

// reservations is the narrow reservation lookup: ingest subtracts the upload's
// own live reservation from the CanWrite size, because reserved and dailyUsed
// already count those bytes. Asking for the full TotalSize would charge the
// same bytes twice and reject valid reserved uploads.
type reservations interface {
	Reservation(ctx context.Context, userID, uploadKey string) (api.Reservation, error)
}

// Deps is the subpackage's complete dependency statement.
type Deps struct {
	Sessions     sessions
	Active       active
	Objects      objects
	Resources    resources
	Quota        quota
	Reservations reservations
	Now          func() time.Time
	NewID        func() (string, error)
	ChunkSize    int64
	Tolerance    int64
	SessionTTL   time.Duration
	MaxActive    int
}

// T is the ingest facade. Its fields are frozen at construction.
type T struct {
	sessions     sessions
	active       active
	objects      objects
	resources    resources
	quota        quota
	reservations reservations
	now          func() time.Time
	newID        func() (string, error)
	chunkSize    int64
	tolerance    int64
	sessionTTL   time.Duration
	maxActive    int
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
	if deps.Sessions == nil || deps.Active == nil || deps.Objects == nil || deps.Resources == nil || deps.Quota == nil || deps.Reservations == nil {
		return nil, fmt.Errorf("%w: ingest needs Sessions, Active, Objects, Resources, Quota and Reservations", api.ErrInvalidInput)
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, fmt.Errorf("%w: ingest needs Now and NewID", api.ErrInvalidInput)
	}
	t := &T{
		sessions:     deps.Sessions,
		active:       deps.Active,
		objects:      deps.Objects,
		resources:    deps.Resources,
		quota:        deps.Quota,
		reservations: deps.Reservations,
		now:          deps.Now,
		newID:        deps.NewID,
		chunkSize:    deps.ChunkSize,
		tolerance:    deps.Tolerance,
		sessionTTL:   deps.SessionTTL,
		maxActive:    deps.MaxActive,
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

// admit is the one admission call of every ingest write path: it asks CanWrite
// for the bytes this upload's own reservation does not already cover, after
// renewing an expired reservation when needed.
func (t *T) admit(ctx context.Context, userID, uploadKey string, size int64, now time.Time) error {
	additional, err := t.additionalBytes(ctx, userID, uploadKey, size, now)
	if err != nil {
		return err
	}
	return t.quota.CanWrite(ctx, userID, additional)
}

// additionalBytes is the part of size that the upload's own reservation does not
// already cover. A live reservation is counted in both reserved and dailyUsed,
// so only the remainder may be passed to CanWrite: passing the full TotalSize
// would charge the same bytes twice and reject a valid reserved upload (for
// example 12 GiB reserved against the 20 GiB grant and daily budget).
//
// An expired reservation no longer counts in reserved, but its bytes may still
// sit in today's shared day counter: KV keeps a day's increments until the UTC
// day ends. Charging the full size again would then double-count the day (a
// 12 GiB upload whose reservation expired at +90m could not continue or
// register). Such a reservation is therefore renewed first through the same
// release-and-rebook path ReserveUpload uses, which rolls back only the old
// share and books a fresh one; the request is then covered like a live
// reservation. A reservation lookup failure other than ErrNotFound fails closed.
func (t *T) additionalBytes(ctx context.Context, userID, uploadKey string, size int64, now time.Time) (int64, error) {
	reservation, err := t.reservations.Reservation(ctx, userID, uploadKey)
	switch {
	case err == nil:
		if reservation.Size > 0 && reservation.ExpiresAt.After(now) {
			if reservation.Size >= size {
				return 0, nil
			}
			return size - reservation.Size, nil
		}
		// Expired: renew it (the old row's day share is rolled back, a fresh
		// reservation is booked) so the request is not charged twice for the day.
		// The renewed reservation normally has exactly the requested size, so the
		// request is fully covered; a concurrent winner of another size still
		// leaves its own share to be subtracted.
		renewed, rerr := t.quota.Reserve(ctx, api.UploadRequest{UserID: userID, UploadKey: uploadKey, TotalSize: size})
		if rerr != nil {
			return 0, rerr
		}
		if renewed.Size >= size || renewed.Size <= 0 || !renewed.ExpiresAt.After(now) {
			return 0, nil
		}
		return size - renewed.Size, nil
	case errors.Is(err, api.ErrNotFound):
		return size, nil
	default:
		return 0, internal.StoreError(err)
	}
}

// UploadChunk stores one chunk and returns the durable session state. Opening a
// session is idempotent on (user_id, upload_key): a retry or a second instance
// continues the same session instead of creating a second one. An expired
// session is discarded (row and part objects) and the same upload_key opens a
// fresh one.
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
	if err != nil && !errors.Is(err, api.ErrNotFound) {
		return api.ChunkState{}, internal.StoreError(err)
	}
	admitted := false
	if errors.Is(err, api.ErrNotFound) {
		// Opening a session is a write path: admit before inserting the row.
		if err := t.admit(ctx, req.UserID, req.UploadKey, req.TotalSize, now); err != nil {
			return api.ChunkState{}, err
		}
		admitted = true
		session, err = t.open(ctx, req, now)
		if err != nil {
			return api.ChunkState{}, err
		}
	} else if internal.SessionExpired(session.ExpiresAt, now) {
		// Expired session: drop its row and part objects, then reopen the same
		// upload_key as a fresh session.
		if err := t.discard(ctx, session); err != nil {
			return api.ChunkState{}, err
		}
		if err := t.admit(ctx, req.UserID, req.UploadKey, req.TotalSize, now); err != nil {
			return api.ChunkState{}, err
		}
		admitted = true
		session, err = t.open(ctx, req, now)
		if err != nil {
			return api.ChunkState{}, err
		}
	}

	// A concurrent opener may have returned the winning session; validate it
	// exactly like a session found on the first read.
	if session.TotalSize != req.TotalSize {
		return api.ChunkState{}, fmt.Errorf("%w: session total_size %d, request %d",
			api.ErrInvalidInput, session.TotalSize, req.TotalSize)
	}
	if session.Status == statusComplete {
		return session, nil
	}
	if !admitted {
		if err := t.admit(ctx, req.UserID, req.UploadKey, req.TotalSize, now); err != nil {
			return api.ChunkState{}, err
		}
	}

	// A re-upload of an existing part replaces its object. The recorded size of
	// the old part is what lets MergePart correct ReceivedBytes; a legacy
	// session row without per-part sizes cannot be corrected, so refuse the
	// overwrite instead of letting the byte total drift from the object.
	if internal.HasPart(session.Parts, req.Index) {
		if _, known := session.PartSizes[req.Index]; !known {
			return api.ChunkState{}, fmt.Errorf("%w: cannot re-upload part %d: the session has no recorded size for it",
				api.ErrInvalidInput, req.Index)
		}
	}
	parts, partSizes, received := internal.MergePart(session.Parts, session.PartSizes, session.ReceivedBytes, req.Index, int64(len(req.Data)))
	if received > session.TotalSize {
		return api.ChunkState{}, fmt.Errorf("%w: received bytes %d exceed total_size %d",
			api.ErrInvalidInput, received, session.TotalSize)
	}
	if err := t.objects.Put(ctx, internal.PartKey(session.SessionID, req.Index), req.Data); err != nil {
		return api.ChunkState{}, internal.StoreError(err)
	}
	if err := t.sessions.UpdateSessionParts(ctx, session.SessionID, parts, partSizes, received, statusOpen, now); err != nil {
		return api.ChunkState{}, internal.StoreError(err)
	}
	session.Parts = parts
	session.PartSizes = partSizes
	session.ReceivedBytes = received
	session.Status = statusOpen
	return session, nil
}

// CompleteChunk joins every stored part, registers the resource once and closes
// the session. It refuses a zero total size and any session whose received
// bytes do not exactly equal its total size: tolerance is an upper bound on a
// chunk, never a licence to charge a full upload for missing bytes. A retry of
// an upload that already materialised its resource returns that resource even
// after its session has expired.
func (t *T) CompleteChunk(ctx context.Context, req api.UploadRequest) (api.Resource, error) {
	if req.UserID == "" || req.UploadKey == "" {
		return api.Resource{}, fmt.Errorf("%w: user_id and upload_key are required", api.ErrInvalidInput)
	}
	now := t.now()
	// An already registered upload is answered from its resource before any
	// expiry, completeness or quota check: a retry must stay idempotent even
	// when the session has expired or the account is now over limit. A session
	// left open by a failure after commit is healed here (status + part cleanup).
	if existing, err := t.resources.ResourceByUploadKey(ctx, req.UserID, req.UploadKey); err == nil {
		if session, sErr := t.sessions.Session(ctx, req.UserID, req.UploadKey); sErr == nil && session.Status != statusComplete {
			if uErr := t.sessions.UpdateSessionParts(ctx, session.SessionID, session.Parts, session.PartSizes, session.ReceivedBytes, statusComplete, now); uErr == nil {
				t.removeParts(ctx, session)
			}
		}
		return existing, nil
	} else if !errors.Is(err, api.ErrNotFound) {
		return api.Resource{}, internal.StoreError(err)
	}
	if req.TotalSize <= 0 {
		return api.Resource{}, fmt.Errorf("%w: total_size must be positive", api.ErrInvalidInput)
	}
	session, err := t.sessions.Session(ctx, req.UserID, req.UploadKey)
	if err != nil {
		return api.Resource{}, internal.StoreError(err)
	}
	if internal.SessionExpired(session.ExpiresAt, now) {
		// Sweep the expired session so the upload_key can be opened again.
		_ = t.discard(ctx, session)
		return api.Resource{}, fmt.Errorf("%w: chunk session expired", api.ErrNotFound)
	}
	if session.TotalSize <= 0 {
		return api.Resource{}, fmt.Errorf("%w: chunk session total_size must be positive", api.ErrInvalidInput)
	}
	if session.TotalSize != req.TotalSize {
		return api.Resource{}, fmt.Errorf("%w: session total_size %d, request %d",
			api.ErrInvalidInput, session.TotalSize, req.TotalSize)
	}
	if session.ReceivedBytes != session.TotalSize {
		return api.Resource{}, fmt.Errorf("%w: received %d of %d bytes; every chunk must be uploaded",
			api.ErrInvalidInput, session.ReceivedBytes, session.TotalSize)
	}
	// When every part has a recorded size, the per-part lengths must add up to
	// the received byte count: the counter and the sizes can never disagree.
	if len(session.Parts) > 0 && len(session.PartSizes) == len(session.Parts) {
		var sum int64
		valid := true
		for _, index := range session.Parts {
			size, ok := session.PartSizes[index]
			if !ok {
				valid = false
				break
			}
			sum += size
		}
		if valid && sum != session.ReceivedBytes {
			return api.Resource{}, fmt.Errorf("%w: part sizes sum to %d bytes, received bytes say %d",
				api.ErrInvalidInput, sum, session.ReceivedBytes)
		}
	}
	if missing := internal.MissingParts(session.Parts, session.TotalSize, t.chunkSize); len(missing) > 0 {
		return api.Resource{}, fmt.Errorf("%w: missing chunks %v", api.ErrInvalidInput, missing)
	}

	// Admission before any byte moves: Join is the point of no return. Only the
	// bytes not already covered by this upload's live reservation are new.
	if err := t.admit(ctx, req.UserID, req.UploadKey, session.TotalSize, now); err != nil {
		return api.Resource{}, err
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
	req.TotalSize = session.TotalSize
	resource, err := t.commit(ctx, req, now)
	if err != nil {
		return api.Resource{}, err
	}
	if err := t.sessions.UpdateSessionParts(ctx, session.SessionID, session.Parts, session.PartSizes, session.ReceivedBytes, statusComplete, now); err != nil {
		return api.Resource{}, internal.StoreError(err)
	}
	// The joined object is the resource; the per-part copies are garbage now.
	t.removeParts(ctx, session)
	return resource, nil
}

// Register records a direct or server-side stored resource. The same
// (user_id, upload_key) always returns the same resource row. When data is
// non-nil it is the server-supplied payload of the upload: admission runs
// before any byte moves, then the object is stored at the upload's object key
// and the single atomic commit inserts the row, moves used_bytes and consumes
// the reservation. A nil data slice is the metadata-only registration path
// (direct and store registrations where the bytes already exist).
func (t *T) Register(ctx context.Context, req api.UploadRequest, data []byte) (api.Resource, error) {
	if req.UserID == "" || req.UploadKey == "" {
		return api.Resource{}, fmt.Errorf("%w: user_id and upload_key are required", api.ErrInvalidInput)
	}
	if data != nil {
		if len(data) == 0 {
			return api.Resource{}, fmt.Errorf("%w: data must not be empty", api.ErrInvalidInput)
		}
		if req.TotalSize == 0 {
			req.TotalSize = int64(len(data))
		}
		if req.TotalSize != int64(len(data)) {
			return api.Resource{}, fmt.Errorf("%w: total_size %d does not match data size %d",
				api.ErrInvalidInput, req.TotalSize, len(data))
		}
	}
	if req.TotalSize <= 0 {
		return api.Resource{}, fmt.Errorf("%w: total_size must be positive", api.ErrInvalidInput)
	}
	if req.Mode != apiIngestDirect && req.Mode != apiIngestStore {
		return api.Resource{}, fmt.Errorf("%w: mode %q is not a registration mode", api.ErrInvalidInput, req.Mode)
	}
	now := t.now()
	if data != nil {
		return t.putBytes(ctx, req, data, now)
	}
	return t.register(ctx, req, now)
}

// register is the direct/store registration path: idempotent lookup, admission,
// then the single atomic commit.
func (t *T) register(ctx context.Context, req api.UploadRequest, now time.Time) (api.Resource, error) {
	existing, err := t.resources.ResourceByUploadKey(ctx, req.UserID, req.UploadKey)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, api.ErrNotFound) {
		return api.Resource{}, internal.StoreError(err)
	}
	if err := t.admit(ctx, req.UserID, req.UploadKey, req.TotalSize, now); err != nil {
		return api.Resource{}, err
	}
	return t.commit(ctx, req, now)
}

// putBytes is the server-supplied-bytes registration path: an existing
// resource is returned before anything is admitted or written (idempotent
// retry), admission runs before bytes move, and only then is the object stored
// and the resource committed. When the commit fails, a concurrent winner of
// the unique (user_id, upload_key) index is returned and its object is kept;
// only when no row is visible is the just-written object an orphan and removed
// best-effort.
func (t *T) putBytes(ctx context.Context, req api.UploadRequest, data []byte, now time.Time) (api.Resource, error) {
	existing, err := t.resources.ResourceByUploadKey(ctx, req.UserID, req.UploadKey)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, api.ErrNotFound) {
		return api.Resource{}, internal.StoreError(err)
	}
	if err := t.admit(ctx, req.UserID, req.UploadKey, req.TotalSize, now); err != nil {
		return api.Resource{}, err
	}
	objectKey := req.ObjectKey
	if objectKey == "" {
		objectKey = internal.ObjectKey(req.UserID, req.UploadKey)
	}
	req.ObjectKey = objectKey
	// Mint the identity before the object lands: an ID failure leaves no bytes.
	resource, err := t.newResource(req, now)
	if err != nil {
		return api.Resource{}, err
	}
	if err := t.objects.Put(ctx, objectKey, data); err != nil {
		return api.Resource{}, internal.StoreError(err)
	}
	if err := t.resources.CommitResource(ctx, resource, now); err != nil {
		// A concurrent instance may have won the unique (user_id, upload_key)
		// index: its row is the resource and the object at the upload's key is
		// the winner's too, so it is kept. Only a missing winner row makes the
		// object we just wrote an orphan; remove it best-effort.
		if winner, readErr := t.resources.ResourceByUploadKey(ctx, req.UserID, req.UploadKey); readErr == nil {
			return winner, nil
		} else if errors.Is(readErr, api.ErrNotFound) {
			_ = t.objects.Delete(ctx, objectKey)
		}
		return api.Resource{}, internal.StoreError(err)
	}
	return resource, nil
}

// newResource derives one resource row for req: the object key falls back to
// the upload's canonical key and the kind falls back to "file", so every
// ingest path names objects and rows the same way.
func (t *T) newResource(req api.UploadRequest, now time.Time) (api.Resource, error) {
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
	return api.Resource{
		ID:          id,
		UserID:      req.UserID,
		Kind:        kind,
		ObjectKey:   objectKey,
		StoredBytes: req.TotalSize,
		IngestMode:  req.Mode,
		UploadKey:   req.UploadKey,
		CreatedAt:   now,
	}, nil
}

// commit builds the resource row and performs the single atomic registration
// commit: insert resource, add used_bytes, maintain the over-limit clock and
// consume the upload's reservation. A concurrent winner is read back so the
// loser of the unique (user_id, upload_key) index never reports a failure.
func (t *T) commit(ctx context.Context, req api.UploadRequest, now time.Time) (api.Resource, error) {
	resource, err := t.newResource(req, now)
	if err != nil {
		return api.Resource{}, err
	}
	if err := t.resources.CommitResource(ctx, resource, now); err != nil {
		// A concurrent instance may have won the unique (user_id, upload_key)
		// index; its transaction committed and ours rolled back completely
		// (usage and reservation untouched), so return the winner's row.
		if winner, readErr := t.resources.ResourceByUploadKey(ctx, req.UserID, req.UploadKey); readErr == nil {
			return winner, nil
		}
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

// discard deletes an expired session row and (best effort) its part objects so
// the upload_key can be opened again and abandoned chunks do not leak.
func (t *T) discard(ctx context.Context, session api.ChunkState) error {
	if err := t.sessions.DeleteSession(ctx, session.SessionID); err != nil {
		return internal.StoreError(err)
	}
	t.removeParts(ctx, session)
	return nil
}

// removeParts drops the chunk objects of a session. It is best effort: the
// joined object (or the deleted session row) is already the durable fact.
func (t *T) removeParts(ctx context.Context, session api.ChunkState) {
	for _, index := range session.Parts {
		_ = t.objects.Delete(ctx, internal.PartKey(session.SessionID, index))
	}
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
