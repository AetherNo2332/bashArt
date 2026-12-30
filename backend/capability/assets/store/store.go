// Package store is the SQL persistence adapter of capability/assets. It owns the
// only write path to the resources, sessions, outbox and catalog tables, and it
// speaks a narrow DB port so every statement is testable without a live
// database. Object-storage drivers (local/S3/COS/Qiniu/Volcengine) live in
// cmd/infra because they are process adapters, not row adapters.
package store

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/migrate"
	"bashart/backend/capability/assets/store/internal/query"
	"bashart/backend/foundation/id"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/sqltext"
	"bashart/backend/foundation/tx"
)

// Rows is the neutral row cursor (satisfied by *sql.Rows).
type Rows = tx.Rows

// Transactions are expressed through tx.DB.Atomic: the adapter owns commit and
// rollback, while the callback sees only tx.Tx. Transaction tokens never leave
// store/; a capability invariant is one atomic store call (CommitResource,
// DeleteResourceRowThen), never a Begin/Commit sequence in domain code.

// Deps is the store's complete dependency statement.
type Deps struct {
	DB    tx.DB
	Now   func() time.Time
	NewID func() (string, error)
}

// S implements api.Store over one DB port. Quota ledger, reservation and used
// counter rows belong to the storagequota capability and are not touched here.
type S struct {
	db    tx.DB
	now   func() time.Time
	newID func() (string, error)
}

// ErrMissingDB is returned when the store is built without a database port.
var ErrMissingDB = errors.New("assets/store: Deps.DB is required")

// ErrMissingClock is returned when the store is built without a clock.
var ErrMissingClock = errors.New("assets/store: Deps.Now is required")

// New validates the ports. The dialect is frozen by the injected sqldb handle
// (foundation/sqldb.Open), not stored here. NewID mints row identities; a nil
// generator falls back to a UUIDv7 generator over crypto/rand bound to Now.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, ErrMissingDB
	}
	if deps.Now == nil {
		return nil, ErrMissingClock
	}
	newID := deps.NewID
	if newID == nil {
		gen, err := id.New(id.Deps{Now: deps.Now, Rand: rand.Reader})
		if err != nil {
			return nil, err
		}
		newID = gen.UUIDv7
	}
	return &S{db: deps.DB, now: deps.Now, newID: newID}, nil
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
		r.MimeType, r.SizeBytes, r.Provider, r.Bucket, r.PublicURL,
		statusOf(r.Status), r.StorageLocID,
	)
	return err
}

// statusOf normalises the resource lifecycle status on write: an empty value is
// the committed-ready default, and an unknown token is not stored.
func statusOf(status string) string {
	switch status {
	case api.ResourceStatusReady, api.ResourceStatusUploading, api.ResourceStatusBlocked:
		return status
	default:
		return api.ResourceStatusReady
	}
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
	items := make([]api.AdminResourceItem, 0)
	for rows.Next() {
		r, err := scanResource(rows)
		if err != nil {
			return api.AdminResourcePage{}, err
		}
		items = append(items, api.AdminResourceItem{Resource: r})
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

// AdminStorageStats aggregates the resources totals, the per-kind/location/
// provider breakdowns, the ready/uploading/blocked counters and the offload and
// deletion outbox summaries. Empty breakdowns are non-nil empty slices.
func (s *S) AdminStorageStats(ctx context.Context) (api.AdminStorageStats, error) {
	stats := api.AdminStorageStats{
		ByKind:     []api.AdminResourceStat{},
		ByLocation: []api.AdminResourceStat{},
		ByProvider: []api.AdminResourceStat{},
	}

	totalRows, err := s.rows(ctx, adminResourceTotalsSQL)
	if err != nil {
		return api.AdminStorageStats{}, err
	}
	if totalRows.Next() {
		if err := totalRows.Scan(&stats.TotalResources, &stats.PhysicalBytes,
			&stats.LogicalBytes, &stats.LocalBytes, &stats.RemoteBytes); err != nil {
			_ = totalRows.Close()
			return api.AdminStorageStats{}, err
		}
	}
	stats.TotalStoredBytes = stats.PhysicalBytes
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

	providerRows, err := s.rows(ctx, adminResourceByProviderSQL)
	if err != nil {
		return api.AdminStorageStats{}, err
	}
	for providerRows.Next() {
		var stat api.AdminResourceStat
		if err := providerRows.Scan(&stat.Key, &stat.Resources, &stat.StoredBytes); err != nil {
			_ = providerRows.Close()
			return api.AdminStorageStats{}, err
		}
		stats.ByProvider = append(stats.ByProvider, stat)
	}
	if err := providerRows.Err(); err != nil {
		_ = providerRows.Close()
		return api.AdminStorageStats{}, err
	}
	_ = providerRows.Close()

	blocked, err := s.singleCount(ctx, adminResourceBlockedSQL)
	if err != nil {
		return api.AdminStorageStats{}, err
	}
	ready, err := s.singleCount(ctx, adminResourceReadySQL)
	if err != nil {
		return api.AdminStorageStats{}, err
	}
	stats.BlockedResources = blocked
	stats.ReadyResources = ready
	stats.ReadyCount = ready
	uploading, err := s.singleCount(ctx, adminUploadingSQL, query.Timestamp(s.now()))
	if err != nil {
		return api.AdminStorageStats{}, err
	}
	stats.UploadingResources = uploading

	offloadRows, err := s.rows(ctx, adminOffloadSummarySQL)
	if err != nil {
		return api.AdminStorageStats{}, err
	}
	if offloadRows.Next() {
		if err := offloadRows.Scan(&stats.Offload.Pending, &stats.Offload.Failed,
			&stats.Offload.PendingBytes, &stats.Offload.OldestPending, &stats.Offload.LastErrorCode); err != nil {
			_ = offloadRows.Close()
			return api.AdminStorageStats{}, err
		}
	}
	if err := offloadRows.Err(); err != nil {
		_ = offloadRows.Close()
		return api.AdminStorageStats{}, err
	}
	_ = offloadRows.Close()

	deletionRows, err := s.rows(ctx, adminDeletionSummarySQL)
	if err != nil {
		return api.AdminStorageStats{}, err
	}
	if deletionRows.Next() {
		if err := deletionRows.Scan(&stats.Deletion.Pending, &stats.Deletion.Failed,
			&stats.Deletion.OldestPending, &stats.Deletion.LastErrorCode); err != nil {
			_ = deletionRows.Close()
			return api.AdminStorageStats{}, err
		}
	}
	if err := deletionRows.Err(); err != nil {
		_ = deletionRows.Close()
		return api.AdminStorageStats{}, err
	}
	_ = deletionRows.Close()

	// Legacy wire aliases: pending offload keeps pending+failed, failed deletion
	// keeps the failed outbox rows.
	stats.PendingOffload = stats.Offload.Pending + stats.Offload.Failed
	stats.FailedDeletion = stats.Deletion.Failed
	return stats, nil
}

// AdminStorageUsageByUserIDs aggregates the active resource count and persisted /
// logical bytes per owner for the overview read model. Empty or duplicate ids are
// trimmed; ids without an active resource contribute no entry.
func (s *S) AdminStorageUsageByUserIDs(ctx context.Context, userIDs []string) (map[string]api.AdminUserStorageUsage, error) {
	ids := make([]string, 0, len(userIDs))
	seen := make(map[string]struct{}, len(userIDs))
	for _, raw := range userIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	out := make(map[string]api.AdminUserStorageUsage, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	statement := adminUserStorageUsagePrefix + sqltext.Placeholders(len(ids)) + ") GROUP BY user_id"
	rows, err := s.rows(ctx, statement, anySlice(ids)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var userID string
		var usage api.AdminUserStorageUsage
		if err := rows.Scan(&userID, &usage.ResourceCount, &usage.StoredBytes, &usage.LogicalBytes); err != nil {
			return nil, err
		}
		out[userID] = usage
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// singleCount returns the first COUNT/SUM aggregate of a one-row query, applying
// any args. A zero row reports 0.
func (s *S) singleCount(ctx context.Context, statement string, args ...any) (int64, error) {
	rows, err := s.rows(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, rows.Err()
	}
	var count int64
	if err := rows.Scan(&count); err != nil {
		return 0, err
	}
	return count, rows.Err()
}

// ReferenceDetails lists the capability's own durable bindings and catalog
// references of one resource: ledger rows (excluding scope: index rows), asset
// versions and representations. Rows are de-duplicated by reference id; titles
// come from the asset name. External-only refs have no local detail.
func (s *S) ReferenceDetails(ctx context.Context, resourceID string) ([]api.ResourceReference, error) {
	out := []api.ResourceReference{}
	seen := map[string]bool{}
	add := func(refID, kind, title string) {
		if refID == "" || seen[refID] {
			return
		}
		seen[refID] = true
		out = append(out, api.ResourceReference{ResourceID: resourceID, Kind: kind, ID: refID, Title: title})
	}

	ledgerRows, err := s.rows(ctx, referenceLedgerSQL, resourceID)
	if err != nil {
		return nil, err
	}
	for ledgerRows.Next() {
		var refID, kind, title string
		if err := ledgerRows.Scan(&refID, &kind, &title); err != nil {
			_ = ledgerRows.Close()
			return nil, err
		}
		add(refID, kind, title)
	}
	if err := ledgerRows.Err(); err != nil {
		_ = ledgerRows.Close()
		return nil, err
	}
	_ = ledgerRows.Close()

	versionRows, err := s.rows(ctx, referenceVersionSQL, resourceID)
	if err != nil {
		return nil, err
	}
	for versionRows.Next() {
		var id, kind, title string
		if err := versionRows.Scan(&id, &kind, &title); err != nil {
			_ = versionRows.Close()
			return nil, err
		}
		add(id, kind, title)
	}
	if err := versionRows.Err(); err != nil {
		_ = versionRows.Close()
		return nil, err
	}
	_ = versionRows.Close()

	representationRows, err := s.rows(ctx, referenceRepresentationSQL, resourceID)
	if err != nil {
		return nil, err
	}
	for representationRows.Next() {
		var id, kind, title string
		if err := representationRows.Scan(&id, &kind, &title); err != nil {
			_ = representationRows.Close()
			return nil, err
		}
		add(id, kind, title)
	}
	if err := representationRows.Err(); err != nil {
		_ = representationRows.Close()
		return nil, err
	}
	_ = representationRows.Close()

	return out, nil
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
	switch {
	case filter.UserID != "":
		clauses = append(clauses, "r.user_id = ?")
		args = append(args, filter.UserID)
	case len(filter.UserIDs) > 0:
		clauses = append(clauses, "r.user_id IN ("+sqltext.Placeholders(len(filter.UserIDs))+")")
		args = append(args, anySlice(filter.UserIDs)...)
	}
	if filter.Kind != "" {
		clauses = append(clauses, "r.kind = ?")
		args = append(args, filter.Kind)
	}
	if filter.Location != "" {
		clauses = append(clauses, "r.storage_location = ?")
		args = append(args, filter.Location)
	}
	if filter.Provider != "" {
		clauses = append(clauses, adminProviderExpr+" = ?")
		args = append(args, filter.Provider)
	}
	if filter.Bucket != "" {
		clauses = append(clauses, adminBucketExpr+" = ?")
		args = append(args, filter.Bucket)
	}
	if filter.Status != "" {
		clauses = append(clauses, "r.status = ?")
		args = append(args, filter.Status)
	}
	switch filter.State {
	case "":
	case api.ResourceStateActive:
		clauses = append(clauses, "r.delete_sealed_at = ''")
	case api.ResourceStateTrashed:
		clauses = append(clauses, "r.delete_sealed_at <> ''")
	default:
		return "", nil, fmt.Errorf("%w: unknown resource state %q", api.ErrInvalidInput, filter.State)
	}
	for _, raw := range filter.Scopes {
		scope, err := validateScope(raw)
		if err != nil {
			return "", nil, err
		}
		clauses = append(clauses, `EXISTS (SELECT 1 FROM asset_references ar
	WHERE ar.resource_id = r.id AND ar.owner_user_id = r.user_id AND ar.kind = ?)`)
		args = append(args, scopeKindFor(scope))
	}
	if filter.Keyword != "" {
		clauses = append(clauses, "(r.id LIKE ? ESCAPE '\\' OR r.object_key LIKE ? ESCAPE '\\')")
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
		&r.StorageLocation, &r.MimeType, &r.SizeBytes, &r.Provider, &r.Bucket,
		&r.PublicURL, &r.Status, &r.StorageLocID,
		&r.Container, &r.VideoCodec, &r.AudioCodec,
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

// DeleteResourceRow removes one resource row. The used-counter reclaim and the
// over-limit clock belong to the injected storagequota capability; this port
// only owns the resources table. A missing row (already deleted, or a retried
// outbox job) is a no-op.
func (s *S) DeleteResourceRow(ctx context.Context, resourceID string) error {
	return s.DeleteResourceRowThen(ctx, resourceID, nil)
}

// DeleteResourceRowThen is DeleteResourceRow with a governance callback run as
// the last step of the same transaction, and only when a row was actually
// deleted. A missing row — already deleted, or a retried outbox job — is a
// no-op that never calls the callback, so a retry cannot write a second audit
// row. A callback error rolls the row deletion back.
func (s *S) DeleteResourceRowThen(ctx context.Context, resourceID string, then func(tx.Tx) error) error {
	return s.db.Atomic(ctx, func(tx tx.Tx) error {
		rows, err := s.txRows(ctx, tx, selectResourceForDeleteSQL, resourceID)
		if err != nil {
			return err
		}
		var found bool
		if rows.Next() {
			if err := rows.Scan(new(string), new(int64)); err != nil {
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
			// delete: it owns the row deletion.
			return nil
		}
		// Scope bindings are ownership index rows, not content references; they
		// go with the resource row once it is actually deleted.
		if _, err := s.txExec(ctx, tx, deleteScopeReferencesForResourceSQL, resourceID); err != nil {
			return err
		}
		if then != nil {
			return then(tx)
		}
		return nil
	})
}

// CommitResource inserts the resource row. The used-counter move and the
// reservation consumption belong to the injected storagequota capability,
// called after the row lands. A unique (user_id, upload_key) conflict leaves
// the resources table untouched.
func (s *S) CommitResource(ctx context.Context, r api.Resource, now time.Time) error {
	ts := query.Timestamp(now)
	return s.db.Atomic(ctx, func(tx tx.Tx) error {
		if _, err := s.txExec(ctx, tx, insertResourceSQL,
			r.ID, r.UserID, r.Kind, r.ObjectKey, r.StoredBytes, r.IngestMode,
			r.PlaybackStatus, r.PlaybackObjectKey, "", r.UploadKey, ts, ts, locationOf(r.StorageLocation),
			r.MimeType, r.SizeBytes, r.Provider, r.Bucket, r.PublicURL,
			statusOf(r.Status), r.StorageLocID); err != nil {
			return err
		}
		return nil
	})
}

// UserScopeBoundBytes sums the ready resources bound to the caller's own
// (user-scope) OSS location. Only assets-owned tables are read; the quota
// tables are never touched here.
func (s *S) UserScopeBoundBytes(ctx context.Context, userID string) (int64, error) {
	rows, err := s.rows(ctx, selectUserScopeBoundBytesSQL, userID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, rows.Err()
	}
	var total int64
	if err := rows.Scan(&total); err != nil {
		return 0, err
	}
	return total, rows.Err()
}

// UpdateResourceProbe writes one probe verdict back to the resource row. The
// row must still exist: a resource deleted while its bytes were being probed is
// reported as ErrNotFound so the backfill does not count it as updated. A
// recorded probe failure moves the lifecycle status to blocked; a clean verdict
// leaves a ready row ready.
func (s *S) UpdateResourceProbe(ctx context.Context, r api.Resource) error {
	probeStatus := api.ResourceStatusReady
	if r.ProbeError != "" {
		probeStatus = api.ResourceStatusBlocked
	}
	updated, err := s.exec(ctx, updateResourceProbeSQL,
		r.Container, r.VideoCodec, r.AudioCodec, r.Width, r.Height, r.DurationMillis,
		boolInt(r.FastStart), boolInt(r.NeedsTranscode),
		query.Timestamp(r.ProbedAt), r.ProbeError, probeStatus, query.Timestamp(s.now()), r.ID,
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

// ListReclaimCandidates returns up to limit recycle-bin resources whose trash
// seal is at or before cutoff, oldest trash seal first and then by id. The
// cutoff is inclusive: a row sealed exactly at the cutoff is a candidate. A row
// a pending/failed deletion job still owns is never returned - the outbox retry
// sweep owns it. An empty result is a nil slice.
func (s *S) ListReclaimCandidates(ctx context.Context, cutoff time.Time, limit int) ([]api.Resource, error) {
	rows, err := s.rows(ctx, selectReclaimCandidatesSQL, query.Timestamp(cutoff), limit)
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

// ListUnreferencedCandidates returns up to limit active, reference-free rows
// committed at or before cutoff, oldest created first.
func (s *S) ListUnreferencedCandidates(ctx context.Context, cutoff time.Time, limit int) ([]api.Resource, error) {
	rows, err := s.rows(ctx, selectUnreferencedCandidatesSQL, query.Timestamp(cutoff), limit)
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

// anySlice converts a string slice to the []any the statement port accepts.
func anySlice(in []string) []any {
	out := make([]any, len(in))
	for i, v := range in {
		out[i] = v
	}
	return out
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

// jobWhere assembles the optional status filter shared by the two outbox admin
// listings. An empty status matches every job.
func jobWhere(status string) (string, []any) {
	if strings.TrimSpace(status) == "" {
		return "", nil
	}
	return " WHERE status = ?", []any{status}
}

// ListOffloadJobs applies the outbox filter (status, pagination) and returns one
// ordered page for the admin operational read surface. An empty result is a
// non-nil empty slice.
func (s *S) ListOffloadJobs(ctx context.Context, filter api.JobFilter) (api.OffloadJobPage, error) {
	page, pageSize := normalizeAdminPage(filter.Page, filter.PageSize)
	where, args := jobWhere(filter.Status)

	countRows, err := s.rows(ctx, offloadJobCountSQL+where, args...)
	if err != nil {
		return api.OffloadJobPage{}, err
	}
	var total int64
	if countRows.Next() {
		if err := countRows.Scan(&total); err != nil {
			_ = countRows.Close()
			return api.OffloadJobPage{}, err
		}
	}
	if err := countRows.Err(); err != nil {
		_ = countRows.Close()
		return api.OffloadJobPage{}, err
	}
	_ = countRows.Close()

	listArgs := make([]any, 0, len(args)+2)
	listArgs = append(listArgs, args...)
	listArgs = append(listArgs, pageSize, (page-1)*pageSize)
	rows, err := s.rows(ctx, offloadJobListSQL+where+" "+jobOrderListSQL, listArgs...)
	if err != nil {
		return api.OffloadJobPage{}, err
	}
	defer rows.Close()
	items := make([]api.OffloadJob, 0)
	for rows.Next() {
		var (
			job                                         api.OffloadJob
			nextAttempt, leaseExpires, created, updated string
		)
		if err := rows.Scan(&job.ID, &job.ResourceID, &job.UserID, &job.LocalPath, &job.Size,
			&job.Status, &job.Attempts, &job.LeaseOwner, &leaseExpires, &nextAttempt,
			&job.LastError, &created, &updated); err != nil {
			return api.OffloadJobPage{}, err
		}
		if job.NextAttemptAt, err = query.ParseTimestamp(nextAttempt); err != nil {
			return api.OffloadJobPage{}, err
		}
		if job.LeaseExpiresAt, err = query.ParseTimestamp(leaseExpires); err != nil {
			return api.OffloadJobPage{}, err
		}
		if job.CreatedAt, err = query.ParseTimestamp(created); err != nil {
			return api.OffloadJobPage{}, err
		}
		if job.UpdatedAt, err = query.ParseTimestamp(updated); err != nil {
			return api.OffloadJobPage{}, err
		}
		items = append(items, job)
	}
	if err := rows.Err(); err != nil {
		return api.OffloadJobPage{}, err
	}
	return api.OffloadJobPage{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

// ListDeletionJobs applies the outbox filter (status, pagination) and returns one
// ordered page for the admin operational read surface. An empty result is a
// non-nil empty slice.
func (s *S) ListDeletionJobs(ctx context.Context, filter api.JobFilter) (api.DeletionJobPage, error) {
	page, pageSize := normalizeAdminPage(filter.Page, filter.PageSize)
	where, args := jobWhere(filter.Status)

	countRows, err := s.rows(ctx, deletionJobCountSQL+where, args...)
	if err != nil {
		return api.DeletionJobPage{}, err
	}
	var total int64
	if countRows.Next() {
		if err := countRows.Scan(&total); err != nil {
			_ = countRows.Close()
			return api.DeletionJobPage{}, err
		}
	}
	if err := countRows.Err(); err != nil {
		_ = countRows.Close()
		return api.DeletionJobPage{}, err
	}
	_ = countRows.Close()

	listArgs := make([]any, 0, len(args)+2)
	listArgs = append(listArgs, args...)
	listArgs = append(listArgs, pageSize, (page-1)*pageSize)
	rows, err := s.rows(ctx, deletionJobListSQL+where+" "+jobOrderListSQL, listArgs...)
	if err != nil {
		return api.DeletionJobPage{}, err
	}
	defer rows.Close()
	items := make([]api.DeletionJob, 0)
	for rows.Next() {
		var (
			job                                         api.DeletionJob
			nextAttempt, leaseExpires, created, updated string
		)
		if err := rows.Scan(&job.ID, &job.ResourceID, &job.UserID, &job.ObjectKey,
			&job.Status, &job.Attempts, &job.LeaseOwner, &leaseExpires, &nextAttempt,
			&job.LastError, &created, &updated); err != nil {
			return api.DeletionJobPage{}, err
		}
		if job.NextAttemptAt, err = query.ParseTimestamp(nextAttempt); err != nil {
			return api.DeletionJobPage{}, err
		}
		if job.LeaseExpiresAt, err = query.ParseTimestamp(leaseExpires); err != nil {
			return api.DeletionJobPage{}, err
		}
		if job.CreatedAt, err = query.ParseTimestamp(created); err != nil {
			return api.DeletionJobPage{}, err
		}
		if job.UpdatedAt, err = query.ParseTimestamp(updated); err != nil {
			return api.DeletionJobPage{}, err
		}
		items = append(items, job)
	}
	if err := rows.Err(); err != nil {
		return api.DeletionJobPage{}, err
	}
	return api.DeletionJobPage{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

// ------------------------------------------------------------- migration jobs

// InsertMigrationJob records one pending migration job. The unique
// (resource_id, target_location_id) index makes a repeated enqueue a no-op:
// the same move cannot be queued twice. It reports whether the row was inserted.
func (s *S) InsertMigrationJob(ctx context.Context, job migrate.Job) (bool, error) {
	affected, err := s.exec(ctx, insertMigrationJobSQL,
		job.ID, job.ResourceID, job.UserID, job.SourceLocationID, job.TargetLocationID,
		job.SourceObjectKey, job.TargetObjectKey, job.Status, job.Attempts,
		"", sqldb.NullableTime(time.Time{}),
		query.Timestamp(job.NextAttemptAt), job.LastError,
		query.Timestamp(job.CreatedAt), query.Timestamp(job.UpdatedAt), "",
	)
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// ClaimMigrationJobs leases the due pending/failed migration jobs to one owner.
// A job whose lease expired is eligible for re-claim; a leased job stays with
// its owner until the lease lapses.
func (s *S) ClaimMigrationJobs(ctx context.Context, owner string, now time.Time, limit int, lease time.Duration) ([]migrate.Job, error) {
	nowTS := query.Timestamp(now)
	if _, err := s.exec(ctx, claimMigrationJobsSQL, owner, query.Timestamp(now.Add(lease)), nowTS, nowTS, nowTS, limit); err != nil {
		return nil, err
	}
	rows, err := s.rows(ctx, selectClaimedMigrationJobsSQL, owner, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]migrate.Job, 0)
	for rows.Next() {
		var (
			job                                             migrate.Job
			next, leaseExpires, created, updated, completed string
		)
		if err := rows.Scan(&job.ID, &job.ResourceID, &job.UserID, &job.SourceLocationID, &job.TargetLocationID,
			&job.SourceObjectKey, &job.TargetObjectKey, &job.Status, &job.Attempts, &job.LeaseOwner, &leaseExpires,
			&next, &job.LastError, &created, &updated, &completed); err != nil {
			return nil, err
		}
		if job.NextAttemptAt, err = query.ParseTimestamp(next); err != nil {
			return nil, err
		}
		if leaseExpires != "" {
			if job.LeaseExpiresAt, err = query.ParseTimestamp(leaseExpires); err != nil {
				return nil, err
			}
		}
		if job.CreatedAt, err = query.ParseTimestamp(created); err != nil {
			return nil, err
		}
		if job.UpdatedAt, err = query.ParseTimestamp(updated); err != nil {
			return nil, err
		}
		if completed != "" {
			if job.CompletedAt, err = query.ParseTimestamp(completed); err != nil {
				return nil, err
			}
		}
		out = append(out, job)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// FinishMigrationJob closes one claimed migration job. A retryable row returns
// to pending with a backoff next_attempt_at and an empty completed_at; a
// terminal failed row stamps completed_at. The lease is released on every close.
// lastErrorCode is accepted for the future error-code column; the current schema
// persists the classified cause only inside last_error.
func (s *S) FinishMigrationJob(ctx context.Context, id, status, lastError, lastErrorCode string, attempts int, next, completedAt time.Time) error {
	now := s.now()
	nextAt := next
	if nextAt.IsZero() {
		nextAt = now
	}
	completed := ""
	if !completedAt.IsZero() {
		completed = query.Timestamp(completedAt)
	}
	_, err := s.exec(ctx, finishMigrationJobSQL, status, lastError, attempts, query.Timestamp(nextAt), completed, query.Timestamp(now), id)
	return err
}

// SucceedMigrationJob atomically switches the resource binding to the target
// snapshot and closes the job as succeeded, in one transaction. The resource is
// only rewritten while it still sits at the source location (or stays unbound);
// a concurrently moved or deleted row leaves switched=false and the binding
// untouched.
func (s *S) SucceedMigrationJob(ctx context.Context, job migrate.Job, snapshot api.LocationSnapshot, now time.Time) (bool, error) {
	switched := false
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		updated, err := s.txExec(ctx, txn, succeedMigrationResourceSQL,
			snapshot.LocationID, snapshot.Provider, snapshot.Bucket, snapshot.PublicBaseURL, query.Timestamp(now),
			job.ResourceID, job.SourceLocationID)
		if err != nil {
			return err
		}
		if updated == 0 {
			return nil
		}
		closed, err := s.txExec(ctx, txn, succeedMigrationJobSQL, job.Attempts+1, query.Timestamp(now), query.Timestamp(now), job.ID)
		if err != nil {
			return err
		}
		switched = closed > 0
		return nil
	})
	if err != nil {
		return false, err
	}
	return switched, nil
}

// migrationJobWhere assembles the optional filter clauses shared by the count
// and listing queries. Empty fields match every job.
func migrationJobWhere(filter migrate.Filter) (string, []any) {
	var (
		clauses []string
		args    []any
	)
	if strings.TrimSpace(filter.Status) != "" {
		clauses = append(clauses, "status = ?")
		args = append(args, filter.Status)
	}
	if strings.TrimSpace(filter.ResourceID) != "" {
		clauses = append(clauses, "resource_id = ?")
		args = append(args, filter.ResourceID)
	}
	if strings.TrimSpace(filter.SourceLocationID) != "" {
		clauses = append(clauses, "source_location_id = ?")
		args = append(args, filter.SourceLocationID)
	}
	if strings.TrimSpace(filter.TargetLocationID) != "" {
		clauses = append(clauses, "target_location_id = ?")
		args = append(args, filter.TargetLocationID)
	}
	if len(clauses) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

// ListMigrationJobs applies the filter (status, resource, source/target
// location) and returns one ordered page for the admin operational read surface.
// An empty result is a non-nil empty slice.
func (s *S) ListMigrationJobs(ctx context.Context, filter migrate.Filter) (migrate.Page, error) {
	page, pageSize := normalizeAdminPage(filter.Page, filter.PageSize)
	where, args := migrationJobWhere(filter)

	countRows, err := s.rows(ctx, migrationJobCountSQL+where, args...)
	if err != nil {
		return migrate.Page{}, err
	}
	var total int64
	if countRows.Next() {
		if err := countRows.Scan(&total); err != nil {
			_ = countRows.Close()
			return migrate.Page{}, err
		}
	}
	if err := countRows.Err(); err != nil {
		_ = countRows.Close()
		return migrate.Page{}, err
	}
	_ = countRows.Close()

	listArgs := make([]any, 0, len(args)+2)
	listArgs = append(listArgs, args...)
	listArgs = append(listArgs, pageSize, (page-1)*pageSize)
	rows, err := s.rows(ctx, migrationJobListSQL+where+" "+jobOrderListSQL, listArgs...)
	if err != nil {
		return migrate.Page{}, err
	}
	defer rows.Close()
	items := make([]migrate.Job, 0)
	for rows.Next() {
		var (
			job                                             migrate.Job
			next, leaseExpires, created, updated, completed string
		)
		if err := rows.Scan(&job.ID, &job.ResourceID, &job.UserID, &job.SourceLocationID, &job.TargetLocationID,
			&job.SourceObjectKey, &job.TargetObjectKey, &job.Status, &job.Attempts, &job.LeaseOwner, &leaseExpires,
			&next, &job.LastError, &created, &updated, &completed); err != nil {
			return migrate.Page{}, err
		}
		if job.NextAttemptAt, err = query.ParseTimestamp(next); err != nil {
			return migrate.Page{}, err
		}
		if leaseExpires != "" {
			if job.LeaseExpiresAt, err = query.ParseTimestamp(leaseExpires); err != nil {
				return migrate.Page{}, err
			}
		}
		if job.CreatedAt, err = query.ParseTimestamp(created); err != nil {
			return migrate.Page{}, err
		}
		if job.UpdatedAt, err = query.ParseTimestamp(updated); err != nil {
			return migrate.Page{}, err
		}
		if completed != "" {
			if job.CompletedAt, err = query.ParseTimestamp(completed); err != nil {
				return migrate.Page{}, err
			}
		}
		items = append(items, job)
	}
	if err := rows.Err(); err != nil {
		return migrate.Page{}, err
	}
	return migrate.Page{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

// ListResourcesForMigration returns the next batch of backfill candidates:
// ready resources with an object key, not sealed for deletion, and either
// unbound or bound to another location than the target.
func (s *S) ListResourcesForMigration(ctx context.Context, targetLocationID string, limit int) ([]api.Resource, error) {
	if limit <= 0 {
		limit = 32
	}
	rows, err := s.rows(ctx, selectResourcesForMigrationSQL, targetLocationID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]api.Resource, 0)
	for rows.Next() {
		r, err := scanResource(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// GetMigrationJob reads one job by identity. A missing row is ErrNotFound.
func (s *S) GetMigrationJob(ctx context.Context, id string) (migrate.Job, error) {
	rows, err := s.rows(ctx, selectMigrationJobByIDSQL, id)
	if err != nil {
		return migrate.Job{}, err
	}
	defer rows.Close()
	var (
		job                                              migrate.Job
		next, leaseExpires, created, updated, completed string
	)
	if !rows.Next() {
		return migrate.Job{}, api.ErrNotFound
	}
	if err := rows.Scan(&job.ID, &job.ResourceID, &job.UserID, &job.SourceLocationID, &job.TargetLocationID,
		&job.SourceObjectKey, &job.TargetObjectKey, &job.Status, &job.Attempts, &job.LeaseOwner, &leaseExpires,
		&next, &job.LastError, &created, &updated, &completed); err != nil {
		return migrate.Job{}, err
	}
	if job.NextAttemptAt, err = query.ParseTimestamp(next); err != nil {
		return migrate.Job{}, err
	}
	if leaseExpires != "" {
		if job.LeaseExpiresAt, err = query.ParseTimestamp(leaseExpires); err != nil {
			return migrate.Job{}, err
		}
	}
	if job.CreatedAt, err = query.ParseTimestamp(created); err != nil {
		return migrate.Job{}, err
	}
	if job.UpdatedAt, err = query.ParseTimestamp(updated); err != nil {
		return migrate.Job{}, err
	}
	if completed != "" {
		if job.CompletedAt, err = query.ParseTimestamp(completed); err != nil {
			return migrate.Job{}, err
		}
	}
	if err := rows.Err(); err != nil {
		return migrate.Job{}, err
	}
	return job, nil
}

// ResetMigrationJob returns one terminal failed job to pending: it clears the
// lease and error, resets the attempt count and stamps the next attempt. The
// row must still be failed; a concurrent status change leaves it untouched and
// reports ErrNotFound.
func (s *S) ResetMigrationJob(ctx context.Context, id string, next time.Time) error {
	now := s.now()
	affected, err := s.exec(ctx, resetMigrationJobSQL, query.Timestamp(next), query.Timestamp(now), id)
	if err != nil {
		return err
	}
	if affected == 0 {
		return api.ErrNotFound
	}
	return nil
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

// ---------------------------------------------------------------- storage locations

// locationValueDoc is the non-secret placement snapshot persisted in value_json.
// The sealed credential copy (enc:v1: token) rides in Credentials and is never
// decoded by this batch; the placement fields are what a bound resource records.
type locationValueDoc struct {
	Bucket            string `json:"bucket,omitempty"`
	Endpoint          string `json:"endpoint,omitempty"`
	PublicBaseURL     string `json:"public_base_url,omitempty"`
	CDNBaseURL        string `json:"cdn_base_url,omitempty"`
	Credentials       string `json:"credentials,omitempty"`
	Region            string `json:"region,omitempty"`
	S3Preset          string `json:"s3_preset,omitempty"`
	PathStyle         bool   `json:"path_style,omitempty"`
	PathPrefix        string `json:"path_prefix,omitempty"`
	CDNAuthMode       string `json:"cdn_auth_mode,omitempty"`
	RequireCDN        bool   `json:"require_cdn,omitempty"`
	AllowPrivateProxy bool   `json:"allow_private_proxy,omitempty"`
}

// encodeLocationValue builds the persisted value_json snapshot. A non-empty
// ValueJSON passes through after a JSON validity check; this batch neither seals
// nor opens credentials. The non-secret placement fields overlay the snapshot
// so the bound resource can record bucket/endpoint/public URL; an empty ValueJSON
// is assembled from those fields.
func encodeLocationValue(req api.UpsertLocationRequest) (string, error) {
	var doc locationValueDoc
	if len(req.ValueJSON) != 0 {
		if err := json.Unmarshal(req.ValueJSON, &doc); err != nil {
			return "", fmt.Errorf("%w: value_json is not a JSON snapshot", api.ErrInvalidInput)
		}
	}
	if req.Bucket != "" {
		doc.Bucket = req.Bucket
	}
	if req.Endpoint != "" {
		doc.Endpoint = req.Endpoint
	}
	if req.PublicBaseURL != "" {
		doc.PublicBaseURL = req.PublicBaseURL
	}
	if req.CDNBaseURL != "" {
		doc.CDNBaseURL = req.CDNBaseURL
	}
	if req.Region != "" {
		doc.Region = req.Region
	}
	if req.S3Preset != "" {
		doc.S3Preset = req.S3Preset
	}
	doc.PathStyle = req.PathStyle
	if req.PathPrefix != "" {
		doc.PathPrefix = req.PathPrefix
	}
	if req.CDNAuthMode != "" {
		doc.CDNAuthMode = req.CDNAuthMode
	}
	doc.RequireCDN = req.RequireCDN
	doc.AllowPrivateProxy = req.AllowPrivateProxy
	body, err := json.Marshal(doc)
	if err != nil {
		return "", err
	}
	return string(body), nil
}

// decodeLocationValue reads the non-secret placement facts out of a stored
// value_json snapshot. An empty or unreadable snapshot degrades to the zero
// document; a missing fact is never fabricated.
func decodeLocationValue(raw string) locationValueDoc {
	var doc locationValueDoc
	if strings.TrimSpace(raw) == "" {
		return doc
	}
	_ = json.Unmarshal([]byte(raw), &doc)
	return doc
}

// locationRow keeps the raw value_json alongside the public snapshot so the
// legacy placement fallback can match bucket/endpoint without exposing the secret.
type locationRow struct {
	loc       api.StorageLocation
	valueJSON string
	// bucketRaw is the typed bucket column (migration 00096); an empty value
	// degrades to the bucket decoded from value_json for legacy rows.
	bucketRaw string
}

func scanLocationRow(rows Rows) (locationRow, error) {
	var (
		row                         locationRow
		valueJSON, testedDigest     string
		locationDigest, bucketRaw   string
		testedAtText, createdAtText string
		updatedAtText               string
		active                      int64
	)
	if err := rows.Scan(&row.loc.ID, &row.loc.Scope, &row.loc.OwnerID, &row.loc.Provider, &bucketRaw, &locationDigest,
		&valueJSON, &testedDigest, &testedAtText, &active, &createdAtText, &updatedAtText); err != nil {
		return locationRow{}, err
	}
	row.valueJSON = valueJSON
	row.loc.LocationDigest = locationDigest
	row.bucketRaw = strings.TrimSpace(bucketRaw)
	row.loc.TestedDigest = testedDigest
	row.loc.Active = active != 0
	created, err := query.ParseTimestamp(createdAtText)
	if err != nil {
		return locationRow{}, err
	}
	row.loc.CreatedAt = created
	updated, err := query.ParseTimestamp(updatedAtText)
	if err != nil {
		return locationRow{}, err
	}
	row.loc.UpdatedAt = updated
	if testedAtText != "" {
		testedAt, err := query.ParseTimestamp(testedAtText)
		if err != nil {
			return locationRow{}, err
		}
		row.loc.TestedAt = testedAt
	}
	return row, nil
}

func scanLocation(rows Rows) (api.StorageLocation, error) {
	row, err := scanLocationRow(rows)
	return row.loc, err
}

func (s *S) oneLocation(ctx context.Context, statement string, args ...any) (api.StorageLocation, error) {
	rows, err := s.rows(ctx, statement, args...)
	if err != nil {
		return api.StorageLocation{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.StorageLocation{}, err
		}
		return api.StorageLocation{}, api.ErrNotFound
	}
	return scanLocation(rows)
}

// UpsertLocation persists one placement snapshot. The same
// (scope, owner, provider, digest) row is reused idempotently: a replay refreshes
// the stored snapshot in place on the same row ID (credential rotation never
// opens a second location). A new digest deactivates the previous active sibling
// of the same (scope, owner, provider) without deleting it.
func (s *S) UpsertLocation(ctx context.Context, req api.UpsertLocationRequest) (api.StorageLocation, error) {
	req.Scope = strings.TrimSpace(req.Scope)
	req.OwnerID = strings.TrimSpace(req.OwnerID)
	req.Provider = strings.TrimSpace(req.Provider)
	req.LocationDigest = strings.TrimSpace(req.LocationDigest)
	if req.Scope != api.LocationScopePlatform && req.Scope != api.LocationScopeUser {
		return api.StorageLocation{}, fmt.Errorf("%w: location scope must be platform or user", api.ErrInvalidInput)
	}
	if req.Provider == "" || req.LocationDigest == "" {
		return api.StorageLocation{}, fmt.Errorf("%w: provider and location_digest are required", api.ErrInvalidInput)
	}
	if req.Scope == api.LocationScopePlatform {
		req.OwnerID = ""
	}
	valueJSON, err := encodeLocationValue(req)
	if err != nil {
		return api.StorageLocation{}, err
	}
	now := s.now()

	existing, err := s.oneLocation(ctx, selectLocationByDigestSQL, req.Scope, req.OwnerID, req.Provider, req.LocationDigest)
	switch {
	case err == nil:
		if _, err := s.exec(ctx, refreshLocationSnapshotSQL, valueJSON, req.Bucket, query.Timestamp(now), existing.ID); err != nil {
			return api.StorageLocation{}, err
		}
		existing.UpdatedAt = now
		existing.Bucket = req.Bucket
		return existing, nil
	case !errors.Is(err, api.ErrNotFound):
		return api.StorageLocation{}, err
	}

	id, err := s.newID()
	if err != nil {
		return api.StorageLocation{}, err
	}
	if _, err := s.exec(ctx, deactivateLocationSiblingsSQL, query.Timestamp(now), req.Scope, req.OwnerID, req.Provider); err != nil {
		return api.StorageLocation{}, err
	}
	_, err = s.exec(ctx, insertLocationSQL,
		id, req.Scope, req.OwnerID, req.Provider, req.Bucket, req.LocationDigest, valueJSON,
		"", "", 1, query.Timestamp(now), query.Timestamp(now))
	if err != nil {
		return api.StorageLocation{}, err
	}
	return api.StorageLocation{
		ID: id, Scope: req.Scope, OwnerID: req.OwnerID, Provider: req.Provider,
		LocationDigest: req.LocationDigest, Bucket: req.Bucket, Active: true, CreatedAt: now, UpdatedAt: now,
	}, nil
}

// ActivateLocation activates one snapshot and deactivates its siblings under the
// same (scope, owner, provider). A missing row is ErrNotFound.
func (s *S) ActivateLocation(ctx context.Context, locationID string) error {
	locationID = strings.TrimSpace(locationID)
	if locationID == "" {
		return fmt.Errorf("%w: location_id is required", api.ErrInvalidInput)
	}
	existing, err := s.ResolveLocationByID(ctx, locationID)
	if err != nil {
		return err
	}
	now := s.now()
	if _, err := s.exec(ctx, deactivateLocationSiblingsSQL, query.Timestamp(now), existing.Scope, existing.OwnerID, existing.Provider); err != nil {
		return err
	}
	affected, err := s.exec(ctx, activateLocationSQL, query.Timestamp(now), existing.ID)
	if err != nil {
		return err
	}
	if affected == 0 {
		return api.ErrNotFound
	}
	return nil
}

// DeactivateLocation marks one snapshot inactive. A row still referenced by a
// resource is refused with ErrLocationInUse: the referenced row can only be
// deactivated after every binding moves off it; the row is never deleted.
func (s *S) DeactivateLocation(ctx context.Context, locationID string) error {
	locationID = strings.TrimSpace(locationID)
	if locationID == "" {
		return fmt.Errorf("%w: location_id is required", api.ErrInvalidInput)
	}
	referenced, err := s.ReferencedResourceCount(ctx, locationID)
	if err != nil {
		return err
	}
	if referenced > 0 {
		return fmt.Errorf("%w: location %s still backs %d resource(s)", api.ErrLocationInUse, locationID, referenced)
	}
	affected, err := s.exec(ctx, deactivateLocationSQL, query.Timestamp(s.now()), locationID)
	if err != nil {
		return err
	}
	if affected == 0 {
		return api.ErrNotFound
	}
	return nil
}

// RecordLocationTest stamps the tested digest/instant of an existing snapshot.
// A missing row is ErrNotFound.
func (s *S) RecordLocationTest(ctx context.Context, req api.RecordLocationTestRequest) error {
	req.LocationID = strings.TrimSpace(req.LocationID)
	if req.LocationID == "" {
		return fmt.Errorf("%w: location_id is required", api.ErrInvalidInput)
	}
	now := s.now()
	if req.TestedAt.IsZero() {
		req.TestedAt = now
	}
	affected, err := s.exec(ctx, recordLocationTestSQL,
		req.TestedDigest, query.Timestamp(req.TestedAt), query.Timestamp(now), req.LocationID)
	if err != nil {
		return err
	}
	if affected == 0 {
		return api.ErrNotFound
	}
	return nil
}

// ReferencedResourceCount counts the resources bound to one snapshot.
func (s *S) ReferencedResourceCount(ctx context.Context, locationID string) (int64, error) {
	return s.singleCount(ctx, referencedResourceCountSQL, strings.TrimSpace(locationID))
}

// ResolveLocationByID reads one snapshot by identity. A missing row is ErrNotFound.
func (s *S) ResolveLocationByID(ctx context.Context, locationID string) (api.StorageLocation, error) {
	return s.oneLocation(ctx, selectLocationByIDSQL, strings.TrimSpace(locationID))
}

// ListLocations applies the filter and returns the snapshots, newest first, with
// reference and history counts.
func (s *S) ListLocations(ctx context.Context, filter api.LocationFilter) ([]api.LocationPublicInfo, error) {
	var clauses []string
	var args []any
	if filter.Scope != "" {
		clauses = append(clauses, "scope = ?")
		args = append(args, filter.Scope)
	}
	if filter.OwnerID != "" {
		clauses = append(clauses, "owner_id = ?")
		args = append(args, filter.OwnerID)
	}
	if filter.Provider != "" {
		clauses = append(clauses, "provider = ?")
		args = append(args, filter.Provider)
	}
	switch filter.Active {
	case "active":
		clauses = append(clauses, "active = 1")
	case "inactive":
		clauses = append(clauses, "active = 0")
	}
	where := ""
	if len(clauses) > 0 {
		where = " WHERE " + strings.Join(clauses, " AND ")
	}
	rows, err := s.rows(ctx, listLocationsSQL+where+" "+locationOrderCreatedDescSQL, args...)
	if err != nil {
		return nil, err
	}
	// Read the snapshot rows first and close the cursor before the per-row count
	// queries: the SQLite test fixture holds one connection, and an inner query
	// while the outer rows are open would deadlock on that connection.
	locals := make([]api.StorageLocation, 0)
	for rows.Next() {
		row, err := scanLocationRow(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		locals = append(locals, row.loc)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()

	items := make([]api.LocationPublicInfo, 0, len(locals))
	for _, loc := range locals {
		referenced, err := s.ReferencedResourceCount(ctx, loc.ID)
		if err != nil {
			return nil, err
		}
		history, err := s.singleCount(ctx, locationHistoryCountSQL, loc.Scope, loc.OwnerID, loc.Provider)
		if err != nil {
			return nil, err
		}
		items = append(items, api.LocationPublicInfo{
			StorageLocation:         loc,
			ReferencedResourceCount: referenced,
			HistoryCount:            history,
		})
	}
	return items, nil
}

// FindLegacyLocationByPlacement resolves an unbound legacy resource by its
// recorded provider/endpoint/bucket facts. Rows are checked oldest first; a
// match must agree on every non-empty fact. It returns ErrNotFound when no
// snapshot matches, so the caller marks the resource legacy instead of
// fabricating a location.
func (s *S) FindLegacyLocationByPlacement(ctx context.Context, provider, endpoint, bucket string) (api.StorageLocation, error) {
	provider = strings.TrimSpace(provider)
	endpoint = strings.TrimSpace(endpoint)
	bucket = strings.TrimSpace(bucket)
	if provider == "" {
		return api.StorageLocation{}, fmt.Errorf("%w: provider is required", api.ErrInvalidInput)
	}
	rows, err := s.rows(ctx, legacyLocationByProviderSQL, provider)
	if err != nil {
		return api.StorageLocation{}, err
	}
	defer rows.Close()
	for rows.Next() {
		row, err := scanLocationRow(rows)
		if err != nil {
			return api.StorageLocation{}, err
		}
		doc := decodeLocationValue(row.valueJSON)
		if bucket != "" && locationBucket(row, doc) != bucket {
			continue
		}
		if endpoint != "" && doc.Endpoint != endpoint {
			continue
		}
		return row.loc, nil
	}
	if err := rows.Err(); err != nil {
		return api.StorageLocation{}, err
	}
	return api.StorageLocation{}, api.ErrNotFound
}

// ActivePlatformLocation reads the single active platform snapshot a new
// resource binds to. A missing active location returns ok=false: the resource
// stays unbound and the legacy read path keeps its existing behaviour.
func (s *S) ActivePlatformLocation(ctx context.Context) (api.LocationPlacement, bool, error) {
	rows, err := s.rows(ctx, activePlatformLocationSQL, api.LocationScopePlatform, "", 1)
	if err != nil {
		return api.LocationPlacement{}, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return api.LocationPlacement{}, false, rows.Err()
	}
	row, err := scanLocationRow(rows)
	if err != nil {
		return api.LocationPlacement{}, false, err
	}
	doc := decodeLocationValue(row.valueJSON)
	return api.LocationPlacement{
		LocationID:    row.loc.ID,
		Provider:      row.loc.Provider,
		Bucket:        locationBucket(row, doc),
		Endpoint:      doc.Endpoint,
		PublicBaseURL: doc.PublicBaseURL,
		Region:        doc.Region,
		S3Preset:      doc.S3Preset,
		PathStyle:     doc.PathStyle,
		PathPrefix:    doc.PathPrefix,
	}, true, nil
}

// snapshotFromRow converts one scanned location row into the public snapshot
// facts plus the sealed credential copy. A missing fact stays empty, never fabricated.
// locationBucket resolves the bucket fact of one scanned row: the typed
// migration 00096 column wins; an empty column degrades to the value_json
// document for legacy rows, never fabricating an unknown bucket.
func locationBucket(row locationRow, doc locationValueDoc) string {
	if row.bucketRaw != "" {
		return row.bucketRaw
	}
	return doc.Bucket
}

// snapshotFromRow converts one scanned location row into the public snapshot
// facts plus the sealed credential copy. A missing fact stays empty, never fabricated.
func snapshotFromRow(row locationRow) api.LocationSnapshot {
	doc := decodeLocationValue(row.valueJSON)
	return api.LocationSnapshot{
		LocationID:        row.loc.ID,
		Provider:          row.loc.Provider,
		Active:            row.loc.Active,
		Bucket:            locationBucket(row, doc),
		Endpoint:          doc.Endpoint,
		PublicBaseURL:     doc.PublicBaseURL,
		CDNBaseURL:        doc.CDNBaseURL,
		Credentials:       doc.Credentials,
		Region:            doc.Region,
		S3Preset:          doc.S3Preset,
		PathStyle:         doc.PathStyle,
		PathPrefix:        doc.PathPrefix,
		CDNAuthMode:       doc.CDNAuthMode,
		RequireCDN:        doc.RequireCDN,
		AllowPrivateProxy: doc.AllowPrivateProxy,
	}
}

// ResolveSnapshotByID reads one snapshot with its decoded placement facts and
// sealed credential copy. A missing row is ErrNotFound.
func (s *S) ResolveSnapshotByID(ctx context.Context, locationID string) (api.LocationSnapshot, error) {
	rows, err := s.rows(ctx, selectLocationByIDSQL, strings.TrimSpace(locationID))
	if err != nil {
		return api.LocationSnapshot{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.LocationSnapshot{}, err
		}
		return api.LocationSnapshot{}, api.ErrNotFound
	}
	row, err := scanLocationRow(rows)
	if err != nil {
		return api.LocationSnapshot{}, err
	}
	return snapshotFromRow(row), nil
}

// FindLegacySnapshotByPlacement resolves an unbound legacy resource by its
// recorded provider/endpoint/bucket facts, returning the snapshot facts and
// sealed credential copy. ErrNotFound when no snapshot matches.
func (s *S) FindLegacySnapshotByPlacement(ctx context.Context, provider, endpoint, bucket string) (api.LocationSnapshot, error) {
	provider = strings.TrimSpace(provider)
	endpoint = strings.TrimSpace(endpoint)
	bucket = strings.TrimSpace(bucket)
	if provider == "" {
		return api.LocationSnapshot{}, fmt.Errorf("%w: provider is required", api.ErrInvalidInput)
	}
	rows, err := s.rows(ctx, legacyLocationByProviderSQL, provider)
	if err != nil {
		return api.LocationSnapshot{}, err
	}
	defer rows.Close()
	for rows.Next() {
		row, err := scanLocationRow(rows)
		if err != nil {
			return api.LocationSnapshot{}, err
		}
		doc := decodeLocationValue(row.valueJSON)
		if bucket != "" && locationBucket(row, doc) != bucket {
			continue
		}
		if endpoint != "" && doc.Endpoint != endpoint {
			continue
		}
		return snapshotFromRow(row), nil
	}
	if err := rows.Err(); err != nil {
		return api.LocationSnapshot{}, err
	}
	return api.LocationSnapshot{}, api.ErrNotFound
}

// ActivePlatformSnapshot reads the single active platform snapshot with its
// decoded facts and sealed credential copy. A missing active location returns
// ok=false.
func (s *S) ActivePlatformSnapshot(ctx context.Context) (api.LocationSnapshot, bool, error) {
	rows, err := s.rows(ctx, activePlatformLocationSQL, api.LocationScopePlatform, "", 1)
	if err != nil {
		return api.LocationSnapshot{}, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return api.LocationSnapshot{}, false, rows.Err()
	}
	row, err := scanLocationRow(rows)
	if err != nil {
		return api.LocationSnapshot{}, false, err
	}
	return snapshotFromRow(row), true, nil
}

// ---------------------------------------------------------------- user OSS settings

func scanUserOSSSetting(rows Rows) (api.UserOSSSetting, error) {
	var (
		row            api.UserOSSSetting
		enabled        int64
		createdAtText  string
		credentialsEnc string
	)
	if err := rows.Scan(&row.ID, &row.UserID, &row.Version, &row.Provider, &enabled,
		&row.LocationID, &credentialsEnc, &createdAtText); err != nil {
		return api.UserOSSSetting{}, err
	}
	row.Enabled = enabled != 0
	row.CredentialsEnc = credentialsEnc
	created, err := query.ParseTimestamp(createdAtText)
	if err != nil {
		return api.UserOSSSetting{}, err
	}
	row.CreatedAt = created
	return row, nil
}

// LatestUserOSSSetting reads the active (newest) revision. ErrNotFound when the
// user has never saved a setting.
func (s *S) LatestUserOSSSetting(ctx context.Context, userID string) (api.UserOSSSetting, error) {
	rows, err := s.rows(ctx, latestUserOSSSettingSQL, strings.TrimSpace(userID))
	if err != nil {
		return api.UserOSSSetting{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.UserOSSSetting{}, err
		}
		return api.UserOSSSetting{}, api.ErrNotFound
	}
	return scanUserOSSSetting(rows)
}

// ListUserOSSSettings returns every revision newest first.
func (s *S) ListUserOSSSettings(ctx context.Context, userID string) ([]api.UserOSSSetting, error) {
	rows, err := s.rows(ctx, listUserOSSSettingsSQL, strings.TrimSpace(userID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.UserOSSSetting
	for rows.Next() {
		row, err := scanUserOSSSetting(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// InsertUserOSSSetting appends one revision. The version is the previous
// revision's plus one, assigned atomically inside the insert transaction;
// existing rows are never updated or deleted. The persisted row with its
// assigned version is returned.
func (s *S) InsertUserOSSSetting(ctx context.Context, setting api.UserOSSSetting) (api.UserOSSSetting, error) {
	setting.UserID = strings.TrimSpace(setting.UserID)
	setting.Provider = strings.TrimSpace(setting.Provider)
	if setting.UserID == "" || setting.Provider == "" {
		return api.UserOSSSetting{}, fmt.Errorf("%w: user_id and provider are required", api.ErrInvalidInput)
	}
	if setting.ID == "" {
		id, err := s.newID()
		if err != nil {
			return api.UserOSSSetting{}, err
		}
		setting.ID = id
	}
	now := s.now()
	setting.CreatedAt = now
	enabled := int64(0)
	if setting.Enabled {
		enabled = 1
	}
	err := s.db.Atomic(ctx, func(tx tx.Tx) error {
		var maxVersion int32
		rows, err := tx.Query(ctx, maxUserOSSVersionSQL, setting.UserID)
		if err != nil {
			return err
		}
		if rows.Next() {
			if err := rows.Scan(&maxVersion); err != nil {
				rows.Close()
				return err
			}
		} else if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		setting.Version = maxVersion + 1
		_, err = tx.Exec(ctx, insertUserOSSSettingSQL,
			setting.ID, setting.UserID, setting.Version, setting.Provider, enabled,
			setting.LocationID, setting.CredentialsEnc,
			query.Timestamp(now), query.Timestamp(now))
		return err
	})
	return setting, err
}
