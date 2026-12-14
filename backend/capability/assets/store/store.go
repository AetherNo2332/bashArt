// Package store is the SQL persistence adapter of capability/assets. It owns the
// only write path to the resources, sessions, outbox and catalog tables, and it
// speaks a narrow DB port so every statement is testable without a live
// database. Object-storage drivers (local/S3/COS/Qiniu/Volcengine) live in
// cmd/infra because they are process adapters, not row adapters.
package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/store/internal/query"
)

// Dialect selects SQL placeholder and literal rules.
type Dialect string

const (
	Postgres Dialect = "postgres"
	SQLite   Dialect = "sqlite"
)

// Rows is the narrow read port (satisfied by *sql.Rows).
type Rows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
	Close() error
}

// DB is the narrow persistence port. A fake with two methods can exercise every
// SQL branch of this package.
type DB interface {
	Exec(ctx context.Context, statement string, args ...any) (int64, error)
	Query(ctx context.Context, statement string, args ...any) (Rows, error)
}

// Deps is the store's complete dependency statement.
type Deps struct {
	DB      DB
	Dialect Dialect
	Now     func() time.Time
}

// S implements api.Store and api.Reservations over one DB port.
type S struct {
	db      DB
	dialect Dialect
	now     func() time.Time
}

// ErrMissingDB is returned when the store is built without a database port.
var ErrMissingDB = errors.New("assets/store: Deps.DB is required")

// New validates the port and freezes the dialect.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, ErrMissingDB
	}
	dialect := deps.Dialect
	if dialect == "" {
		dialect = Postgres
	}
	if dialect != Postgres && dialect != SQLite {
		return nil, ErrMissingDB
	}
	now := deps.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &S{db: deps.DB, dialect: dialect, now: now}, nil
}

func (s *S) exec(ctx context.Context, statement string, args ...any) (int64, error) {
	return s.db.Exec(ctx, query.Rebind(statement, string(s.dialect)), args...)
}

func (s *S) rows(ctx context.Context, statement string, args ...any) (Rows, error) {
	return s.db.Query(ctx, query.Rebind(statement, string(s.dialect)), args...)
}

// nullableTS writes a NULL for the zero time (lease columns are nullable).
func nullableTS(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return query.Timestamp(t)
}

// ---------------------------------------------------------------- resources

// InsertResource appends one resource row.
func (s *S) InsertResource(ctx context.Context, r api.Resource) error {
	_, err := s.exec(ctx, insertResourceSQL,
		r.ID, r.UserID, r.Kind, r.ObjectKey, r.StoredBytes, r.IngestMode,
		r.PlaybackStatus, r.PlaybackObjectKey, "", r.UploadKey,
		query.Timestamp(r.CreatedAt), query.Timestamp(r.CreatedAt),
	)
	return err
}

// Resource reads one resource owned by userID.
func (s *S) Resource(ctx context.Context, userID, resourceID string) (api.Resource, error) {
	return s.oneResource(ctx, selectResourceByIDSQL, userID, resourceID)
}

// ResourceByUploadKey reads the resource of an upload identity.
func (s *S) ResourceByUploadKey(ctx context.Context, userID, uploadKey string) (api.Resource, error) {
	return s.oneResource(ctx, selectResourceByUploadKeySQL, userID, uploadKey)
}

func (s *S) oneResource(ctx context.Context, statement string, args ...any) (api.Resource, error) {
	rows, err := s.rows(ctx, statement, args...)
	if err != nil {
		return api.Resource{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.Resource{}, err
		}
		return api.Resource{}, api.ErrNotFound
	}
	return scanResource(rows)
}

// DeleteResourceRow removes one resource row.
func (s *S) DeleteResourceRow(ctx context.Context, resourceID string) error {
	_, err := s.exec(ctx, deleteResourceSQL, resourceID)
	return err
}

// CommitUsage moves the account's used counter and starts the over-limit clock
// on the first breach.
func (s *S) CommitUsage(ctx context.Context, userID string, size int64, now time.Time) (time.Time, error) {
	ts := query.Timestamp(now)
	if _, err := s.exec(ctx, upsertUsageSQL, userID, size, ts, size, ts); err != nil {
		return time.Time{}, err
	}
	if _, err := s.exec(ctx, markOverLimitSQL, ts, userID, userID); err != nil {
		return time.Time{}, err
	}
	rows, err := s.rows(ctx, selectOverSinceSQL, userID)
	if err != nil {
		return time.Time{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		return time.Time{}, nil
	}
	var raw string
	if err := rows.Scan(&raw); err != nil {
		return time.Time{}, err
	}
	return query.ParseTimestamp(raw)
}

// ----------------------------------------------------------------- sessions

// Session reads the chunk session of an upload identity.
func (s *S) Session(ctx context.Context, userID, uploadKey string) (api.ChunkState, error) {
	rows, err := s.rows(ctx, selectSessionSQL, userID, uploadKey)
	if err != nil {
		return api.ChunkState{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.ChunkState{}, err
		}
		return api.ChunkState{}, api.ErrNotFound
	}
	var (
		state    api.ChunkState
		partsRaw string
		expires  string
	)
	if err := rows.Scan(&state.SessionID, &state.UserID, &state.UploadKey, &state.TotalSize,
		&state.ChunkSize, &state.Status, &partsRaw, &expires); err != nil {
		return api.ChunkState{}, err
	}
	parts, received, err := query.DecodeParts(partsRaw)
	if err != nil {
		return api.ChunkState{}, err
	}
	state.Parts = parts
	state.ReceivedBytes = received
	state.ExpiresAt, err = query.ParseTimestamp(expires)
	if err != nil {
		return api.ChunkState{}, err
	}
	return state, nil
}

// InsertSession appends one chunk session. The session row is born now; only its
// expiry belongs to the caller.
func (s *S) InsertSession(ctx context.Context, state api.ChunkState) error {
	parts, err := query.PartsJSON(state.Parts, state.ReceivedBytes)
	if err != nil {
		return err
	}
	born := query.Timestamp(s.now())
	_, err = s.exec(ctx, insertSessionSQL,
		state.SessionID, state.UserID, state.UploadKey, state.TotalSize, state.ChunkSize,
		state.Status, parts, query.Timestamp(state.ExpiresAt), born, born,
	)
	return err
}

// UpdateSessionParts rewrites the parts document and the status.
func (s *S) UpdateSessionParts(ctx context.Context, sessionID string, parts []int32, receivedBytes int64, status string, now time.Time) error {
	doc, err := query.PartsJSON(parts, receivedBytes)
	if err != nil {
		return err
	}
	_, err = s.exec(ctx, updateSessionPartsSQL, doc, status, query.Timestamp(now), sessionID)
	return err
}

// ActiveSessionCount counts the live sessions of one user.
func (s *S) ActiveSessionCount(ctx context.Context, userID string, now time.Time) (int, error) {
	rows, err := s.rows(ctx, countSessionsSQL, userID, query.Timestamp(now))
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, rows.Err()
	}
	var count int
	if err := rows.Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

// ----------------------------------------------------------- deletion outbox

// FailDeletionJob upserts the failed outbox record of one resource.
func (s *S) FailDeletionJob(ctx context.Context, job api.DeletionJob) error {
	ts := query.Timestamp(s.now())
	_, err := s.exec(ctx, upsertDeletionJobSQL,
		job.ID, job.ResourceID, job.UserID, job.ObjectKey, job.Status, job.Attempts,
		query.Timestamp(job.NextAttemptAt), job.LastError, ts, ts,
	)
	return err
}

// DoneDeletionJob marks the outbox record of a resource done.
func (s *S) DoneDeletionJob(ctx context.Context, resourceID string) error {
	_, err := s.exec(ctx, doneDeletionJobSQL, query.Timestamp(s.now()), resourceID)
	return err
}

// ClaimDeletionJobs leases the due jobs to one owner.
func (s *S) ClaimDeletionJobs(ctx context.Context, owner string, now time.Time, limit int, lease time.Duration) ([]api.DeletionJob, error) {
	nowTS := query.Timestamp(now)
	if _, err := s.exec(ctx, claimDeletionJobsSQL, owner, query.Timestamp(now.Add(lease)), nowTS, nowTS, nowTS, limit); err != nil {
		return nil, err
	}
	return s.claimedJobs(ctx, selectClaimedDeletionJobsSQL, owner, limit)
}

func (s *S) claimedJobs(ctx context.Context, statement, owner string, limit int) ([]api.DeletionJob, error) {
	rows, err := s.rows(ctx, statement, owner, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.DeletionJob
	for rows.Next() {
		var (
			job                api.DeletionJob
			next, leaseExpires string
		)
		if err := rows.Scan(&job.ID, &job.ResourceID, &job.UserID, &job.ObjectKey, &job.Status,
			&job.Attempts, &job.LeaseOwner, &leaseExpires, &next, &job.LastError); err != nil {
			return nil, err
		}
		if job.NextAttemptAt, err = query.ParseTimestamp(next); err != nil {
			return nil, err
		}
		if job.LeaseExpiresAt, err = query.ParseTimestamp(leaseExpires); err != nil {
			return nil, err
		}
		out = append(out, job)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// ------------------------------------------------------------ offload outbox

// EnqueueOffloadJob appends one offload outbox row.
func (s *S) EnqueueOffloadJob(ctx context.Context, job api.OffloadJob) error {
	ts := query.Timestamp(s.now())
	_, err := s.exec(ctx, insertOffloadJobSQL,
		job.ID, job.ResourceID, job.UserID, job.LocalPath, job.Status, job.Attempts,
		nullableTS(job.LeaseExpiresAt), query.Timestamp(job.NextAttemptAt), job.LastError, ts, ts,
	)
	return err
}

// ClaimOffloadJobs leases the due offload jobs to one owner.
func (s *S) ClaimOffloadJobs(ctx context.Context, owner string, now time.Time, limit int, lease time.Duration) ([]api.OffloadJob, error) {
	nowTS := query.Timestamp(now)
	if _, err := s.exec(ctx, claimOffloadJobsSQL, owner, query.Timestamp(now.Add(lease)), nowTS, nowTS, nowTS, limit); err != nil {
		return nil, err
	}
	rows, err := s.rows(ctx, selectClaimedOffloadJobsSQL, owner, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.OffloadJob
	for rows.Next() {
		var (
			job                api.OffloadJob
			next, leaseExpires string
		)
		if err := rows.Scan(&job.ID, &job.ResourceID, &job.UserID, &job.LocalPath, &job.Status,
			&job.Attempts, &job.LeaseOwner, &leaseExpires, &next, &job.LastError); err != nil {
			return nil, err
		}
		if job.NextAttemptAt, err = query.ParseTimestamp(next); err != nil {
			return nil, err
		}
		if job.LeaseExpiresAt, err = query.ParseTimestamp(leaseExpires); err != nil {
			return nil, err
		}
		out = append(out, job)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// FinishOffloadJob closes one offload job. next_attempt_at is NOT NULL, so a
// zero next time (the terminal "removed" close) is stamped with the close
// instant; the row is never claimable again because its status is terminal.
func (s *S) FinishOffloadJob(ctx context.Context, id, status, lastError string, attempts int, next time.Time) error {
	now := s.now()
	nextAt := next
	if nextAt.IsZero() {
		nextAt = now
	}
	_, err := s.exec(ctx, finishOffloadJobSQL, status, lastError, attempts, query.Timestamp(nextAt), query.Timestamp(now), id)
	return err
}

// ------------------------------------------------------------------- catalog

// InsertAsset appends one asset row.
func (s *S) InsertAsset(ctx context.Context, a api.Asset) error {
	ts := query.Timestamp(a.CreatedAt)
	_, err := s.exec(ctx, insertAssetSQL, a.ID, a.OwnerUserID, a.FolderID, a.Name, a.Kind, a.Status, ts, ts)
	return err
}

// Asset reads one asset row.
func (s *S) Asset(ctx context.Context, assetID string) (api.Asset, error) {
	rows, err := s.rows(ctx, selectAssetSQL, assetID)
	if err != nil {
		return api.Asset{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.Asset{}, err
		}
		return api.Asset{}, api.ErrNotFound
	}
	var (
		asset   api.Asset
		created string
	)
	if err := rows.Scan(&asset.ID, &asset.OwnerUserID, &asset.FolderID, &asset.Name, &asset.Kind, &asset.Status, &created); err != nil {
		return api.Asset{}, err
	}
	asset.CreatedAt, err = query.ParseTimestamp(created)
	return asset, err
}

// AssetVersion reads one version of an asset.
func (s *S) AssetVersion(ctx context.Context, assetID string, version int32) (api.AssetVersion, error) {
	rows, err := s.rows(ctx, selectAssetVersionSQL, assetID, version)
	if err != nil {
		return api.AssetVersion{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.AssetVersion{}, err
		}
		return api.AssetVersion{}, api.ErrNotFound
	}
	var (
		out     api.AssetVersion
		created string
	)
	if err := rows.Scan(&out.ID, &out.AssetID, &out.Version, &out.ResourceID, &created); err != nil {
		return api.AssetVersion{}, err
	}
	out.CreatedAt, err = query.ParseTimestamp(created)
	return out, err
}

// Representations lists the derivatives of one version.
func (s *S) Representations(ctx context.Context, versionID string) ([]api.AssetRepresentation, error) {
	rows, err := s.rows(ctx, selectRepresentationsSQL, versionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.AssetRepresentation
	for rows.Next() {
		var (
			rep     api.AssetRepresentation
			created string
		)
		if err := rows.Scan(&rep.ID, &rep.AssetVersionID, &rep.Kind, &rep.ResourceID, &created); err != nil {
			return nil, err
		}
		rep.CreatedAt, err = query.ParseTimestamp(created)
		if err != nil {
			return nil, err
		}
		out = append(out, rep)
	}
	return out, rows.Err()
}

// AssetFolder reads one folder row.
func (s *S) AssetFolder(ctx context.Context, folderID string) (api.AssetFolder, error) {
	rows, err := s.rows(ctx, selectAssetFolderSQL, folderID)
	if err != nil {
		return api.AssetFolder{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.AssetFolder{}, err
		}
		return api.AssetFolder{}, api.ErrNotFound
	}
	var (
		folder  api.AssetFolder
		created string
	)
	if err := rows.Scan(&folder.ID, &folder.OwnerUserID, &folder.ParentID, &folder.Name, &created); err != nil {
		return api.AssetFolder{}, err
	}
	folder.CreatedAt, err = query.ParseTimestamp(created)
	return folder, err
}

// ------------------------------------------------------------------ quota rows

// Insert records one upload reservation.
func (s *S) Insert(ctx context.Context, r api.Reservation) error {
	_, err := s.exec(ctx, insertReservationSQL, r.ID, r.UserID, r.Size, r.Day,
		query.Timestamp(r.ExpiresAt), query.Timestamp(r.CreatedAt))
	return err
}

// Usage sums the live reservations of a user: capacity across every day, and
// the day's own total for the upload budget.
func (s *S) Usage(ctx context.Context, userID, day string, now time.Time) (int64, int64, error) {
	nowTS := query.Timestamp(now)
	rows, err := s.rows(ctx, selectUsageSQL, nowTS, nowTS, day, userID)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, 0, rows.Err()
	}
	var capacity, daily int64
	if err := rows.Scan(&capacity, &daily); err != nil {
		return 0, 0, err
	}
	return capacity, daily, nil
}

// State reads the used/granted counters and the over-limit start.
func (s *S) State(ctx context.Context, userID string) (int64, int64, time.Time, error) {
	rows, err := s.rows(ctx, selectStateSQL, userID, userID, userID)
	if err != nil {
		return 0, 0, time.Time{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, 0, time.Time{}, rows.Err()
	}
	var (
		used, granted int64
		overSince     string
	)
	if err := rows.Scan(&used, &granted, &overSince); err != nil {
		return 0, 0, time.Time{}, err
	}
	parsed, err := query.ParseTimestamp(overSince)
	return used, granted, parsed, err
}

func scanResource(rows Rows) (api.Resource, error) {
	var (
		r                  api.Resource
		thumbnail, created string
	)
	if err := rows.Scan(&r.ID, &r.UserID, &r.Kind, &r.ObjectKey, &r.StoredBytes, &r.IngestMode,
		&r.PlaybackStatus, &r.PlaybackObjectKey, &thumbnail, &r.UploadKey, &created); err != nil {
		return api.Resource{}, err
	}
	parsed, err := query.ParseTimestamp(created)
	if err != nil {
		return api.Resource{}, err
	}
	r.CreatedAt = parsed
	return r, nil
}

// sqlDB adapts *sql.DB to the DB port. Drivers are registered by cmd/, never here.
type sqlDB struct {
	conn *sql.DB
}

// WrapSQL adapts a standard library connection pool to the store port.
func WrapSQL(conn *sql.DB, dialect Dialect) DB { return &sqlDB{conn: conn} }

func (s *sqlDB) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	res, err := s.conn.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *sqlDB) Query(ctx context.Context, statement string, args ...any) (Rows, error) {
	return s.conn.QueryContext(ctx, statement, args...)
}
