package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"bashart/backend/foundation/tx"
	"bashart/backend/modules/project/api"
)

// ListHistory returns the latest project history rows in chronological order.
// The project must be visible to the owner.
func (s *S) ListHistory(ctx context.Context, ownerUserID, projectID string, limit int) ([]api.HistoryEntry, error) {
	if _, err := s.Project(ctx, ownerUserID, projectID); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > api.MaxHistoryEntries {
		limit = api.MaxHistoryEntries
	}
	rows, err := s.db.Query(ctx, s.sql(`SELECT id, project_id, revision, actor_user_id, action, target_type, target_id, summary, metadata_json, created_at
FROM project_events WHERE project_id = ? AND owner_user_id = ? ORDER BY created_at DESC, id DESC LIMIT ?`),
		projectID, ownerUserID, limit)
	if err != nil {
		return nil, fmt.Errorf("project/store: list history: %w", err)
	}
	defer rows.Close()
	out := []api.HistoryEntry{}
	for rows.Next() {
		entry, err := scanHistory(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Reverse to chronological order.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

func scanHistory(row interface{ Scan(...any) error }) (api.HistoryEntry, error) {
	var (
		e           api.HistoryEntry
		metadataRaw string
		createdRaw  string
	)
	if err := row.Scan(&e.ID, &e.ProjectID, &e.Revision, &e.ActorUserID, &e.Action, &e.TargetType,
		&e.TargetID, &e.Summary, &metadataRaw, &createdRaw); err != nil {
		return api.HistoryEntry{}, err
	}
	t, err := parseStamp(createdRaw)
	if err != nil {
		return api.HistoryEntry{}, err
	}
	e.CreatedAt = t
	if strings.TrimSpace(metadataRaw) != "" && metadataRaw != "{}" {
		if err := json.Unmarshal([]byte(metadataRaw), &e.Metadata); err != nil {
			return api.HistoryEntry{}, fmt.Errorf("project/store: decode event metadata: %w", err)
		}
	}
	return e, nil
}

// AppendHistory appends a task completion or billing history note. It is
// allowed on archived projects and only inserts a history row: it never
// updates project content, status, revision or write claims. It still takes
// the project write lock first, so a concurrent delete cannot delete the
// project between the revision read and the history insert (no orphan row and
// no history inserted after deletion won).
func (s *S) AppendHistory(ctx context.Context, ownerUserID, projectID string, event api.EventRecord) (api.HistoryEntry, error) {
	var out api.HistoryEntry
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		p, err := s.lockProject(ctx, txn, ownerUserID, projectID)
		if err != nil {
			return err
		}
		revision := p.Revision
		if err := s.insertEvent(ctx, txn, projectID, ownerUserID, revision, event); err != nil {
			return err
		}
		out = api.HistoryEntry{ID: event.ID, ProjectID: projectID, Revision: revision,
			ActorUserID: event.ActorUserID, Action: event.Action, TargetType: event.TargetType,
			TargetID: event.TargetID, Summary: event.Summary, Metadata: event.Metadata, CreatedAt: event.At}
		return nil
	})
	if err != nil {
		return api.HistoryEntry{}, err
	}
	return out, nil
}

// AdminSummary returns the controlled administrative counts derived only from
// project-owned tables. There is deliberately no canvas/drama linkage counter.
func (s *S) AdminSummary(ctx context.Context) (api.AdminSummary, error) {
	var out api.AdminSummary
	err := queryOne(ctx, s.db, s.sql(`SELECT
 (SELECT COUNT(*) FROM project_projects),
 (SELECT COUNT(*) FROM project_projects WHERE status = ?),
 (SELECT COUNT(*) FROM project_projects WHERE status = ?),
 (SELECT COUNT(*) FROM project_folders),
 (SELECT COUNT(*) FROM project_asset_links),
 (SELECT COUNT(*) FROM project_events),
 (SELECT COUNT(*) FROM project_reference_releases WHERE state = 'pending')`),
		[]any{api.StatusActive, api.StatusArchived}, func(rows tx.Rows) error {
			return rows.Scan(&out.Projects, &out.ActiveProjects, &out.ArchivedProjects, &out.Folders,
				&out.AssetLinks, &out.HistoryEntries, &out.PendingReferenceReleases)
		})
	if err != nil {
		return api.AdminSummary{}, fmt.Errorf("project/store: admin summary: %w", err)
	}
	return out, nil
}
