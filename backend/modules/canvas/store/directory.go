package store

import (
	"context"

	"bashart/backend/foundation/tx"
	"bashart/backend/modules/canvas/api"
)

var _ api.Directory = (*S)(nil)

// List returns the owner's live canvases ordered by updated_at desc. NodeCount
// counts only non-deleted node rows inside the same owner/canvas composite key.
func (s *S) List(ctx context.Context, ownerScope string) ([]api.CanvasSummary, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if ownerScope == "" {
		return nil, ErrEmptyOwnerScope
	}
	rows, err := s.db.Query(ctx, s.bind(canvasListSQL), ownerScope)
	if err != nil {
		return nil, err
	}
	items := []api.CanvasSummary{}
	for rows.Next() {
		var (
			item  api.CanvasSummary
			count int64
		)
		if err := rows.Scan(&item.ID, &item.Title, &item.CreatedAt, &item.UpdatedAt, &count); err != nil {
			_ = rows.Close()
			return nil, err
		}
		item.NodeCount = int(count)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	return items, nil
}

// Create inserts a fresh canvas row at revision 0 with empty content.
func (s *S) Create(ctx context.Context, ownerScope, canvasID, title, now string) (api.CanvasSummary, error) {
	if err := ctx.Err(); err != nil {
		return api.CanvasSummary{}, err
	}
	if ownerScope == "" {
		return api.CanvasSummary{}, ErrEmptyOwnerScope
	}
	if _, err := s.db.Exec(ctx, s.bind(canvasInsertSQL), ownerScope, canvasID, title, now, now); err != nil {
		return api.CanvasSummary{}, err
	}
	return api.CanvasSummary{ID: canvasID, Title: title, NodeCount: 0, CreatedAt: now, UpdatedAt: now}, nil
}

// Rename updates the title of one live canvas and returns its refreshed summary.
func (s *S) Rename(ctx context.Context, ownerScope, canvasID, title, now string) (api.CanvasSummary, error) {
	if err := ctx.Err(); err != nil {
		return api.CanvasSummary{}, err
	}
	if ownerScope == "" {
		return api.CanvasSummary{}, ErrEmptyOwnerScope
	}
	var summary api.CanvasSummary
	err := s.db.Atomic(ctx, func(q tx.Tx) error {
		affected, err := q.Exec(ctx, s.bind(canvasRenameSQL), title, now, ownerScope, canvasID)
		if err != nil {
			return err
		}
		if affected == 0 {
			return api.ErrNotFound
		}
		return readCanvasSummaryTx(ctx, s, q, ownerScope, canvasID, &summary)
	})
	if err != nil {
		return api.CanvasSummary{}, err
	}
	return summary, nil
}

// Delete soft-deletes one live canvas. Its nodes/fields/commands stay in place
// but every snapshot/read path filters deleted_at = ”.
func (s *S) Delete(ctx context.Context, ownerScope, canvasID, now string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if ownerScope == "" {
		return ErrEmptyOwnerScope
	}
	affected, err := s.db.Exec(ctx, s.bind(canvasDeleteSQL), now, now, ownerScope, canvasID)
	if err != nil {
		return err
	}
	if affected == 0 {
		return api.ErrNotFound
	}
	return nil
}

func readCanvasSummaryTx(ctx context.Context, s *S, q tx.Tx, ownerScope, canvasID string, out *api.CanvasSummary) error {
	rows, err := q.Query(ctx, s.bind(canvasSummarySQL), ownerScope, canvasID)
	if err != nil {
		return err
	}
	if !rows.Next() {
		readErr := rows.Err()
		_ = rows.Close()
		if readErr != nil {
			return readErr
		}
		return api.ErrNotFound
	}
	var count int64
	if err := rows.Scan(&out.ID, &out.Title, &out.CreatedAt, &out.UpdatedAt, &count); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	out.NodeCount = int(count)
	return nil
}

const (
	canvasListSQL = `SELECT c.canvas_id, c.title, c.created_at, c.updated_at,
	  (SELECT COUNT(*) FROM canvas_nodes n
	   WHERE n.owner_scope = c.owner_scope AND n.canvas_id = c.canvas_id AND n.deleted = 0)
	FROM canvas_canvases c
	WHERE c.owner_scope = ? AND c.deleted_at = ''
	ORDER BY c.updated_at DESC, c.canvas_id ASC`

	canvasSummarySQL = `SELECT c.canvas_id, c.title, c.created_at, c.updated_at,
	  (SELECT COUNT(*) FROM canvas_nodes n
	   WHERE n.owner_scope = c.owner_scope AND n.canvas_id = c.canvas_id AND n.deleted = 0)
	FROM canvas_canvases c
	WHERE c.owner_scope = ? AND c.canvas_id = ? AND c.deleted_at = ''`

	canvasInsertSQL = `INSERT INTO canvas_canvases
	(owner_scope, canvas_id, revision, title, created_at, updated_at, deleted_at)
	VALUES (?, ?, 0, ?, ?, ?, '')`

	canvasRenameSQL = `UPDATE canvas_canvases SET title = ?, updated_at = ?
	WHERE owner_scope = ? AND canvas_id = ? AND deleted_at = ''`

	canvasDeleteSQL = `UPDATE canvas_canvases SET deleted_at = ?, updated_at = ?
	WHERE owner_scope = ? AND canvas_id = ? AND deleted_at = ''`
)
