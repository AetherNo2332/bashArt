// Package store is the SQL persistence adapter of capability/assets. It owns the
// only write path to the resources, sessions, outbox and catalog tables, and it
// speaks a narrow DB port so every statement is testable without a live
// database. Object-storage drivers (local/S3/COS/Qiniu/Volcengine) live in
// cmd/infra because they are process adapters, not row adapters.
package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/store/internal/query"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
)

// Rows is the neutral row cursor (satisfied by *sql.Rows).
type Rows = tx.Rows

// Transactions are expressed through tx.DB.Atomic: the adapter owns commit and
// rollback, while the callback sees only tx.Tx. Transaction tokens never leave
// store/; a capability invariant is one atomic store call (CommitResource,
// DeleteResourceRowThen, Release, Grant), never a Begin/Commit sequence in
// domain code.

// Deps is the store's complete dependency statement.
type Deps struct {
	DB  tx.DB
	Now func() time.Time
}

// S implements api.Store and api.Reservations over one DB port.
type S struct {
	db  tx.DB
	now func() time.Time
}

// ErrMissingDB is returned when the store is built without a database port.
var ErrMissingDB = errors.New("assets/store: Deps.DB is required")

// New validates the port. The dialect is frozen by the injected sqldb handle
// (foundation/sqldb.Open), not stored here.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, ErrMissingDB
	}
	now := deps.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &S{db: deps.DB, now: now}, nil
}

func (s *S) exec(ctx context.Context, statement string, args ...any) (int64, error) {
	return s.db.Exec(ctx, statement, args...)
}

func (s *S) rows(ctx context.Context, statement string, args ...any) (Rows, error) {
	return s.db.Query(ctx, statement, args...)
}

func (s *S) txExec(ctx context.Context, tx tx.Tx, statement string, args ...any) (int64, error) {
	return tx.Exec(ctx, statement, args...)
}

func (s *S) txRows(ctx context.Context, tx tx.Tx, statement string, args ...any) (Rows, error) {
	return tx.Query(ctx, statement, args...)
}

// nullableTS writes a NULL for the zero time (lease columns are nullable).
func nullableTS(t time.Time) any {
	return sqldb.NullableTime(t)
}

// ---------------------------------------------------------------- resources

// Storage location values stored in resources.storage_location. The root assets
// package exports the same values (StorageLocationLocal / StorageLocationObject);
// store repeats the literals so the persistence adapter stays a leaf.
const (
	storageLocationLocal         = "local"
	storageLocationObjectStorage = "object_storage"
)

// locationOf normalises the location of a resource being inserted: a zero value
// is the local store, the location every ingest path starts in.
func locationOf(location string) string {
	if location == "" {
		return storageLocationLocal
	}
	return location
}

// InsertResource appends one resource row.
func (s *S) InsertResource(ctx context.Context, r api.Resource) error {
	_, err := s.exec(ctx, insertResourceSQL,
		r.ID, r.UserID, r.Kind, r.ObjectKey, r.StoredBytes, r.IngestMode,
		r.PlaybackStatus, r.PlaybackObjectKey, "", r.UploadKey,
		query.Timestamp(r.CreatedAt), query.Timestamp(r.CreatedAt), locationOf(r.StorageLocation),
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

// ResourceByID reads one resource by its own identity, with no owner filter.
func (s *S) ResourceByID(ctx context.Context, resourceID string) (api.Resource, error) {
	return s.oneResource(ctx, adminResourceByIDSQL, resourceID)
}

// ListResourcesAdmin applies the resource filter and returns one ordered page.
// The default order is created_at DESC, id DESC. State selects active/trashed
// rows, Scopes requires every opaque ownership scope, and Sort is restricted to
// the portable whitelist. An empty result is a non-nil empty slice.
func (s *S) ListResourcesAdmin(ctx context.Context, filter api.AdminResourceFilter) (api.AdminResourcePage, error) {
	order, err := resourceOrderSQL(filter.Sort)
	if err != nil {
		return api.AdminResourcePage{}, err
	}
	page, pageSize := normalizeAdminPage(filter.Page, filter.PageSize)
	where, args, err := adminResourceWhere(filter)
	if err != nil {
		return api.AdminResourcePage{}, err
	}

	countRows, err := s.rows(ctx, adminResourceCountSQL+where, args...)
	if err != nil {
		return api.AdminResourcePage{}, err
	}
	var total int64
	if countRows.Next() {
		if err := countRows.Scan(&total); err != nil {
			_ = countRows.Close()
			return api.AdminResourcePage{}, err
		}
	}
	if err := countRows.Err(); err != nil {
		_ = countRows.Close()
		return api.AdminResourcePage{}, err
	}
	_ = countRows.Close()

	listArgs := make([]any, 0, len(args)+2)
	listArgs = append(listArgs, args...)
	listArgs = append(listArgs, pageSize, (page-1)*pageSize)
	rows, err := s.rows(ctx, adminResourceListSQL+where+" "+order, listArgs...)
	if err != nil {
		return api.AdminResourcePage{}, err
	}
	defer rows.Close()
	items := make([]api.Resource, 0)
	for rows.Next() {
		r, err := scanResource(rows)
		if err != nil {
			return api.AdminResourcePage{}, err
		}
		items = append(items, r)
	}
	if err := rows.Err(); err != nil {
		return api.AdminResourcePage{}, err
	}
	return api.AdminResourcePage{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

// resourceOrderSQL maps a sort token to its portable ORDER BY clause. The
// whitelist is closed: an unknown sort is ErrInvalidInput, never interpolated.
func resourceOrderSQL(sort string) (string, error) {
	switch sort {
	case "", api.SortCreatedAtDesc:
		return resourceOrderCreatedDescSQL, nil
	case api.SortCreatedAtAsc:
		return resourceOrderCreatedAscSQL, nil
	case api.SortStoredBytesDesc:
		return resourceOrderBytesDescSQL, nil
	case api.SortStoredBytesAsc:
		return resourceOrderBytesAscSQL, nil
	default:
		return "", fmt.Errorf("%w: unknown resource sort %q", api.ErrInvalidInput, sort)
	}
}

// assetFolderOrderSQL maps a folder sort token to its portable ORDER BY clause.
func assetFolderOrderSQL(sort string) (string, error) {
	switch sort {
	case "", api.SortCreatedAtDesc:
		return assetFolderOrderCreatedDescSQL, nil
	case api.SortCreatedAtAsc:
		return assetFolderOrderCreatedAscSQL, nil
	case api.SortNameAsc:
		return assetFolderOrderNameAscSQL, nil
	case api.SortNameDesc:
		return assetFolderOrderNameDescSQL, nil
	default:
		return "", fmt.Errorf("%w: unknown folder sort %q", api.ErrInvalidInput, sort)
	}
}

// validateScope validates the opaque scope token shape. assets never interprets
// what a "project" or "canvas" is; it only keeps the ledger key unambiguous.
func validateScope(scope api.ResourceScope) (api.ResourceScope, error) {
	scope.Type = strings.TrimSpace(scope.Type)
	scope.ID = strings.TrimSpace(scope.ID)
	if scope.Type == "" || scope.ID == "" {
		return api.ResourceScope{}, fmt.Errorf("%w: scope_type and scope_id are required", api.ErrInvalidInput)
	}
	if len(scope.Type) > 32 {
		return api.ResourceScope{}, fmt.Errorf("%w: scope_type is longer than 32 bytes", api.ErrInvalidInput)
	}
	for i := 0; i < len(scope.Type); i++ {
		c := scope.Type[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			continue
		}
		return api.ResourceScope{}, fmt.Errorf("%w: scope_type must match [a-z0-9_-]{1,32}", api.ErrInvalidInput)
	}
	if len(scope.ID) > 128 {
		return api.ResourceScope{}, fmt.Errorf("%w: scope_id is longer than 128 bytes", api.ErrInvalidInput)
	}
	for i := 0; i < len(scope.ID); i++ {
		c := scope.ID[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
			continue
		}
		return api.ResourceScope{}, fmt.Errorf("%w: scope_id must match [A-Za-z0-9._-]{1,128}", api.ErrInvalidInput)
	}
	return scope, nil
}

// scopeKindFor returns the reserved ledger kind of one scope binding.
func scopeKindFor(scope api.ResourceScope) string {
	return "scope:" + scope.Type + ":" + scope.ID
}

// scopeRefIDFor returns the reserved ledger ref_id of one (scope, resource)
// binding; the resource id in the key lets one scope own many resources.
func scopeRefIDFor(scope api.ResourceScope, resourceID string) string {
	return scopeKindFor(scope) + ":" + resourceID
}

// AdminStorageStats aggregates the resources totals, the per-kind and
// per-location breakdowns, the pending/failed offload count and the failed
// deletion count. Empty breakdowns are non-nil empty slices.
func (s *S) AdminStorageStats(ctx context.Context) (api.AdminStorageStats, error) {
	stats := api.AdminStorageStats{
		ByKind:     []api.AdminResourceStat{},
		ByLocation: []api.AdminResourceStat{},
	}

	totalRows, err := s.rows(ctx, adminResourceTotalsSQL)
	if err != nil {
		return api.AdminStorageStats{}, err
	}
	if totalRows.Next() {
		if err := totalRows.Scan(&stats.TotalResources, &stats.TotalStoredBytes); err != nil {
			_ = totalRows.Close()
			return api.AdminStorageStats{}, err
		}
	}
	if err := totalRows.Err(); err != nil {
		_ = totalRows.Close()
		return api.AdminStorageStats{}, err
	}
	_ = totalRows.Close()

	kindRows, err := s.rows(ctx, adminResourceByKindSQL)
	if err != nil {
		return api.AdminStorageStats{}, err
	}
	for kindRows.Next() {
		var stat api.AdminResourceStat
		if err := kindRows.Scan(&stat.Key, &stat.Resources, &stat.StoredBytes); err != nil {
			_ = kindRows.Close()
			return api.AdminStorageStats{}, err
		}
		stats.ByKind = append(stats.ByKind, stat)
	}
	if err := kindRows.Err(); err != nil {
		_ = kindRows.Close()
		return api.AdminStorageStats{}, err
	}
	_ = kindRows.Close()

	locationRows, err := s.rows(ctx, adminResourceByLocationSQL)
	if err != nil {
		return api.AdminStorageStats{}, err
	}
	for locationRows.Next() {
		var stat api.AdminResourceStat
		if err := locationRows.Scan(&stat.Key, &stat.Resources, &stat.StoredBytes); err != nil {
			_ = locationRows.Close()
			return api.AdminStorageStats{}, err
		}
		stats.ByLocation = append(stats.ByLocation, stat)
	}
	if err := locationRows.Err(); err != nil {
		_ = locationRows.Close()
		return api.AdminStorageStats{}, err
	}
	_ = locationRows.Close()

	pendingRows, err := s.rows(ctx, adminPendingOffloadSQL)
	if err != nil {
		return api.AdminStorageStats{}, err
	}
	if pendingRows.Next() {
		if err := pendingRows.Scan(&stats.PendingOffload); err != nil {
			_ = pendingRows.Close()
			return api.AdminStorageStats{}, err
		}
	}
	if err := pendingRows.Err(); err != nil {
		_ = pendingRows.Close()
		return api.AdminStorageStats{}, err
	}
	_ = pendingRows.Close()

	failedRows, err := s.rows(ctx, adminFailedDeletionSQL)
	if err != nil {
		return api.AdminStorageStats{}, err
	}
	if failedRows.Next() {
		if err := failedRows.Scan(&stats.FailedDeletion); err != nil {
			_ = failedRows.Close()
			return api.AdminStorageStats{}, err
		}
	}
	if err := failedRows.Err(); err != nil {
		_ = failedRows.Close()
		return api.AdminStorageStats{}, err
	}
	_ = failedRows.Close()

	return stats, nil
}

// normalizeAdminPage clamps the admin listing page and page size to the wire
// contract: page >= 1, page_size 1..100 (default 20).
func normalizeAdminPage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize
}

// adminResourceWhere assembles the optional filter clause. Empty fields match
// everything; keyword matches the resource id or object key as a substring;
// each scope requires a matching ownership binding row in the capability's
// reference ledger (kind = "scope:<type>:<id>").
func adminResourceWhere(filter api.AdminResourceFilter) (string, []any, error) {
	var clauses []string
	var args []any
	if filter.UserID != "" {
		clauses = append(clauses, "user_id = ?")
		args = append(args, filter.UserID)
	}
	if filter.Kind != "" {
		clauses = append(clauses, "kind = ?")
		args = append(args, filter.Kind)
	}
	if filter.Location != "" {
		clauses = append(clauses, "storage_location = ?")
		args = append(args, filter.Location)
	}
	switch filter.State {
	case "":
	case api.ResourceStateActive:
		clauses = append(clauses, "delete_sealed_at = ''")
	case api.ResourceStateTrashed:
		clauses = append(clauses, "delete_sealed_at <> ''")
	default:
		return "", nil, fmt.Errorf("%w: unknown resource state %q", api.ErrInvalidInput, filter.State)
	}
	for _, raw := range filter.Scopes {
		scope, err := validateScope(raw)
		if err != nil {
			return "", nil, err
		}
		clauses = append(clauses, `EXISTS (SELECT 1 FROM asset_references ar
	WHERE ar.resource_id = resources.id AND ar.owner_user_id = resources.user_id AND ar.kind = ?)`)
		args = append(args, scopeKindFor(scope))
	}
	if filter.Keyword != "" {
		clauses = append(clauses, "(id LIKE ? ESCAPE '\\' OR object_key LIKE ? ESCAPE '\\')")
		like := "%" + sqldb.EscapeLike(filter.Keyword) + "%"
		args = append(args, like, like)
	}
	if len(clauses) == 0 {
		return "", args, nil
	}
	return " WHERE " + strings.Join(clauses, " AND "), args, nil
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

// DeleteResourceRow removes one resource row and reclaims its stored bytes in
// the same transaction. When the account is back within its effective grant the
// over-limit clock is cleared, so a user who deletes files can write again. A
// missing row (already deleted, or a retried outbox job) is a no-op and never
// reclaims twice.
func (s *S) DeleteResourceRow(ctx context.Context, resourceID string) error {
	return s.DeleteResourceRowThen(ctx, resourceID, nil)
}

// DeleteResourceRowThen is DeleteResourceRow with a governance callback run as
// the last step of the same transaction, and only when a row was actually
// deleted. A missing row — already deleted, or a retried outbox job — is a
// no-op that never calls the callback, so a retry cannot write a second audit
// row. A callback error rolls the row deletion and the usage reclaim back.
func (s *S) DeleteResourceRowThen(ctx context.Context, resourceID string, then func(tx.Tx) error) error {
	return s.db.Atomic(ctx, func(tx tx.Tx) error {
		rows, err := s.txRows(ctx, tx, selectResourceForDeleteSQL, resourceID)
		if err != nil {
			return err
		}
		var (
			userID string
			stored int64
			found  bool
		)
		if rows.Next() {
			if err := rows.Scan(&userID, &stored); err != nil {
				_ = rows.Close()
				return err
			}
			found = true
		}
		scanErr := rows.Err()
		if closeErr := rows.Close(); scanErr == nil {
			scanErr = closeErr
		}
		if scanErr != nil {
			return scanErr
		}
		if !found {
			return nil
		}
		deleted, err := s.txExec(ctx, tx, deleteResourceSQL, resourceID)
		if err != nil {
			return err
		}
		if deleted == 0 {
			// A concurrent deleter removed the row between our read and this
			// delete: it owns the reclaim, so this transaction must not subtract
			// the bytes a second time.
			return nil
		}
		// Scope bindings are ownership index rows, not content references; they
		// go with the resource row once it is actually deleted.
		if _, err := s.txExec(ctx, tx, deleteScopeReferencesForResourceSQL, resourceID); err != nil {
			return err
		}
		ts := query.Timestamp(s.now())
		if _, err := s.txExec(ctx, tx, reclaimUsageSQL, stored, stored, ts, userID); err != nil {
			return err
		}
		if _, err := s.txExec(ctx, tx, clearOverLimitSQL, ts, userID, api.DefaultStorageGrantBytes, userID, api.DefaultStorageGrantBytes); err != nil {
			return err
		}
		if then != nil {
			return then(tx)
		}
		return nil
	})
}

// CommitResource is the single atomic registration commit: the resource row,
// the used_bytes increment, the over-limit clock and the consumption of the
// upload's reservation land together or not at all. A unique
// (user_id, upload_key) conflict rolls the whole transaction back, so the loser
// of a concurrent registration can read the winner's row without double
// charging usage or leaving the reservation consumed.
func (s *S) CommitResource(ctx context.Context, r api.Resource, now time.Time) error {
	ts := query.Timestamp(now)
	return s.db.Atomic(ctx, func(tx tx.Tx) error {
		if _, err := s.txExec(ctx, tx, insertResourceSQL,
			r.ID, r.UserID, r.Kind, r.ObjectKey, r.StoredBytes, r.IngestMode,
			r.PlaybackStatus, r.PlaybackObjectKey, "", r.UploadKey, ts, ts, locationOf(r.StorageLocation)); err != nil {
			return err
		}
		if _, err := s.txExec(ctx, tx, upsertUsageSQL, r.UserID, r.StoredBytes, ts, r.StoredBytes, ts); err != nil {
			return err
		}
		if _, err := s.txExec(ctx, tx, markOverLimitSQL, ts, r.UserID, api.DefaultStorageGrantBytes, r.UserID, api.DefaultStorageGrantBytes); err != nil {
			return err
		}
		// A commit can also bring the account back within a raised grant with a
		// stale clock; clear it under the same rule the delete path uses.
		if _, err := s.txExec(ctx, tx, clearOverLimitSQL, ts, r.UserID, api.DefaultStorageGrantBytes, r.UserID, api.DefaultStorageGrantBytes); err != nil {
			return err
		}
		if r.UploadKey != "" {
			if _, err := s.txExec(ctx, tx, deleteReservationSQL, r.UserID, r.UploadKey); err != nil {
				return err
			}
		}
		return nil
	})
}

// CommitUsage moves the account's used counter and starts the over-limit clock
// on the first breach. It is the primitive without a resource row (kept for
// callers that already own the transaction boundary); registration uses
// CommitResource so the row and the counter can never diverge.
func (s *S) CommitUsage(ctx context.Context, userID string, size int64, now time.Time) (time.Time, error) {
	ts := query.Timestamp(now)
	if _, err := s.exec(ctx, upsertUsageSQL, userID, size, ts, size, ts); err != nil {
		return time.Time{}, err
	}
	if _, err := s.exec(ctx, markOverLimitSQL, ts, userID, api.DefaultStorageGrantBytes, userID, api.DefaultStorageGrantBytes); err != nil {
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

// UpdateResourceProbe writes one probe verdict back to the resource row. The
// row must still exist: a resource deleted while its bytes were being probed is
// reported as ErrNotFound so the backfill does not count it as updated.
func (s *S) UpdateResourceProbe(ctx context.Context, r api.Resource) error {
	updated, err := s.exec(ctx, updateResourceProbeSQL,
		r.Container, r.VideoCodec, r.AudioCodec, r.Width, r.Height, r.DurationMillis,
		boolInt(r.FastStart), boolInt(r.NeedsTranscode),
		query.Timestamp(r.ProbedAt), r.ProbeError, query.Timestamp(s.now()), r.ID,
	)
	if err != nil {
		return err
	}
	if updated == 0 {
		return api.ErrNotFound
	}
	return nil
}

// ListProbeCandidates returns up to limit video/image resources (ordered by id,
// strictly after afterID) whose bytes were never probed (probed_at is empty) and
// whose object key is known.
func (s *S) ListProbeCandidates(ctx context.Context, afterID string, limit int) ([]api.Resource, error) {
	rows, err := s.rows(ctx, selectProbeCandidatesSQL, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.Resource
	for rows.Next() {
		r, err := scanResource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SwitchResourceToObjectStorage switches a local resource to object storage only
// when the row still points at expectedObjectKey. It drops the local-only
// playback copy, mirroring the rule that a remote video is played from its
// original object. A false result means the row was deleted, replaced or already
// switched, and the caller must not pretend the local copy became remote.
func (s *S) SwitchResourceToObjectStorage(ctx context.Context, userID, resourceID, expectedObjectKey string, now time.Time) (bool, error) {
	updated, err := s.exec(ctx, switchResourceToObjectStorageSQL,
		query.Timestamp(now), resourceID, userID, expectedObjectKey,
	)
	if err != nil {
		return false, err
	}
	return updated == 1, nil
}

// LocalOffloadBytes sums the sizes of the outbox rows that still own a local
// copy on disk. It is the fallback budget's used figure.
func (s *S) LocalOffloadBytes(ctx context.Context) (int64, error) {
	rows, err := s.rows(ctx, localOffloadBytesSQL)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return 0, err
		}
		return 0, nil
	}
	var total int64
	if err := rows.Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}

// CatalogReferenced reports whether any asset version or representation still
// points at the resource.
func (s *S) CatalogReferenced(ctx context.Context, resourceID string) (bool, error) {
	rows, err := s.rows(ctx, catalogReferencedSQL, resourceID, resourceID, resourceID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return false, err
		}
		return false, nil
	}
	var count int
	if err := rows.Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

// AcquireAssetReference records one durable consumer binding for a resource.
// Inside one transaction it locks the resource row, refuses a missing/foreign
// or already sealed resource, then inserts the owner-scoped ledger row. A
// replay with the same target is idempotent; the same ref_id pointing at a
// different target is refused.
func (s *S) AcquireAssetReference(ctx context.Context, ownerUserID, refID, resourceID, kind, assetID, versionID string) error {
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		sealStmt := selectDeleteSealSQL + sqldb.LockRow(selectDeleteSealSQL, sqldb.DialectOf(txn))
		rows, err := s.txRows(ctx, txn, sealStmt, resourceID)
		if err != nil {
			return err
		}
		if !rows.Next() {
			if err := rows.Err(); err != nil {
				_ = rows.Close()
				return err
			}
			_ = rows.Close()
			return api.ErrNotFound
		}
		var owner, sealedAt string
		if err := rows.Scan(&owner, &sealedAt); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if owner != ownerUserID {
			return api.ErrNotFound
		}
		if strings.TrimSpace(sealedAt) != "" {
			return fmt.Errorf("%w: resource %s is sealed for deletion", api.ErrReferenced, resourceID)
		}
		affected, err := s.txExec(ctx, txn, insertAssetReferenceSQL,
			refID, ownerUserID, resourceID, kind, assetID, versionID, query.Timestamp(s.now()))
		if err != nil {
			return err
		}
		if affected > 0 {
			return nil
		}
		existing, err := s.txRows(ctx, txn, selectAssetReferenceSQL, ownerUserID, refID)
		if err != nil {
			return err
		}
		defer existing.Close()
		if !existing.Next() {
			if err := existing.Err(); err != nil {
				return err
			}
			return api.ErrStoreUnavailable
		}
		var existingResource, existingKind, existingAsset, existingVersion string
		if err := existing.Scan(&existingResource, &existingKind, &existingAsset, &existingVersion); err != nil {
			return err
		}
		if existingResource != resourceID || existingKind != kind || existingAsset != assetID || existingVersion != versionID {
			return fmt.Errorf("%w: asset reference %q already points at another target", api.ErrInvalidInput, refID)
		}
		return nil
	})
}

// ReleaseAssetReference removes exactly one owner-scoped binding. It never
// removes a resource and never another binding; a missing row is a no-op.
func (s *S) ReleaseAssetReference(ctx context.Context, ownerUserID, refID string) error {
	if _, err := s.exec(ctx, releaseAssetReferenceSQL, ownerUserID, refID); err != nil {
		return err
	}
	return nil
}

// SealResourceForDelete atomically claims a resource for physical deletion.
// It locks the resource row, refuses when a durable ledger or catalog binding
// still points at the resource, and otherwise writes delete_sealed_at so a
// concurrent AcquireAssetReference sees the sealed row and fails. A resource
// already sealed by an earlier attempt stays sealed (retry may continue).
func (s *S) SealResourceForDelete(ctx context.Context, userID, resourceID string, now time.Time) (bool, bool, error) {
	sealed, referenced := false, false
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		sealStmt := selectDeleteSealSQL + sqldb.LockRow(selectDeleteSealSQL, sqldb.DialectOf(txn))
		rows, err := s.txRows(ctx, txn, sealStmt, resourceID)
		if err != nil {
			return err
		}
		if !rows.Next() {
			if err := rows.Err(); err != nil {
				_ = rows.Close()
				return err
			}
			_ = rows.Close()
			return nil
		}
		var owner, sealedAt string
		if err := rows.Scan(&owner, &sealedAt); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if owner != userID {
			return nil
		}
		if strings.TrimSpace(sealedAt) != "" {
			sealed = true
			return nil
		}
		countRows, err := s.txRows(ctx, txn, referenceCountForResourceSQL, resourceID, resourceID, resourceID)
		if err != nil {
			return err
		}
		var count int
		if countRows.Next() {
			if err := countRows.Scan(&count); err != nil {
				_ = countRows.Close()
				return err
			}
		}
		if err := countRows.Err(); err != nil {
			_ = countRows.Close()
			return err
		}
		if err := countRows.Close(); err != nil {
			return err
		}
		if count > 0 {
			referenced = true
			return nil
		}
		ts := query.Timestamp(now)
		affected, err := s.txExec(ctx, txn, sealResourceForDeleteSQL, ts, ts, resourceID)
		if err != nil {
			return err
		}
		if affected > 0 {
			sealed = true
		}
		return nil
	})
	if err != nil {
		return false, false, err
	}
	return sealed, referenced, nil
}

// RestoreResource clears the trash seal of one owned resource. It locks the
// row, refuses while a failed/pending deletion job still owns it (the physical
// delete retry must finish first), and refuses a missing/foreign row as
// ErrNotFound. Clearing an already active row is an idempotent no-op.
func (s *S) RestoreResource(ctx context.Context, ownerUserID, resourceID string) error {
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		stmt := selectDeleteSealSQL + sqldb.LockRow(selectDeleteSealSQL, sqldb.DialectOf(txn))
		rows, err := s.txRows(ctx, txn, stmt, resourceID)
		if err != nil {
			return err
		}
		if !rows.Next() {
			scanErr := rows.Err()
			_ = rows.Close()
			if scanErr != nil {
				return scanErr
			}
			return api.ErrNotFound
		}
		var owner, sealedAt string
		if err := rows.Scan(&owner, &sealedAt); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if owner != ownerUserID {
			return api.ErrNotFound
		}
		jobRows, err := s.txRows(ctx, txn, deletionJobPendingSQL, resourceID)
		if err != nil {
			return err
		}
		var pending int
		if jobRows.Next() {
			if err := jobRows.Scan(&pending); err != nil {
				_ = jobRows.Close()
				return err
			}
		}
		if err := jobRows.Err(); err != nil {
			_ = jobRows.Close()
			return err
		}
		if err := jobRows.Close(); err != nil {
			return err
		}
		if pending > 0 {
			return api.ErrDeletionPending
		}
		if strings.TrimSpace(sealedAt) == "" {
			return nil
		}
		_, err = s.txExec(ctx, txn, unsealResourceSQL, query.Timestamp(s.now()), resourceID, ownerUserID)
		return err
	})
}

// BindResourceScope records one opaque ownership scope binding of an owned,
// active resource. It locks the resource row, refuses a sealed (trashed or
// deleting) resource, and is idempotent on the ledger key.
func (s *S) BindResourceScope(ctx context.Context, ownerUserID, resourceID, scopeType, scopeID string, now time.Time) error {
	scope, err := validateScope(api.ResourceScope{Type: scopeType, ID: scopeID})
	if err != nil {
		return err
	}
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		stmt := selectDeleteSealSQL + sqldb.LockRow(selectDeleteSealSQL, sqldb.DialectOf(txn))
		rows, err := s.txRows(ctx, txn, stmt, resourceID)
		if err != nil {
			return err
		}
		if !rows.Next() {
			scanErr := rows.Err()
			_ = rows.Close()
			if scanErr != nil {
				return scanErr
			}
			return api.ErrNotFound
		}
		var owner, sealedAt string
		if err := rows.Scan(&owner, &sealedAt); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if owner != ownerUserID {
			return api.ErrNotFound
		}
		if strings.TrimSpace(sealedAt) != "" {
			return fmt.Errorf("%w: resource %s is trashed or sealed for deletion", api.ErrReferenced, resourceID)
		}
		_, err = s.txExec(ctx, txn, insertScopeReferenceSQL,
			scopeRefIDFor(scope, resourceID), ownerUserID, resourceID, scopeKindFor(scope), query.Timestamp(now))
		return err
	})
}

// UnbindResourceScope removes one scope binding of an owned resource. A
// missing/foreign resource is ErrNotFound; a missing binding is a no-op.
func (s *S) UnbindResourceScope(ctx context.Context, ownerUserID, resourceID, scopeType, scopeID string) error {
	scope, err := validateScope(api.ResourceScope{Type: scopeType, ID: scopeID})
	if err != nil {
		return err
	}
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		stmt := selectDeleteSealSQL + sqldb.LockRow(selectDeleteSealSQL, sqldb.DialectOf(txn))
		rows, err := s.txRows(ctx, txn, stmt, resourceID)
		if err != nil {
			return err
		}
		if !rows.Next() {
			scanErr := rows.Err()
			_ = rows.Close()
			if scanErr != nil {
				return scanErr
			}
			return api.ErrNotFound
		}
		var owner, sealedAt string
		if err := rows.Scan(&owner, &sealedAt); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if owner != ownerUserID {
			return api.ErrNotFound
		}
		_, err = s.txExec(ctx, txn, deleteScopeReferenceSQL, ownerUserID, scopeRefIDFor(scope, resourceID), resourceID, scopeKindFor(scope))
		return err
	})
}

// ListAssetFolders returns one ordered owner-scoped page of catalog folders.
// The WHERE clause only matches the owner's folders (direct children of
// ParentID, or root folders when RootOnly), keyword matches name as substring,
// and the sort whitelist is closed.
func (s *S) ListAssetFolders(ctx context.Context, filter api.AssetFolderFilter) (api.AssetFolderPage, error) {
	owner := strings.TrimSpace(filter.OwnerUserID)
	if owner == "" {
		return api.AssetFolderPage{}, fmt.Errorf("%w: owner_user_id is required", api.ErrInvalidInput)
	}
	order, err := assetFolderOrderSQL(filter.Sort)
	if err != nil {
		return api.AssetFolderPage{}, err
	}
	page, pageSize := normalizeAdminPage(filter.Page, filter.PageSize)
	var clauses []string
	var args []any
	clauses = append(clauses, "owner_user_id = ?")
	args = append(args, owner)
	if strings.TrimSpace(filter.ParentID) != "" {
		clauses = append(clauses, "parent_id = ?")
		args = append(args, strings.TrimSpace(filter.ParentID))
	} else if filter.RootOnly {
		clauses = append(clauses, "parent_id = ''")
	}
	if strings.TrimSpace(filter.Keyword) != "" {
		clauses = append(clauses, "name LIKE ? ESCAPE '\\'")
		args = append(args, "%"+sqldb.EscapeLike(strings.TrimSpace(filter.Keyword))+"%")
	}
	where := " WHERE " + strings.Join(clauses, " AND ")

	countRows, err := s.rows(ctx, assetFolderCountSQL+where, args...)
	if err != nil {
		return api.AssetFolderPage{}, err
	}
	var total int64
	if countRows.Next() {
		if err := countRows.Scan(&total); err != nil {
			_ = countRows.Close()
			return api.AssetFolderPage{}, err
		}
	}
	if err := countRows.Err(); err != nil {
		_ = countRows.Close()
		return api.AssetFolderPage{}, err
	}
	_ = countRows.Close()

	listArgs := make([]any, 0, len(args)+2)
	listArgs = append(listArgs, args...)
	listArgs = append(listArgs, pageSize, (page-1)*pageSize)
	rows, err := s.rows(ctx, assetFolderListSQL+where+" "+order, listArgs...)
	if err != nil {
		return api.AssetFolderPage{}, err
	}
	defer rows.Close()
	items := make([]api.AssetFolder, 0)
	for rows.Next() {
		var (
			folder  api.AssetFolder
			created string
		)
		if err := rows.Scan(&folder.ID, &folder.OwnerUserID, &folder.ParentID, &folder.Name, &created); err != nil {
			return api.AssetFolderPage{}, err
		}
		if folder.CreatedAt, err = query.ParseTimestamp(created); err != nil {
			return api.AssetFolderPage{}, err
		}
		items = append(items, folder)
	}
	if err := rows.Err(); err != nil {
		return api.AssetFolderPage{}, err
	}
	return api.AssetFolderPage{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

// boolInt stores a boolean verdict as the portable 0/1 integer column value
// (Postgres INTEGER does not accept a bool bind).
func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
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
	parts, sizes, received, err := query.DecodeParts(partsRaw)
	if err != nil {
		return api.ChunkState{}, err
	}
	state.Parts = parts
	state.PartSizes = sizes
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
	parts, err := query.PartsJSON(state.Parts, state.PartSizes, state.ReceivedBytes)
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

// UpdateSessionParts rewrites the parts document (indices and per-part sizes)
// and the status.
func (s *S) UpdateSessionParts(ctx context.Context, sessionID string, parts []int32, partSizes map[int32]int64, receivedBytes int64, status string, now time.Time) error {
	doc, err := query.PartsJSON(parts, partSizes, receivedBytes)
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

// DeleteSession removes one chunk session row, freeing its (user_id, upload_key)
// unique identity so an expired or abandoned upload can be opened again.
func (s *S) DeleteSession(ctx context.Context, sessionID string) error {
	_, err := s.exec(ctx, deleteSessionSQL, sessionID)
	return err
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

// EnqueueOffloadJob upserts the one offload outbox row of a resource: a new
// local fallback for the same copy replaces the previous pending/failed record
// (and clears its lease) instead of stacking rows that would double-count the
// copy in the retained-copy budget.
func (s *S) EnqueueOffloadJob(ctx context.Context, job api.OffloadJob) error {
	ts := query.Timestamp(s.now())
	_, err := s.exec(ctx, insertOffloadJobSQL,
		job.ID, job.ResourceID, job.UserID, job.LocalPath, job.Size, job.Status, job.Attempts,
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

// InsertAssetFolder appends one catalog folder row.
func (s *S) InsertAssetFolder(ctx context.Context, f api.AssetFolder) error {
	ts := query.Timestamp(f.CreatedAt)
	_, err := s.exec(ctx, insertAssetFolderSQL, f.ID, f.OwnerUserID, f.ParentID, f.Name, ts, ts)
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
	return s.oneAssetVersion(ctx, selectAssetVersionSQL, assetID, version)
}

// AssetVersionByID reads one version by its own identity.
func (s *S) AssetVersionByID(ctx context.Context, versionID string) (api.AssetVersion, error) {
	return s.oneAssetVersion(ctx, selectAssetVersionByIDSQL, versionID)
}

// AssetVersionByResource returns the earliest owner-scoped version linking one
// stored resource. A foreign owner is indistinguishable from no version.
func (s *S) AssetVersionByResource(ctx context.Context, ownerUserID, resourceID string) (api.AssetVersion, error) {
	return s.oneAssetVersion(ctx, selectAssetVersionByResourceSQL, resourceID, ownerUserID)
}

func (s *S) oneAssetVersion(ctx context.Context, statement string, args ...any) (api.AssetVersion, error) {
	rows, err := s.rows(ctx, statement, args...)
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

// NextAssetVersion returns the current maximum version number of an asset, 0 if
// it has none.
func (s *S) NextAssetVersion(ctx context.Context, assetID string) (int32, error) {
	rows, err := s.rows(ctx, nextAssetVersionSQL, assetID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return 0, err
		}
		return 0, nil
	}
	var maxVersion int64
	if err := rows.Scan(&maxVersion); err != nil {
		return 0, err
	}
	return int32(maxVersion), nil
}

// InsertAssetVersion appends one version row; (asset_id, version) is unique.
func (s *S) InsertAssetVersion(ctx context.Context, v api.AssetVersion) error {
	_, err := s.exec(ctx, insertAssetVersionSQL, v.ID, v.AssetID, v.Version, v.ResourceID, query.Timestamp(v.CreatedAt))
	return err
}

// InsertAssetRepresentation appends one derivative row of a version.
func (s *S) InsertAssetRepresentation(ctx context.Context, r api.AssetRepresentation) error {
	_, err := s.exec(ctx, insertAssetRepresentationSQL, r.ID, r.AssetVersionID, r.Kind, r.ResourceID, query.Timestamp(r.CreatedAt))
	return err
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

// Insert records one upload reservation, bound to its (user_id, upload_key).
func (s *S) Insert(ctx context.Context, r api.Reservation) error {
	_, err := s.exec(ctx, insertReservationSQL, r.ID, r.UserID, r.Size, r.Day, r.UploadKey,
		query.Timestamp(r.ExpiresAt), query.Timestamp(r.CreatedAt))
	return err
}

// Reservation reads the reservation of one upload identity.
func (s *S) Reservation(ctx context.Context, userID, uploadKey string) (api.Reservation, error) {
	rows, err := s.rows(ctx, selectReservationSQL, userID, uploadKey)
	if err != nil {
		return api.Reservation{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.Reservation{}, err
		}
		return api.Reservation{}, api.ErrNotFound
	}
	var (
		r            api.Reservation
		expires, cre string
	)
	if err := rows.Scan(&r.ID, &r.UserID, &r.Size, &r.Day, &r.UploadKey, &expires, &cre); err != nil {
		return api.Reservation{}, err
	}
	if r.ExpiresAt, err = query.ParseTimestamp(expires); err != nil {
		return api.Reservation{}, err
	}
	if r.CreatedAt, err = query.ParseTimestamp(cre); err != nil {
		return api.Reservation{}, err
	}
	return r, nil
}

// Release deletes the reservation row of one upload identity and returns the
// deleted row so the caller can restore the day counter. Nothing deleted is
// api.ErrNotFound: a second (or concurrently losing) release is a no-op for the
// caller. The DELETE's affected-row count is authoritative: two instances may
// both SELECT the row, but only the one whose DELETE removes it may report the
// row as released and roll the day counter back.
func (s *S) Release(ctx context.Context, userID, uploadKey string, _ time.Time) (api.Reservation, error) {
	var out api.Reservation
	err := s.db.Atomic(ctx, func(tx tx.Tx) error {
		rows, err := s.txRows(ctx, tx, selectReservationSQL, userID, uploadKey)
		if err != nil {
			return err
		}
		if !rows.Next() {
			scanErr := rows.Err()
			_ = rows.Close()
			if scanErr != nil {
				return scanErr
			}
			return api.ErrNotFound
		}
		var (
			r            api.Reservation
			expires, cre string
		)
		if err := rows.Scan(&r.ID, &r.UserID, &r.Size, &r.Day, &r.UploadKey, &expires, &cre); err != nil {
			_ = rows.Close()
			return err
		}
		scanErr := rows.Err()
		if closeErr := rows.Close(); scanErr == nil {
			scanErr = closeErr
		}
		if scanErr != nil {
			return scanErr
		}
		if r.ExpiresAt, err = query.ParseTimestamp(expires); err != nil {
			return err
		}
		if r.CreatedAt, err = query.ParseTimestamp(cre); err != nil {
			return err
		}
		out = r
		deleted, err := s.txExec(ctx, tx, deleteReservationSQL, userID, uploadKey)
		if err != nil {
			return err
		}
		if deleted == 0 {
			// A concurrent Release removed the row between our SELECT and DELETE
			// (or the DELETE did not take effect): that caller owns the day-counter
			// rollback. Reporting this row as released would roll it back twice.
			return api.ErrNotFound
		}
		return nil
	})
	if err != nil {
		return api.Reservation{}, err
	}
	return out, nil
}

// Grant is the only write path to user_storage_grants. It upserts the grant
// and reconciles the over-limit clock in one transaction: a grant that covers
// current usage clears the clock, a grant below usage starts it if no clock is
// running yet.
func (s *S) Grant(ctx context.Context, userID string, grantedBytes int64, now time.Time) error {
	ts := query.Timestamp(now)
	return s.db.Atomic(ctx, func(tx tx.Tx) error {
		if _, err := s.txExec(ctx, tx, upsertGrantSQL, userID, grantedBytes, ts, ts); err != nil {
			return err
		}
		if _, err := s.txExec(ctx, tx, markOverLimitSQL, ts, userID, api.DefaultStorageGrantBytes, userID, api.DefaultStorageGrantBytes); err != nil {
			return err
		}
		_, err := s.txExec(ctx, tx, clearOverLimitSQL, ts, userID, api.DefaultStorageGrantBytes, userID, api.DefaultStorageGrantBytes)
		return err
	})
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
		r                                api.Resource
		thumbnail, created, probedAtText string
		trashedAtText                    string
		deletionError                    string
		fastStart, needsTranscode        int64
		deletionPending                  int64
	)
	if err := rows.Scan(&r.ID, &r.UserID, &r.Kind, &r.ObjectKey, &r.StoredBytes, &r.IngestMode,
		&r.PlaybackStatus, &r.PlaybackObjectKey, &thumbnail, &r.UploadKey, &created,
		&r.StorageLocation, &r.Container, &r.VideoCodec, &r.AudioCodec,
		&r.Width, &r.Height, &r.DurationMillis, &fastStart, &needsTranscode,
		&probedAtText, &r.ProbeError, &trashedAtText, &deletionPending, &deletionError); err != nil {
		return api.Resource{}, err
	}
	parsed, err := query.ParseTimestamp(created)
	if err != nil {
		return api.Resource{}, err
	}
	r.CreatedAt = parsed
	r.FastStart = fastStart != 0
	r.NeedsTranscode = needsTranscode != 0
	r.DeletionPending = deletionPending != 0
	r.DeletionError = deletionError
	if probedAtText != "" {
		probedAt, err := query.ParseTimestamp(probedAtText)
		if err != nil {
			return api.Resource{}, err
		}
		r.ProbedAt = probedAt
	}
	if trashedAtText != "" {
		trashedAt, err := query.ParseTimestamp(trashedAtText)
		if err != nil {
			return api.Resource{}, err
		}
		r.TrashedAt = trashedAt
	}
	return r, nil
}
