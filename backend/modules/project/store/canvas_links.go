package store

import (
	"context"
	"errors"
	"fmt"

	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
	"bashart/backend/modules/project/api"
)

const canvasLinkColumns = `id, project_id, owner_user_id, canvas_id, created_at, updated_at`

func scanCanvasLink(row interface{ Scan(...any) error }) (api.CanvasLink, error) {
	var (
		l                  api.CanvasLink
		createdRaw, updRaw string
	)
	if err := row.Scan(&l.ID, &l.ProjectID, &l.OwnerUserID, &l.CanvasID, &createdRaw, &updRaw); err != nil {
		return api.CanvasLink{}, err
	}
	var err error
	if l.CreatedAt, err = parseStamp(createdRaw); err != nil {
		return api.CanvasLink{}, err
	}
	if l.UpdatedAt, err = parseStamp(updRaw); err != nil {
		return api.CanvasLink{}, err
	}
	return l, nil
}

// ListCanvasLinks returns the project's canvas bindings in creation order.
func (s *S) ListCanvasLinks(ctx context.Context, ownerUserID, projectID string) ([]api.CanvasLink, error) {
	if _, err := s.Project(ctx, ownerUserID, projectID); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+canvasLinkColumns+` FROM project_canvas_links
WHERE project_id = ? AND owner_user_id = ? ORDER BY created_at ASC, id ASC`, projectID, ownerUserID)
	if err != nil {
		return nil, fmt.Errorf("project/store: list canvas links: %w", err)
	}
	defer rows.Close()
	out := []api.CanvasLink{}
	for rows.Next() {
		l, err := scanCanvasLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// InsertCanvasLink binds one canvas to the project. The project must be active
// and not under a deletion claim; the same canvas may not be linked twice into
// this project, and a canvas already bound to another project is refused.
func (s *S) InsertCanvasLink(ctx context.Context, link api.CanvasLink, event api.EventRecord) error {
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		if _, err := s.beginContentWrite(ctx, txn, link.OwnerUserID, link.ProjectID); err != nil {
			return err
		}
		var boundProject string
		err := queryOne(ctx, txn, `SELECT project_id FROM project_canvas_links WHERE canvas_id = ?`,
			[]any{link.CanvasID}, func(rows tx.Rows) error {
				return rows.Scan(&boundProject)
			})
		switch {
		case err == nil:
			return fmt.Errorf("%w: canvas is already bound to a project", api.ErrConflict)
		case !errors.Is(err, sqldb.ErrNoRows):
			return err
		}
		now := event.At
		link.CreatedAt = now
		link.UpdatedAt = now
		if _, err := txn.Exec(ctx, `INSERT INTO project_canvas_links
(id, project_id, owner_user_id, canvas_id, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?)`,
			link.ID, link.ProjectID, link.OwnerUserID, link.CanvasID, stamp(link.CreatedAt), stamp(link.UpdatedAt)); err != nil {
			return fmt.Errorf("project/store: insert canvas link: %w", err)
		}
		revision, err := s.bumpRevision(ctx, txn, link.ProjectID, now)
		if err != nil {
			return err
		}
		return s.insertEvent(ctx, txn, link.ProjectID, link.OwnerUserID, revision, event)
	})
}

// DeleteCanvasLink removes one project-to-canvas binding. The project must be
// active; a missing binding is ErrNotFound.
func (s *S) DeleteCanvasLink(ctx context.Context, ownerUserID, projectID, canvasID string, event api.EventRecord) (api.CanvasLink, error) {
	var out api.CanvasLink
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		if _, err := s.beginContentWrite(ctx, txn, ownerUserID, projectID); err != nil {
			return err
		}
		l, err := s.canvasLinkByID(ctx, txn, ownerUserID, projectID, canvasID)
		if err != nil {
			return err
		}
		if _, err := txn.Exec(ctx, `DELETE FROM project_canvas_links WHERE project_id = ? AND owner_user_id = ? AND canvas_id = ?`,
			projectID, ownerUserID, canvasID); err != nil {
			return fmt.Errorf("project/store: delete canvas link: %w", err)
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
		return api.CanvasLink{}, err
	}
	return out, nil
}

func (s *S) canvasLinkByID(ctx context.Context, q querier, ownerUserID, projectID, canvasID string) (api.CanvasLink, error) {
	var l api.CanvasLink
	err := queryOne(ctx, q, `SELECT `+canvasLinkColumns+` FROM project_canvas_links
WHERE project_id = ? AND owner_user_id = ? AND canvas_id = ?`, []any{projectID, ownerUserID, canvasID}, func(rows tx.Rows) error {
		var scanErr error
		l, scanErr = scanCanvasLink(rows)
		return scanErr
	})
	if errors.Is(err, sqldb.ErrNoRows) {
		return api.CanvasLink{}, api.ErrNotFound
	}
	if err != nil {
		return api.CanvasLink{}, fmt.Errorf("project/store: canvas link: %w", err)
	}
	return l, nil
}
