package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"bashart/backend/foundation/tx"
	"bashart/backend/modules/project/api"
)

const assetLinkColumns = `id, project_id, owner_user_id, folder_id, asset_id, asset_version_id, version, resource_id, created_at, updated_at`

func scanAssetLink(row interface{ Scan(...any) error }) (api.AssetLink, error) {
	var (
		l                  api.AssetLink
		createdRaw, updRaw string
	)
	if err := row.Scan(&l.ID, &l.ProjectID, &l.OwnerUserID, &l.FolderID, &l.AssetID, &l.AssetVersionID,
		&l.Version, &l.ResourceID, &createdRaw, &updRaw); err != nil {
		return api.AssetLink{}, err
	}
	var err error
	if l.CreatedAt, err = parseStamp(createdRaw); err != nil {
		return api.AssetLink{}, err
	}
	if l.UpdatedAt, err = parseStamp(updRaw); err != nil {
		return api.AssetLink{}, err
	}
	return l, nil
}

// ListAssetLinks returns the project's asset-version links in creation order.
func (s *S) ListAssetLinks(ctx context.Context, ownerUserID, projectID string) ([]api.AssetLink, error) {
	if _, err := s.Project(ctx, ownerUserID, projectID); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, s.sql(`SELECT `+assetLinkColumns+` FROM project_asset_links
WHERE project_id = ? AND owner_user_id = ? ORDER BY created_at ASC, id ASC`), projectID, ownerUserID)
	if err != nil {
		return nil, fmt.Errorf("project/store: list asset links: %w", err)
	}
	defer rows.Close()
	out := []api.AssetLink{}
	for rows.Next() {
		l, err := scanAssetLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// InsertAssetLink inserts one project-to-asset-version link. The link must
// already carry the pinned asset version facts returned by the assets Pin port.
// A folder, when supplied, must belong to the same project; the same asset
// version may be linked only once per project.
func (s *S) InsertAssetLink(ctx context.Context, link api.AssetLink, event api.EventRecord) error {
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		if _, err := s.beginContentWrite(ctx, txn, link.OwnerUserID, link.ProjectID); err != nil {
			return err
		}
		if link.FolderID != "" {
			if _, err := s.folderByID(ctx, txn, link.OwnerUserID, link.ProjectID, link.FolderID); err != nil {
				if errors.Is(err, api.ErrNotFound) {
					return fmt.Errorf("%w: folder does not exist in this project", api.ErrInvalid)
				}
				return err
			}
		}
		var existing string
		err := queryOne(ctx, txn, s.sql(`SELECT id FROM project_asset_links
WHERE project_id = ? AND asset_id = ? AND asset_version_id = ?`),
			[]any{link.ProjectID, link.AssetID, link.AssetVersionID}, func(rows tx.Rows) error {
				return rows.Scan(&existing)
			})
		if err == nil {
			return fmt.Errorf("%w: this asset version is already linked to the project", api.ErrConflict)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		now := event.At
		link.CreatedAt = now
		link.UpdatedAt = now
		if _, err := txn.Exec(ctx, s.sql(`INSERT INTO project_asset_links
(id, project_id, owner_user_id, folder_id, asset_id, asset_version_id, version, resource_id, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
			link.ID, link.ProjectID, link.OwnerUserID, link.FolderID, link.AssetID, link.AssetVersionID,
			link.Version, link.ResourceID, stamp(link.CreatedAt), stamp(link.UpdatedAt)); err != nil {
			return fmt.Errorf("project/store: insert asset link: %w", err)
		}
		revision, err := s.bumpRevision(ctx, txn, link.ProjectID, now)
		if err != nil {
			return err
		}
		return s.insertEvent(ctx, txn, link.ProjectID, link.OwnerUserID, revision, event)
	})
}

// MoveAssetLink moves a link to another folder of the same project. An empty
// folder moves it out of any folder (project root). A folder from another
// project, or a folder id that does not exist here, is refused.
func (s *S) MoveAssetLink(ctx context.Context, ownerUserID, projectID, linkID, folderID string, event api.EventRecord) (api.AssetLink, error) {
	var out api.AssetLink
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		if _, err := s.beginContentWrite(ctx, txn, ownerUserID, projectID); err != nil {
			return err
		}
		l, err := s.assetLinkByID(ctx, txn, ownerUserID, projectID, linkID)
		if err != nil {
			return err
		}
		if folderID != "" {
			if _, err := s.folderByID(ctx, txn, ownerUserID, projectID, folderID); err != nil {
				if errors.Is(err, api.ErrNotFound) {
					return fmt.Errorf("%w: target folder does not exist in this project", api.ErrInvalid)
				}
				return err
			}
		}
		if l.FolderID == folderID {
			out = l
			return nil
		}
		l.FolderID = folderID
		l.UpdatedAt = event.At
		if _, err := txn.Exec(ctx, s.sql(`UPDATE project_asset_links SET folder_id = ?, updated_at = ? WHERE id = ? AND project_id = ?`),
			l.FolderID, stamp(l.UpdatedAt), l.ID, projectID); err != nil {
			return fmt.Errorf("project/store: move asset link: %w", err)
		}
		revision, err := s.bumpRevision(ctx, txn, projectID, event.At)
		if err != nil {
			return err
		}
		if err := s.insertEvent(ctx, txn, projectID, ownerUserID, revision, event); err != nil {
			return err
		}
		out = l
		return nil
	})
	if err != nil {
		return api.AssetLink{}, err
	}
	return out, nil
}

func (s *S) assetLinkByID(ctx context.Context, q querier, ownerUserID, projectID, linkID string) (api.AssetLink, error) {
	var l api.AssetLink
	err := queryOne(ctx, q, s.sql(`SELECT `+assetLinkColumns+` FROM project_asset_links
WHERE id = ? AND project_id = ? AND owner_user_id = ?`), []any{linkID, projectID, ownerUserID}, func(rows tx.Rows) error {
		var scanErr error
		l, scanErr = scanAssetLink(rows)
		return scanErr
	})
	if errors.Is(err, sql.ErrNoRows) {
		return api.AssetLink{}, api.ErrNotFound
	}
	if err != nil {
		return api.AssetLink{}, fmt.Errorf("project/store: asset link: %w", err)
	}
	return l, nil
}

// DeleteAssetLink removes one link (unbind) and records a durable release
// outbox row for its reference id, all in the same transaction. It never
// deletes the asset or the resource: that is the assets capability's decision.
func (s *S) DeleteAssetLink(ctx context.Context, ownerUserID, projectID, linkID string, event api.EventRecord) (api.AssetLink, api.ReleaseRecord, error) {
	var (
		out     api.AssetLink
		release api.ReleaseRecord
	)
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		if _, err := s.beginContentWrite(ctx, txn, ownerUserID, projectID); err != nil {
			return err
		}
		l, err := s.assetLinkByID(ctx, txn, ownerUserID, projectID, linkID)
		if err != nil {
			return err
		}
		if _, err := txn.Exec(ctx, s.sql(`DELETE FROM project_asset_links WHERE id = ? AND project_id = ?`), linkID, projectID); err != nil {
			return fmt.Errorf("project/store: delete asset link: %w", err)
		}
		release = api.ReleaseRecord{ID: "release:" + l.ID, ProjectID: projectID, OwnerUserID: ownerUserID,
			RefID: l.ID, ResourceID: l.ResourceID, AssetID: l.AssetID, VersionID: l.AssetVersionID}
		if _, err := txn.Exec(ctx, s.sql(`INSERT INTO project_reference_releases
(id, project_id, owner_user_id, ref_id, resource_id, asset_id, version_id, state, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, 'pending', ?)`),
			release.ID, release.ProjectID, release.OwnerUserID, release.RefID, release.ResourceID,
			release.AssetID, release.VersionID, stamp(event.At)); err != nil {
			return fmt.Errorf("project/store: enqueue reference release: %w", err)
		}
		revision, err := s.bumpRevision(ctx, txn, projectID, event.At)
		if err != nil {
			return err
		}
		if err := s.insertEvent(ctx, txn, projectID, ownerUserID, revision, event); err != nil {
			return err
		}
		out = l
		return nil
	})
	if err != nil {
		return api.AssetLink{}, api.ReleaseRecord{}, err
	}
	return out, release, nil
}

// PendingReleases lists the reference release outbox rows still awaiting the
// assets owned ledger's confirmation.
func (s *S) PendingReleases(ctx context.Context, projectID string, limit int) ([]api.ReleaseRecord, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(ctx, s.sql(`SELECT id, project_id, owner_user_id, ref_id, resource_id, asset_id, version_id
FROM project_reference_releases WHERE project_id = ? AND state = 'pending' ORDER BY created_at ASC, id ASC LIMIT ?`), projectID, limit)
	if err != nil {
		return nil, fmt.Errorf("project/store: pending releases: %w", err)
	}
	defer rows.Close()
	out := []api.ReleaseRecord{}
	for rows.Next() {
		var r api.ReleaseRecord
		if err := rows.Scan(&r.ID, &r.ProjectID, &r.OwnerUserID, &r.RefID, &r.ResourceID, &r.AssetID, &r.VersionID); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// MarkReferenceReleased confirms the assets ledger accepted the release.
func (s *S) MarkReferenceReleased(ctx context.Context, releaseID string, at time.Time) error {
	if _, err := s.db.Exec(ctx, s.sql(`UPDATE project_reference_releases SET state = 'released', released_at = ? WHERE id = ? AND state = 'pending'`), stamp(at), releaseID); err != nil {
		return fmt.Errorf("project/store: mark reference released: %w", err)
	}
	return nil
}
