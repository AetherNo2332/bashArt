package store

// The statements below are the entire write/read surface of capability/assets.
// Every placeholder is portable `?`; the dialect rebinds it to `$n`.
const (
	resourceColumns = `id, user_id, kind, object_key, stored_bytes, ingest_mode,
	playback_status, playback_object_key, thumbnail_status, upload_key, created_at,
	storage_location, container, video_codec, audio_codec, width, height, duration_ms,
	fast_start, needs_transcode, probed_at, probe_error, delete_sealed_at,
	(SELECT COUNT(*) FROM resource_deletion_jobs j
	 WHERE j.resource_id = resources.id AND j.status IN ('pending', 'failed')) AS deletion_pending,
	COALESCE((SELECT j.last_error FROM resource_deletion_jobs j
	 WHERE j.resource_id = resources.id AND j.status = 'failed'
	 ORDER BY j.updated_at DESC, j.id DESC LIMIT 1), '') AS deletion_error`

	insertResourceSQL = `INSERT INTO resources
	(id, user_id, kind, object_key, stored_bytes, ingest_mode, playback_status, playback_object_key, thumbnail_status, upload_key, created_at, updated_at, storage_location)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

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
	adminResourceCountSQL       = `SELECT COUNT(*) FROM resources`
	adminResourceListSQL        = `SELECT ` + resourceColumns + ` FROM resources`
	resourceOrderCreatedDescSQL = `ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`
	resourceOrderCreatedAscSQL  = `ORDER BY created_at ASC, id ASC LIMIT ? OFFSET ?`
	resourceOrderBytesDescSQL   = `ORDER BY stored_bytes DESC, id DESC LIMIT ? OFFSET ?`
	resourceOrderBytesAscSQL    = `ORDER BY stored_bytes ASC, id ASC LIMIT ? OFFSET ?`
	adminResourceTotalsSQL      = `SELECT COUNT(*), COALESCE(SUM(stored_bytes), 0) FROM resources`
	adminResourceByKindSQL      = `SELECT kind, COUNT(*), COALESCE(SUM(stored_bytes), 0)
	FROM resources GROUP BY kind`
	adminResourceByLocationSQL = `SELECT storage_location, COUNT(*), COALESCE(SUM(stored_bytes), 0)
	FROM resources GROUP BY storage_location`
	adminPendingOffloadSQL = `SELECT COUNT(*) FROM resource_offload_jobs
	WHERE status IN ('pending', 'failed')`
	adminFailedDeletionSQL = `SELECT COUNT(*) FROM resource_deletion_jobs WHERE status = 'failed'`

	selectResourceForDeleteSQL = `SELECT user_id, stored_bytes FROM resources WHERE id = ?`

	deleteResourceSQL = `DELETE FROM resources WHERE id = ?`

	// unsealResourceSQL clears the trash seal of one owned row. The caller has
	// already locked the row and checked that no failed deletion job owns it.
	unsealResourceSQL = `UPDATE resources SET delete_sealed_at = '', updated_at = ?
	WHERE id = ? AND user_id = ? AND delete_sealed_at <> ''`

	// deletionJobPendingSQL counts failed/pending outbox rows of a resource: a
	// row still owned by a deletion retry cannot be restored to active.
	deletionJobPendingSQL = `SELECT COUNT(*) FROM resource_deletion_jobs
	WHERE resource_id = ? AND status IN ('pending', 'failed')`

	selectProbeCandidatesSQL = `SELECT ` + resourceColumns + `
	FROM resources
	WHERE kind IN ('video', 'image') AND probed_at = '' AND object_key <> ''
	AND id > ? ORDER BY id LIMIT ?`

	updateResourceProbeSQL = `UPDATE resources SET
	container = ?, video_codec = ?, audio_codec = ?, width = ?, height = ?,
	duration_ms = ?, fast_start = ?, needs_transcode = ?, probed_at = ?, probe_error = ?,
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

	sealResourceForDeleteSQL = `UPDATE resources SET delete_sealed_at = ?, updated_at = ?
	WHERE id = ? AND delete_sealed_at = ''`

	referenceCountForResourceSQL = `SELECT
	(SELECT COUNT(*) FROM asset_references WHERE resource_id = ? AND substr(kind, 1, 6) <> 'scope:') +
	(SELECT COUNT(*) FROM asset_versions WHERE resource_id = ?) +
	(SELECT COUNT(*) FROM asset_representations WHERE resource_id = ?)`

	upsertUsageSQL = `INSERT INTO user_storage_states (user_id, used_bytes, updated_at)
	VALUES (?, ?, ?)
	ON CONFLICT (user_id) DO UPDATE SET used_bytes = user_storage_states.used_bytes + ?, updated_at = ?`

	// markOverLimitSQL starts the grace clock on the first over-limit state.
	// The effective grant is granted_bytes when positive, else the finite
	// default base grant: a missing or zero grant row is not unlimited.
	markOverLimitSQL = `UPDATE user_storage_states SET over_limit_since = ?
	WHERE user_id = ? AND over_limit_since IS NULL
	  AND used_bytes > COALESCE(
	    (SELECT CASE WHEN granted_bytes > 0 THEN granted_bytes ELSE ? END FROM user_storage_grants WHERE user_id = ?),
	    ?)`

	// clearOverLimitSQL removes the grace clock once the account is back within
	// its effective grant (a delete reclaimed bytes, or a grant was raised).
	clearOverLimitSQL = `UPDATE user_storage_states SET over_limit_since = NULL, updated_at = ?
	WHERE user_id = ? AND over_limit_since IS NOT NULL
	  AND used_bytes <= COALESCE(
	    (SELECT CASE WHEN granted_bytes > 0 THEN granted_bytes ELSE ? END FROM user_storage_grants WHERE user_id = ?),
	    ?)`

	// reclaimUsageSQL subtracts one deleted resource's bytes, clamping at zero
	// so a row that was never committed cannot drive the counter negative.
	reclaimUsageSQL = `UPDATE user_storage_states
	SET used_bytes = CASE WHEN used_bytes >= ? THEN used_bytes - ? ELSE 0 END, updated_at = ?
	WHERE user_id = ?`

	selectOverSinceSQL = `SELECT COALESCE(over_limit_since, '') FROM user_storage_states WHERE user_id = ?`

	upsertGrantSQL = `INSERT INTO user_storage_grants (user_id, granted_bytes, created_at, updated_at)
	VALUES (?, ?, ?, ?)
	ON CONFLICT (user_id) DO UPDATE SET granted_bytes = excluded.granted_bytes, updated_at = excluded.updated_at`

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

	insertReservationSQL = `INSERT INTO upload_reservations (id, user_id, size, day, upload_key, expires_at, created_at)
	VALUES (?, ?, ?, ?, ?, ?, ?)`

	selectReservationSQL = `SELECT id, user_id, size, day, upload_key, expires_at, created_at
	FROM upload_reservations WHERE user_id = ? AND upload_key = ?`

	deleteReservationSQL = `DELETE FROM upload_reservations WHERE user_id = ? AND upload_key = ?`

	selectUsageSQL = `SELECT
	COALESCE(SUM(CASE WHEN expires_at > ? THEN size ELSE 0 END), 0),
	COALESCE(SUM(CASE WHEN expires_at > ? AND day = ? THEN size ELSE 0 END), 0)
	FROM upload_reservations WHERE user_id = ?`

	selectStateSQL = `SELECT
	COALESCE((SELECT used_bytes FROM user_storage_states WHERE user_id = ?), 0),
	COALESCE((SELECT granted_bytes FROM user_storage_grants WHERE user_id = ?), 0),
	COALESCE((SELECT over_limit_since FROM user_storage_states WHERE user_id = ?), '')`
)
