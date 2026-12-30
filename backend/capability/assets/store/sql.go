package store

// The statements below are the entire write/read surface of capability/assets.
// Every placeholder is portable `?`; the dialect rebinds it to `$n`.
const (
	resourceColumns = `id, user_id, kind, object_key, stored_bytes, ingest_mode,
	playback_status, playback_object_key, thumbnail_status, upload_key, created_at,
	storage_location, mime_type, size_bytes, provider, bucket, public_url, status,
	storage_location_id,
	container, video_codec, audio_codec, width, height, duration_ms,
	fast_start, needs_transcode, probed_at, probe_error, delete_sealed_at,
	(SELECT COUNT(*) FROM resource_deletion_jobs j
	 WHERE j.resource_id = resources.id AND j.status IN ('pending', 'failed')) AS deletion_pending,
	COALESCE((SELECT j.last_error FROM resource_deletion_jobs j
	 WHERE j.resource_id = resources.id AND j.status = 'failed'
	 ORDER BY j.updated_at DESC, j.id DESC LIMIT 1), '') AS deletion_error`

	// adminProviderExpr / adminBucketExpr derive the physical placement fact the
	// admin management surface shows: the bound storage_locations snapshot wins,
	// the frozen legacy facts columns are the fallback for unbound old resources.
	// An unbound row therefore still shows its recorded facts; the read model
	// never invents a provider or bucket from an empty snapshot.
	adminProviderExpr = `COALESCE(NULLIF(l.provider, ''), NULLIF(r.provider, ''), '')`
	adminBucketExpr   = `COALESCE(NULLIF(l.bucket, ''), NULLIF(r.bucket, ''), '')`

	// adminResourceColumns mirrors resourceColumns for the admin read model. Every
	// base column is prefixed with r to disambiguate against the LEFT JOINed
	// storage_locations row; provider/bucket are derived from the bound snapshot
	// with the legacy facts as fallback. The column order matches scanResource.
	adminResourceColumns = `r.id, r.user_id, r.kind, r.object_key, r.stored_bytes, r.ingest_mode,
	r.playback_status, r.playback_object_key, r.thumbnail_status, r.upload_key, r.created_at,
	r.storage_location, r.mime_type, r.size_bytes, ` + adminProviderExpr + `, ` + adminBucketExpr + `, r.public_url, r.status,
	r.storage_location_id,
	r.container, r.video_codec, r.audio_codec, r.width, r.height, r.duration_ms,
	r.fast_start, r.needs_transcode, r.probed_at, r.probe_error, r.delete_sealed_at,
	(SELECT COUNT(*) FROM resource_deletion_jobs j
	 WHERE j.resource_id = r.id AND j.status IN ('pending', 'failed')) AS deletion_pending,
	COALESCE((SELECT j.last_error FROM resource_deletion_jobs j
	 WHERE j.resource_id = r.id AND j.status = 'failed'
	 ORDER BY j.updated_at DESC, j.id DESC LIMIT 1), '') AS deletion_error`

	// adminResourceFrom joins the frozen facts row to its bound snapshot. The
	// snapshot is the source of truth once bound; facts remain the legacy fallback.
	adminResourceFrom = `FROM resources r
	LEFT JOIN storage_locations l ON l.id = r.storage_location_id`

	insertResourceSQL = `INSERT INTO resources
	(id, user_id, kind, object_key, stored_bytes, ingest_mode, playback_status, playback_object_key, thumbnail_status, upload_key, created_at, updated_at, storage_location,
	 mime_type, size_bytes, provider, bucket, public_url, status, storage_location_id)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	selectResourceByIDSQL = `SELECT ` + resourceColumns + `
	FROM resources WHERE user_id = ? AND id = ?`

	selectResourceByUploadKeySQL = `SELECT ` + resourceColumns + `
	FROM resources WHERE user_id = ? AND upload_key = ?`

	// adminResourceByIDSQL reads one resource by its own identity, with no owner
	// filter: the admin management surface resolves across users.
	adminResourceByIDSQL = `SELECT ` + resourceColumns + `
	FROM resources WHERE id = ?`

	// Admin listing/statistics base statements. The WHERE clause is assembled
	// from the non-empty filter fields (see adminResourceWhere) and appended to
	// these portable statements; placeholders are `?` and rebound per dialect.
	adminResourceCountSQL       = `SELECT COUNT(*) ` + adminResourceFrom
	adminResourceListSQL        = `SELECT ` + adminResourceColumns + ` ` + adminResourceFrom
	resourceOrderCreatedDescSQL = `ORDER BY r.created_at DESC, r.id DESC LIMIT ? OFFSET ?`
	resourceOrderCreatedAscSQL  = `ORDER BY r.created_at ASC, r.id ASC LIMIT ? OFFSET ?`
	resourceOrderBytesDescSQL   = `ORDER BY r.stored_bytes DESC, r.id DESC LIMIT ? OFFSET ?`
	resourceOrderBytesAscSQL    = `ORDER BY r.stored_bytes ASC, r.id ASC LIMIT ? OFFSET ?`
	adminResourceTotalsSQL      = `SELECT COUNT(*),
		COALESCE(SUM(stored_bytes), 0),
		COALESCE(SUM(CASE WHEN size_bytes > 0 THEN size_bytes ELSE stored_bytes END), 0),
		COALESCE(SUM(CASE WHEN storage_location = 'local' THEN stored_bytes ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN storage_location <> 'local' THEN stored_bytes ELSE 0 END), 0)
		FROM resources`
	adminResourceByKindSQL      = `SELECT kind, COUNT(*), COALESCE(SUM(stored_bytes), 0)
	FROM resources GROUP BY kind`
	adminResourceByLocationSQL = `SELECT storage_location, COUNT(*), COALESCE(SUM(stored_bytes), 0)
	FROM resources GROUP BY storage_location`

	// adminUserStorageUsageSQL aggregates active resource count and persisted /
	// logical bytes per owner for the overview read model. Only active (not
	// trashed or sealed) rows count; the owner IN placeholders are bound in the
	// store layer. LogicalBytes mirrors adminResourceTotalsSQL: size_bytes > 0 ?
	// size_bytes : stored_bytes.
	adminUserStorageUsagePrefix = `SELECT user_id, COUNT(*), COALESCE(SUM(stored_bytes), 0),
	COALESCE(SUM(CASE WHEN size_bytes > 0 THEN size_bytes ELSE stored_bytes END), 0)
	FROM resources
	WHERE delete_sealed_at = '' AND user_id IN (`
	adminPendingOffloadSQL = `SELECT COUNT(*) FROM resource_offload_jobs
	WHERE status IN ('pending', 'failed')`
	adminFailedDeletionSQL = `SELECT COUNT(*) FROM resource_deletion_jobs WHERE status = 'failed'`

	// adminResourceByProviderSQL groups by the provider fact derived from the
	// bound snapshot, falling back to the legacy facts column. An empty provider
	// degrades to "local" when the location is local and "remote" otherwise: a
	// missing fact is not fabricated into a concrete provider name.
	adminResourceByProviderSQL = `SELECT
	CASE WHEN NULLIF(` + adminProviderExpr + `, '') <> '' THEN ` + adminProviderExpr + `
	     WHEN r.storage_location = 'local' THEN 'local'
	     ELSE 'remote' END,
	COUNT(*), COALESCE(SUM(r.stored_bytes), 0)
	` + adminResourceFrom + ` GROUP BY 1`

	// adminResourceStatusSQL derives the ready/blocked/uploading counters from
	// existing columns: a sealed, probe-failed or deletion-owned row is blocked;
	// an unsealed, healthy row with an object key is ready; rows still flagged as
	// uploading are not yet materialised.
	adminResourceBlockedSQL = `SELECT COUNT(*) FROM resources r
	WHERE r.delete_sealed_at <> '' OR r.probe_error <> ''
	OR EXISTS (SELECT 1 FROM resource_deletion_jobs j
		WHERE j.resource_id = r.id AND j.status IN ('pending', 'failed'))`
	adminResourceReadySQL = `SELECT COUNT(*) FROM resources r
	WHERE r.delete_sealed_at = '' AND r.probe_error = '' AND r.object_key <> ''
	AND NOT EXISTS (SELECT 1 FROM resource_deletion_jobs j
		WHERE j.resource_id = r.id AND j.status IN ('pending', 'failed'))`
	// In-flight uploads are the assets-owned chunk sessions still open and not
	// expired; the reservation ledger moved to the storagequota capability and
	// its tables are never read here.
	adminUploadingSQL = `SELECT COUNT(*) FROM chunk_upload_sessions
WHERE status = 'open' AND expires_at > ?`

	// selectUserScopeBoundBytesSQL sums the ready resources bound to the caller's
	// own (user-scope) OSS location. It reads only assets-owned tables; the quota
	// tables are never touched here.
	selectUserScopeBoundBytesSQL = `SELECT COALESCE(SUM(r.stored_bytes), 0)
	FROM resources r
	WHERE r.user_id = ? AND r.status = 'ready' AND r.storage_location_id <> ''
	AND EXISTS (SELECT 1 FROM storage_locations l
		WHERE l.id = r.storage_location_id AND l.scope = 'user')`

	// adminOffloadSummarySQL aggregates the offload outbox: pending/failed
	// counts, pending bytes, the oldest pending job and the last failure cause.
	adminOffloadSummarySQL = `SELECT
	COALESCE(SUM(CASE WHEN status = 'pending' THEN 1 ELSE 0 END), 0),
	COALESCE(SUM(CASE WHEN status = 'failed' THEN 1 ELSE 0 END), 0),
	COALESCE(SUM(CASE WHEN status = 'pending' THEN size ELSE 0 END), 0),
	COALESCE(MIN(CASE WHEN status = 'pending' THEN next_attempt_at END), ''),
	COALESCE(MAX(CASE WHEN status = 'failed' THEN last_error END), '')
	FROM resource_offload_jobs`

	// adminDeletionSummarySQL aggregates the deletion outbox the same way.
	adminDeletionSummarySQL = `SELECT
	COALESCE(SUM(CASE WHEN status = 'pending' THEN 1 ELSE 0 END), 0),
	COALESCE(SUM(CASE WHEN status = 'failed' THEN 1 ELSE 0 END), 0),
	COALESCE(MIN(CASE WHEN status = 'pending' THEN next_attempt_at END), ''),
	COALESCE(MAX(CASE WHEN status = 'failed' THEN last_error END), '')
	FROM resource_deletion_jobs`

	// referenceLedgerSQL lists durable consumer bindings of one resource,
	// excluding the reserved scope: index rows (they are an ownership index, not
	// a content reference). The asset name is the title; an external-only ref
	// has no local row here and is not fabricated.
	referenceLedgerSQL = `SELECT ar.ref_id, ar.kind, COALESCE(a.name, '')
	FROM asset_references ar
	LEFT JOIN assets a ON a.id = ar.asset_id
	WHERE ar.resource_id = ? AND substr(ar.kind, 1, 6) <> 'scope:'`
	referenceVersionSQL = `SELECT v.id, 'version', COALESCE(a.name, '')
	FROM asset_versions v LEFT JOIN assets a ON a.id = v.asset_id
	WHERE v.resource_id = ?`
	referenceRepresentationSQL = `SELECT r.id, 'representation', COALESCE(a.name, '')
	FROM asset_representations r
	JOIN asset_versions v ON v.id = r.asset_version_id
	LEFT JOIN assets a ON a.id = v.asset_id
	WHERE r.resource_id = ?`

	selectResourceForDeleteSQL = `SELECT user_id, stored_bytes FROM resources WHERE id = ?`

	deleteResourceSQL = `DELETE FROM resources WHERE id = ?`

	// unsealResourceSQL clears the trash seal of one owned row. The caller has
	// already locked the row and checked that no failed deletion job owns it.
	unsealResourceSQL = `UPDATE resources SET delete_sealed_at = '', status = 'ready', updated_at = ?
	WHERE id = ? AND user_id = ? AND delete_sealed_at <> ''`

	// deletionJobPendingSQL counts failed/pending outbox rows of a resource: a
	// row still owned by a deletion retry cannot be restored to active.
	deletionJobPendingSQL = `SELECT COUNT(*) FROM resource_deletion_jobs
	WHERE resource_id = ? AND status IN ('pending', 'failed')`

	// selectReclaimCandidatesSQL lists the recycle-bin rows whose trash seal is at
	// or before the cutoff (an inclusive boundary: a row sealed exactly at the
	// cutoff is reclaimed). Rows a pending/failed deletion job still owns are
	// excluded: the deletion outbox retries those under its lease, so a retention
	// sweep never races it. The order is stable (oldest trash seal first, then id)
	// so a capped batch always reclaims the oldest trash first.
	selectReclaimCandidatesSQL = `SELECT ` + resourceColumns + `
	FROM resources
	WHERE delete_sealed_at <> '' AND delete_sealed_at <= ?
	AND NOT EXISTS (SELECT 1 FROM resource_deletion_jobs j
	  WHERE j.resource_id = resources.id AND j.status IN ('pending', 'failed'))
	ORDER BY delete_sealed_at ASC, id ASC LIMIT ?`

	// selectUnreferencedCandidatesSQL lists active resources older than the cutoff
	// that still carry no durable reference: no ledger or scope binding, no asset
	// version, no representation, and no pending/failed deletion job. The order
	// is stable (oldest created first, then id) so a capped batch reclaims the
	// longest-orphaned rows first. The deletion arbitration re-checks references
	// inside its own transaction before sealing any of these rows.
	selectUnreferencedCandidatesSQL = `SELECT ` + resourceColumns + `
	FROM resources
	WHERE delete_sealed_at = '' AND object_key <> '' AND created_at <= ?
	AND COALESCE(status, '') NOT IN ('uploading', 'blocked')
	AND NOT EXISTS (SELECT 1 FROM asset_references ar WHERE ar.resource_id = resources.id)
	AND NOT EXISTS (SELECT 1 FROM asset_versions v WHERE v.resource_id = resources.id)
	AND NOT EXISTS (SELECT 1 FROM asset_representations r WHERE r.resource_id = resources.id)
	AND NOT EXISTS (SELECT 1 FROM resource_deletion_jobs j
	  WHERE j.resource_id = resources.id AND j.status IN ('pending', 'failed'))
	ORDER BY created_at ASC, id ASC LIMIT ?`

	selectProbeCandidatesSQL = `SELECT ` + resourceColumns + `
	FROM resources
	WHERE kind IN ('video', 'image') AND probed_at = '' AND object_key <> ''
	AND id > ? ORDER BY id LIMIT ?`

	updateResourceProbeSQL = `UPDATE resources SET
	container = ?, video_codec = ?, audio_codec = ?, width = ?, height = ?,
	duration_ms = ?, fast_start = ?, needs_transcode = ?, probed_at = ?, probe_error = ?, status = ?,
	updated_at = ?
	WHERE id = ?`

	// switchResourceToObjectStorageSQL is a compare-and-swap on the local object
	// key: a resource that was deleted, replaced or already switched is not
	// touched. The playback copy only serves local resources.
	switchResourceToObjectStorageSQL = `UPDATE resources SET
	storage_location = 'object_storage', playback_status = 'none', playback_object_key = '',
	updated_at = ?
	WHERE id = ? AND user_id = ? AND storage_location = 'local' AND object_key = ?`

	// localOffloadBytesSQL sums the outbox rows whose local copy still occupies
	// disk: pending/failed copies waiting for transfer and done copies that are
	// kept until their retention window ends. A removed row has no local copy.
	localOffloadBytesSQL = `SELECT COALESCE(SUM(size), 0) FROM resource_offload_jobs
	WHERE status IN ('pending', 'failed', 'done')`

	// catalogReferencedSQL is the capability's own reference source: asset
	// versions and their representations point at stored resources.
	catalogReferencedSQL = `SELECT
	(SELECT COUNT(*) FROM asset_versions WHERE resource_id = ?) +
	(SELECT COUNT(*) FROM asset_representations WHERE resource_id = ?) +
	(SELECT COUNT(*) FROM asset_references WHERE resource_id = ? AND substr(kind, 1, 6) <> 'scope:')`

	// selectAssetReferenceSQL reads one durable consumer binding by its owner
	// scoped ref id. insertAssetReferenceSQL is idempotent on that key: a
	// replay with an identical target leaves the row untouched, a different
	// target is reported by the read-back comparison.
	selectAssetReferenceSQL = `SELECT resource_id, kind, asset_id, version_id
	FROM asset_references WHERE owner_user_id = ? AND ref_id = ?`

	insertAssetReferenceSQL = `INSERT INTO asset_references
	(ref_id, owner_user_id, resource_id, kind, asset_id, version_id, created_at)
	VALUES (?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT (owner_user_id, ref_id) DO NOTHING`

	releaseAssetReferenceSQL = `DELETE FROM asset_references WHERE owner_user_id = ? AND ref_id = ?`

	// Scope bindings are stored in the capability's durable reference ledger
	// under the reserved "scope:" kind namespace. They are ownership index
	// rows, not content references: reference counts exclude them and a
	// resource delete removes them together with the resource row.
	insertScopeReferenceSQL = `INSERT INTO asset_references
	(ref_id, owner_user_id, resource_id, kind, asset_id, version_id, created_at)
	VALUES (?, ?, ?, ?, '', '', ?)
	ON CONFLICT (owner_user_id, ref_id) DO NOTHING`

	deleteScopeReferenceSQL = `DELETE FROM asset_references
	WHERE owner_user_id = ? AND ref_id = ? AND resource_id = ? AND kind = ?`

	deleteScopeReferencesForResourceSQL = `DELETE FROM asset_references
	WHERE resource_id = ? AND substr(kind, 1, 6) = 'scope:'`

	selectDeleteSealSQL = `SELECT user_id, delete_sealed_at FROM resources WHERE id = ?`

	sealResourceForDeleteSQL = `UPDATE resources SET delete_sealed_at = ?, status = 'blocked', updated_at = ?
	WHERE id = ? AND delete_sealed_at = ''`

	referenceCountForResourceSQL = `SELECT
	(SELECT COUNT(*) FROM asset_references WHERE resource_id = ? AND substr(kind, 1, 6) <> 'scope:') +
	(SELECT COUNT(*) FROM asset_versions WHERE resource_id = ?) +
	(SELECT COUNT(*) FROM asset_representations WHERE resource_id = ?)`

	selectSessionSQL = `SELECT id, user_id, upload_key, total_size, chunk_size, status, parts_json, expires_at
	FROM chunk_upload_sessions WHERE user_id = ? AND upload_key = ?`

	insertSessionSQL = `INSERT INTO chunk_upload_sessions
	(id, user_id, upload_key, total_size, chunk_size, status, parts_json, expires_at, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	updateSessionPartsSQL = `UPDATE chunk_upload_sessions
	SET parts_json = ?, status = ?, updated_at = ? WHERE id = ?`

	deleteSessionSQL = `DELETE FROM chunk_upload_sessions WHERE id = ?`

	countSessionsSQL = `SELECT COUNT(*) FROM chunk_upload_sessions
	WHERE user_id = ? AND status = 'open' AND expires_at > ?`

	upsertDeletionJobSQL = `INSERT INTO resource_deletion_jobs
	(id, resource_id, user_id, object_key, status, attempts, lease_owner, lease_expires_at, next_attempt_at, last_error, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, '', NULL, ?, ?, ?, ?)
	ON CONFLICT (resource_id) DO UPDATE SET
	  status = excluded.status,
	  attempts = excluded.attempts,
	  lease_owner = '',
	  lease_expires_at = NULL,
	  next_attempt_at = excluded.next_attempt_at,
	  last_error = excluded.last_error,
	  updated_at = excluded.updated_at`

	doneDeletionJobSQL = `UPDATE resource_deletion_jobs
	SET status = 'done', lease_owner = '', lease_expires_at = NULL, updated_at = ?
	WHERE resource_id = ?`

	claimDeletionJobsSQL = `UPDATE resource_deletion_jobs
	SET lease_owner = ?, lease_expires_at = ?, updated_at = ?
	WHERE id IN (
	  SELECT id FROM resource_deletion_jobs
	  WHERE status IN ('pending', 'failed')
	    AND next_attempt_at <= ?
	    AND (lease_owner = '' OR lease_expires_at IS NULL OR lease_expires_at <= ?)
	  ORDER BY next_attempt_at
	  LIMIT ?
	)`

	selectClaimedDeletionJobsSQL = `SELECT id, resource_id, user_id, object_key, status, attempts,
	COALESCE(lease_owner, ''), COALESCE(lease_expires_at, ''), next_attempt_at, COALESCE(last_error, '')
	FROM resource_deletion_jobs WHERE lease_owner = ? ORDER BY next_attempt_at LIMIT ?`

	insertOffloadJobSQL = `INSERT INTO resource_offload_jobs
	(id, resource_id, user_id, local_path, size, status, attempts, lease_owner, lease_expires_at, next_attempt_at, last_error, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, '', ?, ?, ?, ?, ?)
	ON CONFLICT (resource_id) DO UPDATE SET
	  id = excluded.id,
	  user_id = excluded.user_id,
	  local_path = excluded.local_path,
	  size = excluded.size,
	  status = excluded.status,
	  attempts = excluded.attempts,
	  lease_owner = '',
	  lease_expires_at = NULL,
	  next_attempt_at = excluded.next_attempt_at,
	  last_error = excluded.last_error,
	  updated_at = excluded.updated_at`

	claimOffloadJobsSQL = `UPDATE resource_offload_jobs
	SET lease_owner = ?, lease_expires_at = ?, updated_at = ?
	WHERE id IN (
	  SELECT id FROM resource_offload_jobs
	  WHERE status IN ('pending', 'failed', 'done')
	    AND next_attempt_at <= ?
	    AND (lease_owner = '' OR lease_expires_at IS NULL OR lease_expires_at <= ?)
	  ORDER BY next_attempt_at
	  LIMIT ?
	)`

	selectClaimedOffloadJobsSQL = `SELECT id, resource_id, user_id, local_path, status, attempts,
	COALESCE(lease_owner, ''), COALESCE(lease_expires_at, ''), next_attempt_at, COALESCE(last_error, '')
	FROM resource_offload_jobs WHERE lease_owner = ? ORDER BY next_attempt_at LIMIT ?`

	finishOffloadJobSQL = `UPDATE resource_offload_jobs
	SET status = ?, last_error = ?, attempts = ?, next_attempt_at = ?, lease_owner = '', lease_expires_at = NULL, updated_at = ?
	WHERE id = ?`

	// Admin operational read surface for the two outboxes. The optional status
	// filter is appended as a single WHERE clause (see ListOffloadJobs /
	// ListDeletionJobs); the default order is created_at DESC, id DESC.
	offloadJobCountSQL  = `SELECT COUNT(*) FROM resource_offload_jobs`
	offloadJobListSQL   = `SELECT id, resource_id, user_id, local_path, size, status, attempts,
		COALESCE(lease_owner, ''), COALESCE(lease_expires_at, ''), next_attempt_at, COALESCE(last_error, ''),
		created_at, updated_at
		FROM resource_offload_jobs`
	deletionJobCountSQL = `SELECT COUNT(*) FROM resource_deletion_jobs`
	deletionJobListSQL  = `SELECT id, resource_id, user_id, object_key, status, attempts,
		COALESCE(lease_owner, ''), COALESCE(lease_expires_at, ''), next_attempt_at, COALESCE(last_error, ''),
		created_at, updated_at
		FROM resource_deletion_jobs`
	jobOrderListSQL     = `ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`

	// --- storage_migration_jobs (B17b) -------------------------------------
	// A move is queued once per (resource_id, target_location_id): a repeated
	// backfill or enqueue hits the unique index and is a no-op.
	insertMigrationJobSQL = `INSERT INTO storage_migration_jobs
		(id, resource_id, user_id, source_location_id, target_location_id, source_object_key, target_object_key,
		 status, attempts, lease_owner, lease_expires_at, next_attempt_at, last_error, created_at, updated_at, completed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (resource_id, target_location_id) DO NOTHING`

	claimMigrationJobsSQL = `UPDATE storage_migration_jobs
		SET status = 'running', lease_owner = ?, lease_expires_at = ?, updated_at = ?
		WHERE id IN (
		  SELECT id FROM storage_migration_jobs
		  WHERE next_attempt_at <= ?
		    AND (lease_owner = '' OR lease_expires_at IS NULL OR lease_expires_at <= ?)
		    AND (status IN ('pending', 'failed') OR status = 'running')
		  ORDER BY next_attempt_at
		  LIMIT ?
		)`

	selectClaimedMigrationJobsSQL = `SELECT id, resource_id, user_id, source_location_id, target_location_id,
		source_object_key, target_object_key, status, attempts, COALESCE(lease_owner, ''), COALESCE(lease_expires_at, ''),
		next_attempt_at, COALESCE(last_error, ''), created_at, updated_at, COALESCE(completed_at, '')
		FROM storage_migration_jobs WHERE lease_owner = ? ORDER BY next_attempt_at LIMIT ?`

	finishMigrationJobSQL = `UPDATE storage_migration_jobs
		SET status = ?, last_error = ?, attempts = ?, next_attempt_at = ?, lease_owner = '', lease_expires_at = NULL,
		    completed_at = ?, updated_at = ?
		WHERE id = ?`

	// succeedMigrationResourceSQL switches the resource binding to the target
	// snapshot only while the row still sits at the source (or stays unbound);
	// a concurrently moved/deleted row is left alone. The job close runs in the
	// same transaction (see SucceedMigrationJob).
	succeedMigrationResourceSQL = `UPDATE resources SET
		storage_location_id = ?, provider = ?, bucket = ?, public_url = ?, updated_at = ?
		WHERE id = ? AND (storage_location_id = ? OR storage_location_id = '')`

	succeedMigrationJobSQL = `UPDATE storage_migration_jobs
		SET status = 'succeeded', last_error = '', attempts = ?, completed_at = ?, lease_owner = '',
		    lease_expires_at = NULL, updated_at = ?
		WHERE id = ? AND status = 'running'`

	migrationJobCountSQL = `SELECT COUNT(*) FROM storage_migration_jobs`
	migrationJobListSQL  = `SELECT id, resource_id, user_id, source_location_id, target_location_id,
		source_object_key, target_object_key, status, attempts, COALESCE(lease_owner, ''), COALESCE(lease_expires_at, ''),
		next_attempt_at, COALESCE(last_error, ''), created_at, updated_at, COALESCE(completed_at, '')
		FROM storage_migration_jobs`
	selectMigrationJobByIDSQL = `SELECT id, resource_id, user_id, source_location_id, target_location_id,
		source_object_key, target_object_key, status, attempts, COALESCE(lease_owner, ''), COALESCE(lease_expires_at, ''),
		next_attempt_at, COALESCE(last_error, ''), created_at, updated_at, COALESCE(completed_at, '')
		FROM storage_migration_jobs WHERE id = ?`
	resetMigrationJobSQL = `UPDATE storage_migration_jobs
		SET status = 'pending', attempts = 0, last_error = '', lease_owner = '', lease_expires_at = NULL,
		    next_attempt_at = ?, completed_at = '', updated_at = ?
		WHERE id = ? AND status = 'failed'`

	// selectResourcesForMigrationSQL lists backfill candidates: ready resources
	// with an object key, not sealed for deletion, and either unbound or still
	// bound to another location than the target.
	selectResourcesForMigrationSQL = `SELECT ` + resourceColumns + `
		FROM resources
		WHERE object_key <> '' AND status = 'ready' AND delete_sealed_at = ''
		AND (storage_location_id = '' OR storage_location_id <> ?)
		ORDER BY created_at ASC, id ASC LIMIT ?`

	insertAssetSQL = `INSERT INTO assets (id, owner_user_id, folder_id, name, kind, status, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?)`

	selectAssetSQL = `SELECT id, owner_user_id, folder_id, name, kind, status, created_at
	FROM assets WHERE id = ?`

	insertAssetFolderSQL = `INSERT INTO asset_folders (id, owner_user_id, parent_id, name, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?)`

	selectAssetVersionSQL = `SELECT id, asset_id, version, resource_id, created_at
	FROM asset_versions WHERE asset_id = ? AND version = ?`

	selectAssetVersionByIDSQL = `SELECT id, asset_id, version, resource_id, created_at
FROM asset_versions WHERE id = ?`

	selectAssetVersionByResourceSQL = `SELECT av.id, av.asset_id, av.version, av.resource_id, av.created_at
FROM asset_versions av JOIN assets a ON a.id = av.asset_id
WHERE av.resource_id = ? AND a.owner_user_id = ?
ORDER BY av.created_at ASC, av.id ASC LIMIT 1`

	nextAssetVersionSQL = `SELECT COALESCE(MAX(version), 0) FROM asset_versions WHERE asset_id = ?`

	insertAssetVersionSQL = `INSERT INTO asset_versions (id, asset_id, version, resource_id, created_at)
	VALUES (?, ?, ?, ?, ?)`

	selectRepresentationsSQL = `SELECT id, asset_version_id, kind, resource_id, created_at
	FROM asset_representations WHERE asset_version_id = ? ORDER BY kind, id`

	insertAssetRepresentationSQL = `INSERT INTO asset_representations (id, asset_version_id, kind, resource_id, created_at)
	VALUES (?, ?, ?, ?, ?)`

	selectAssetFolderSQL = `SELECT id, owner_user_id, parent_id, name, created_at
	FROM asset_folders WHERE id = ?`

	assetFolderColumns             = `id, owner_user_id, parent_id, name, created_at`
	assetFolderCountSQL            = `SELECT COUNT(*) FROM asset_folders`
	assetFolderListSQL             = `SELECT ` + assetFolderColumns + ` FROM asset_folders`
	assetFolderOrderCreatedDescSQL = `ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`
	assetFolderOrderCreatedAscSQL  = `ORDER BY created_at ASC, id ASC LIMIT ? OFFSET ?`
	assetFolderOrderNameAscSQL     = `ORDER BY name ASC, id ASC LIMIT ? OFFSET ?`
	assetFolderOrderNameDescSQL    = `ORDER BY name DESC, id DESC LIMIT ? OFFSET ?`

	// locationColumns lists the storage_locations columns. value_json is the
	// opaque placement snapshot (sealed credential copy included); the read path
	// never scans it into a public DTO. bucket is the typed placement fact
	// promoted out of value_json by migration 00096; an empty column degrades to
	// the value_json document for legacy rows.
	locationColumns = `id, scope, owner_id, provider, bucket, location_digest, value_json,
		tested_digest, tested_at, active, created_at, updated_at`

	insertLocationSQL = `INSERT INTO storage_locations
		(id, scope, owner_id, provider, bucket, location_digest, value_json, tested_digest, tested_at, active, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	selectLocationByIDSQL = `SELECT ` + locationColumns + ` FROM storage_locations WHERE id = ?`

	// selectLocationByDigestSQL reads the existing snapshot of one
	// (scope, owner_id, provider, location_digest) for the idempotent reuse path.
	selectLocationByDigestSQL = `SELECT ` + locationColumns + ` FROM storage_locations
		WHERE scope = ? AND owner_id = ? AND provider = ? AND location_digest = ?`

	// deactivateLocationSiblingsSQL clears the active flag of every other snapshot
	// of the same (scope, owner_id, provider): at most one active row per group.
	deactivateLocationSiblingsSQL = `UPDATE storage_locations SET active = 0, updated_at = ?
		WHERE scope = ? AND owner_id = ? AND provider = ? AND active = 1`

	activateLocationSQL = `UPDATE storage_locations SET active = 1, updated_at = ? WHERE id = ?`

	deactivateLocationSQL = `UPDATE storage_locations SET active = 0, updated_at = ? WHERE id = ?`

	// refreshLocationSnapshotSQL updates the stored snapshot of an existing row in
	// place: credential rotation refreshes value_json on the same row ID and
	// never opens a second location for the placement. bucket is re-persisted
	// from the request so a rotated placement keeps its typed fact in sync.
	refreshLocationSnapshotSQL = `UPDATE storage_locations
		SET value_json = ?, bucket = ?, updated_at = ?
		WHERE id = ?`

	recordLocationTestSQL = `UPDATE storage_locations
		SET tested_digest = ?, tested_at = ?, updated_at = ?
		WHERE id = ?`

	referencedResourceCountSQL = `SELECT COUNT(*) FROM resources WHERE storage_location_id = ?`

	locationHistoryCountSQL = `SELECT COUNT(*) FROM storage_locations
		WHERE scope = ? AND owner_id = ? AND provider = ?`

	// legacyLocationByProviderSQL narrows the legacy placement fallback by provider;
	// the bucket/endpoint match is applied over the decoded value_json in Go, so
	// an unknown placement fact never fabricates a location.
	listLocationsSQL = `SELECT ` + locationColumns + ` FROM storage_locations`

	legacyLocationByProviderSQL = `SELECT ` + locationColumns + ` FROM storage_locations
		WHERE provider = ?`

	// activePlatformLocationSQL reads the single active platform snapshot a new
	// resource binds to. owner_id is '' for platform rows.
	activePlatformLocationSQL = `SELECT ` + locationColumns + ` FROM storage_locations
		WHERE scope = ? AND owner_id = ? AND active = 1
		ORDER BY created_at DESC, id DESC LIMIT ?`

	locationOrderCreatedDescSQL = `ORDER BY created_at DESC, id DESC`

	// user OSS settings are append-only: every save inserts a new version row,
	// existing rows are never updated or deleted. The latest row carries the
	// active configuration; List returns every revision newest first.
	insertUserOSSSettingSQL = `INSERT INTO user_oss_settings
		(id, user_id, version, provider, enabled, location_id, credentials_enc, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`

	latestUserOSSSettingSQL = `SELECT id, user_id, version, provider, enabled, location_id, credentials_enc, created_at
		FROM user_oss_settings WHERE user_id = ?
		ORDER BY version DESC, created_at DESC, id DESC LIMIT 1`

	listUserOSSSettingsSQL = `SELECT id, user_id, version, provider, enabled, location_id, credentials_enc, created_at
		FROM user_oss_settings WHERE user_id = ?
		ORDER BY version DESC, created_at DESC, id DESC`

	maxUserOSSVersionSQL = `SELECT COALESCE(MAX(version), 0) FROM user_oss_settings WHERE user_id = ?`
)
