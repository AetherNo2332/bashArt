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

const folderColumns = `id, project_id, owner_user_id, parent_id, name, created_at, updated_at`

func scanFolder(row interface{ Scan(...any) error }) (api.Folder, error) {
	var (
		f                  api.Folder
		createdRaw, updRaw string
	)
	if err := row.Scan(&f.ID, &f.ProjectID, &f.OwnerUserID, &f.ParentID, &f.Name, &createdRaw, &updRaw); err != nil {
		return api.Folder{}, err
	}
	var err error
	if f.CreatedAt, err = parseStamp(createdRaw); err != nil {
		return api.Folder{}, err
	}
	if f.UpdatedAt, err = parseStamp(updRaw); err != nil {
		return api.Folder{}, err
	}
	return f, nil
}

// bumpRevision advances the project business revision inside the caller's
// transaction. All project content writes call it after verifying the project
// is active and no deletion claim is held.
func (s *S) bumpRevision(ctx context.Context, txn tx.Tx, projectID string, now time.Time) (int64, error) {
	var revision int64
	err := queryOne(ctx, txn, s.sql(`SELECT revision FROM project_projects WHERE id = ?`), []any{projectID}, func(rows tx.Rows) error {
		return rows.Scan(&revision)
	})
	if err != nil {
		return 0, err
	}
	revision++
	if _, err := txn.Exec(ctx, s.sql(`UPDATE project_projects SET revision = ?, updated_at = ? WHERE id = ?`), revision, stamp(now), projectID); err != nil {
		return 0, fmt.Errorf("project/store: bump project revision: %w", err)
	}
	return revision, nil
}

// beginContentWrite locks the project and checks that it is active and not
// under a deletion claim.
func (s *S) beginContentWrite(ctx context.Context, txn tx.Tx, ownerUserID, projectID string) (api.Project, error) {
	p, err := s.lockProject(ctx, txn, ownerUserID, projectID)
	if err != nil {
		return api.Project{}, err
	}
	if p.Status != api.StatusActive {
		return api.Project{}, api.ErrArchived
	}
	if err := s.denyWhileDeleting(ctx, txn, projectID); err != nil {
		return api.Project{}, err
	}
	return p, nil
}

// ListFolders returns the project folder tree in creation order.
func (s *S) ListFolders(ctx context.Context, ownerUserID, projectID string) ([]api.Folder, error) {
	if _, err := s.Project(ctx, ownerUserID, projectID); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, s.sql(`SELECT `+folderColumns+` FROM project_folders WHERE project_id = ? AND owner_user_id = ? ORDER BY created_at ASC, id ASC`), projectID, ownerUserID)
	if err != nil {
		return nil, fmt.Errorf("project/store: list folders: %w", err)
	}
	defer rows.Close()
	out := []api.Folder{}
	for rows.Next() {
		f, err := scanFolder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *S) folderByID(ctx context.Context, q querier, ownerUserID, projectID, folderID string) (api.Folder, error) {
	var f api.Folder
	err := queryOne(ctx, q, s.sql(`SELECT `+folderColumns+` FROM project_folders WHERE id = ? AND project_id = ? AND owner_user_id = ?`),
		[]any{folderID, projectID, ownerUserID}, func(rows tx.Rows) error {
			var scanErr error
			f, scanErr = scanFolder(rows)
			return scanErr
		})
	if errors.Is(err, sql.ErrNoRows) {
		return api.Folder{}, api.ErrNotFound
	}
	if err != nil {
		return api.Folder{}, fmt.Errorf("project/store: folder: %w", err)
	}
	return f, nil
}

func (s *S) siblingNameTaken(ctx context.Context, txn tx.Tx, projectID, parentID, name, exceptID string) (bool, error) {
	var count int
	err := queryOne(ctx, txn, s.sql(`SELECT COUNT(*) FROM project_folders
WHERE project_id = ? AND parent_id = ? AND name = ? AND id <> ?`),
		[]any{projectID, parentID, name, exceptID}, func(rows tx.Rows) error {
			return rows.Scan(&count)
		})
	if err != nil {
		return false, fmt.Errorf("project/store: folder sibling probe: %w", err)
	}
	return count > 0, nil
}

// CreateFolder inserts a folder under a parent that must belong to the same
// project. The sibling name is unique within one parent.
func (s *S) CreateFolder(ctx context.Context, ownerUserID, projectID, folderID, parentID, name string, event api.EventRecord) (api.Folder, error) {
	var out api.Folder
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		if _, err := s.beginContentWrite(ctx, txn, ownerUserID, projectID); err != nil {
			return err
		}
		if parentID != "" {
			if _, err := s.folderByID(ctx, txn, ownerUserID, projectID, parentID); err != nil {
				if errors.Is(err, api.ErrNotFound) {
					return fmt.Errorf("%w: parent folder does not exist in this project", api.ErrInvalid)
				}
				return err
			}
		}
		taken, err := s.siblingNameTaken(ctx, txn, projectID, parentID, name, "")
		if err != nil {
			return err
		}
		if taken {
			return fmt.Errorf("%w: a folder with this name already exists in the parent", api.ErrConflict)
		}
		now := event.At
		f := api.Folder{ID: folderID, ProjectID: projectID, OwnerUserID: ownerUserID,
			ParentID: parentID, Name: name, CreatedAt: now, UpdatedAt: now}
		if _, err := txn.Exec(ctx, s.sql(`INSERT INTO project_folders (id, project_id, owner_user_id, parent_id, name, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`), f.ID, f.ProjectID, f.OwnerUserID, f.ParentID, f.Name, stamp(f.CreatedAt), stamp(f.UpdatedAt)); err != nil {
			return fmt.Errorf("project/store: create folder: %w", err)
		}
		revision, err := s.bumpRevision(ctx, txn, projectID, now)
		if err != nil {
			return err
		}
		if err := s.insertEvent(ctx, txn, projectID, ownerUserID, revision, event); err != nil {
			return err
		}
		out = f
		return nil
	})
	if err != nil {
		return api.Folder{}, err
	}
	return out, nil
}

// RenameFolder changes a folder name; sibling uniqueness is enforced in the
// same transaction.
func (s *S) RenameFolder(ctx context.Context, ownerUserID, projectID, folderID, name string, event api.EventRecord) (api.Folder, error) {
	var out api.Folder
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		if _, err := s.beginContentWrite(ctx, txn, ownerUserID, projectID); err != nil {
			return err
		}
		f, err := s.folderByID(ctx, txn, ownerUserID, projectID, folderID)
		if err != nil {
			return err
		}
		if f.Name == name {
			out = f
			return nil
		}
		taken, err := s.siblingNameTaken(ctx, txn, projectID, f.ParentID, name, folderID)
		if err != nil {
			return err
		}
		if taken {
			return fmt.Errorf("%w: a folder with this name already exists in the parent", api.ErrConflict)
		}
		f.Name = name
		f.UpdatedAt = event.At
		if _, err := txn.Exec(ctx, s.sql(`UPDATE project_folders SET name = ?, updated_at = ? WHERE id = ? AND project_id = ?`),
			f.Name, stamp(f.UpdatedAt), f.ID, projectID); err != nil {
			return fmt.Errorf("project/store: rename folder: %w", err)
		}
		revision, err := s.bumpRevision(ctx, txn, projectID, event.At)
		if err != nil {
			return err
		}
		if err := s.insertEvent(ctx, txn, projectID, ownerUserID, revision, event); err != nil {
			return err
		}
		out = f
		return nil
	})
	if err != nil {
		return api.Folder{}, err
	}
	return out, nil
}

// MoveFolder re-parents a folder inside the same project. The target may be
// the root (empty parent); it must exist in this project and must not be the
// folder itself or one of its descendants.
func (s *S) MoveFolder(ctx context.Context, ownerUserID, projectID, folderID, newParentID string, event api.EventRecord) (api.Folder, error) {
	var out api.Folder
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		if _, err := s.beginContentWrite(ctx, txn, ownerUserID, projectID); err != nil {
			return err
		}
		f, err := s.folderByID(ctx, txn, ownerUserID, projectID, folderID)
		if err != nil {
			return err
		}
		if newParentID != "" {
			if _, err := s.folderByID(ctx, txn, ownerUserID, projectID, newParentID); err != nil {
				if errors.Is(err, api.ErrNotFound) {
					return fmt.Errorf("%w: target folder does not exist in this project", api.ErrInvalid)
				}
				return err
			}
		}
		if newParentID == f.ParentID {
			out = f
			return nil
		}
		if newParentID != "" {
			// Walk from the new parent up to the root. Meeting the folder being
			// moved means the new parent is inside its own subtree.
			cursor := newParentID
			steps := 0
			for cursor != "" {
				if cursor == folderID {
					return fmt.Errorf("%w: moving this folder under its descendant would create a cycle", api.ErrInvalid)
				}
				steps++
				if steps > 10000 {
					return fmt.Errorf("%w: folder ancestry is too deep or inconsistent", api.ErrInvalid)
				}
				parent, err := s.folderByID(ctx, txn, ownerUserID, projectID, cursor)
				if err != nil {
					return err
				}
				cursor = parent.ParentID
			}
		}
		taken, err := s.siblingNameTaken(ctx, txn, projectID, newParentID, f.Name, folderID)
		if err != nil {
			return err
		}
		if taken {
			return fmt.Errorf("%w: a folder with this name already exists in the target parent", api.ErrConflict)
		}
		f.ParentID = newParentID
		f.UpdatedAt = event.At
		if _, err := txn.Exec(ctx, s.sql(`UPDATE project_folders SET parent_id = ?, updated_at = ? WHERE id = ? AND project_id = ?`),
			f.ParentID, stamp(f.UpdatedAt), f.ID, projectID); err != nil {
			return fmt.Errorf("project/store: move folder: %w", err)
		}
		revision, err := s.bumpRevision(ctx, txn, projectID, event.At)
		if err != nil {
			return err
		}
		if err := s.insertEvent(ctx, txn, projectID, ownerUserID, revision, event); err != nil {
			return err
		}
		out = f
		return nil
	})
	if err != nil {
		return api.Folder{}, err
	}
	return out, nil
}

// DeleteFolder removes an empty folder. A folder that still has child folders
// or asset links is refused so no link ever dangles without its folder.
func (s *S) DeleteFolder(ctx context.Context, ownerUserID, projectID, folderID string, event api.EventRecord) error {
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		if _, err := s.beginContentWrite(ctx, txn, ownerUserID, projectID); err != nil {
			return err
		}
		if _, err := s.folderByID(ctx, txn, ownerUserID, projectID, folderID); err != nil {
			return err
		}
		var children, links int
		err := queryOne(ctx, txn, s.sql(`SELECT
 (SELECT COUNT(*) FROM project_folders WHERE project_id = ? AND parent_id = ?),
 (SELECT COUNT(*) FROM project_asset_links WHERE project_id = ? AND folder_id = ?)`),
			[]any{projectID, folderID, projectID, folderID}, func(rows tx.Rows) error {
				return rows.Scan(&children, &links)
			})
		if err != nil {
			return fmt.Errorf("project/store: folder content probe: %w", err)
		}
		if children > 0 || links > 0 {
			return fmt.Errorf("%w: folder is not empty", api.ErrConflict)
		}
		if _, err := txn.Exec(ctx, s.sql(`DELETE FROM project_folders WHERE id = ? AND project_id = ?`), folderID, projectID); err != nil {
			return fmt.Errorf("project/store: delete folder: %w", err)
		}
		revision, err := s.bumpRevision(ctx, txn, projectID, event.At)
		if err != nil {
			return err
		}
		return s.insertEvent(ctx, txn, projectID, ownerUserID, revision, event)
	})
}
