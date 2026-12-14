package store

// The statements below are the entire write/read surface of capability/assets.
// Every placeholder is portable `?`; the dialect rebinds it to `$n`.
const (
	insertResourceSQL = `INSERT INTO resources
	(id, user_id, kind, object_key, stored_bytes, ingest_mode, playback_status, playback_object_key, thumbnail_status, upload_key, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	selectResourceByIDSQL = `SELECT id, user_id, kind, object_key, stored_bytes, ingest_mode,
	playback_status, playback_object_key, thumbnail_status, upload_key, created_at
	FROM resources WHERE user_id = ? AND id = ?`

	selectResourceByUploadKeySQL = `SELECT id, user_id, kind, object_key, stored_bytes, ingest_mode,
	playback_status, playback_object_key, thumbnail_status, upload_key, created_at
	FROM resources WHERE user_id = ? AND upload_key = ?`

	deleteResourceSQL = `DELETE FROM resources WHERE id = ?`

	upsertUsageSQL = `INSERT INTO user_storage_states (user_id, used_bytes, updated_at)
	VALUES (?, ?, ?)
	ON CONFLICT (user_id) DO UPDATE SET used_bytes = user_storage_states.used_bytes + ?, updated_at = ?`

	markOverLimitSQL = `UPDATE user_storage_states SET over_limit_since = ?
	WHERE user_id = ? AND over_limit_since IS NULL
	  AND used_bytes > COALESCE((SELECT granted_bytes FROM user_storage_grants WHERE user_id = ?), 0)`

	selectOverSinceSQL = `SELECT COALESCE(over_limit_since, '') FROM user_storage_states WHERE user_id = ?`

	selectSessionSQL = `SELECT id, user_id, upload_key, total_size, chunk_size, status, parts_json, expires_at
	FROM chunk_upload_sessions WHERE user_id = ? AND upload_key = ?`

	insertSessionSQL = `INSERT INTO chunk_upload_sessions
	(id, user_id, upload_key, total_size, chunk_size, status, parts_json, expires_at, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	updateSessionPartsSQL = `UPDATE chunk_upload_sessions
	SET parts_json = ?, status = ?, updated_at = ? WHERE id = ?`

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
	(id, resource_id, user_id, local_path, status, attempts, lease_owner, lease_expires_at, next_attempt_at, last_error, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, '', ?, ?, ?, ?, ?)`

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

	selectAssetVersionSQL = `SELECT id, asset_id, version, resource_id, created_at
	FROM asset_versions WHERE asset_id = ? AND version = ?`

	selectRepresentationsSQL = `SELECT id, asset_version_id, kind, resource_id, created_at
	FROM asset_representations WHERE asset_version_id = ? ORDER BY kind, id`

	selectAssetFolderSQL = `SELECT id, owner_user_id, parent_id, name, created_at
	FROM asset_folders WHERE id = ?`

	insertReservationSQL = `INSERT INTO upload_reservations (id, user_id, size, day, expires_at, created_at)
	VALUES (?, ?, ?, ?, ?, ?)`

	selectUsageSQL = `SELECT
	COALESCE(SUM(CASE WHEN expires_at > ? THEN size ELSE 0 END), 0),
	COALESCE(SUM(CASE WHEN expires_at > ? AND day = ? THEN size ELSE 0 END), 0)
	FROM upload_reservations WHERE user_id = ?`

	selectStateSQL = `SELECT
	COALESCE((SELECT used_bytes FROM user_storage_states WHERE user_id = ?), 0),
	COALESCE((SELECT granted_bytes FROM user_storage_grants WHERE user_id = ?), 0),
	COALESCE((SELECT over_limit_since FROM user_storage_states WHERE user_id = ?), '')`
)
