// Package contracttest exercises the project service contract through its
// public api only. The factory supplied by the consuming test owns the store
// and the externally owned test doubles (assets Pin/reference ledger, occupancy,
// admin access, audit); this package checks the project-level semantics.
package contracttest

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/modules/project/api"
)

// Contract is the aggregate the project module offers other domains and its
// own surface: management service plus the write gate and facts read edge.
type Contract interface {
	api.Service
	api.WriteGate
	api.ProjectFacts
}

func principal() api.Principal {
	return api.Principal{UserID: "user-a", OwnerKind: "user", Actor: "user-a"}
}

func otherPrincipal() api.Principal {
	return api.Principal{UserID: "user-b", OwnerKind: "user", Actor: "user-b"}
}

// Run executes the project contract suite against fresh services.
func Run(t *testing.T, newService func(t *testing.T) Contract) {
	t.Helper()
	ctx := context.Background()

	t.Run("create_replay_detail_and_list", func(t *testing.T) {
		svc := newService(t)
		first, err := svc.CreateProject(ctx, principal(), api.CreateProjectRequest{Name: "Alpha", IdempotencyKey: "contract-create-1"})
		if err != nil || first.Replayed || first.Project.ID == "" || first.Project.Status != api.StatusActive {
			t.Fatalf("first=%+v err=%v", first, err)
		}
		replay, err := svc.CreateProject(ctx, principal(), api.CreateProjectRequest{Name: "Alpha", IdempotencyKey: "contract-create-1"})
		if err != nil || !replay.Replayed || replay.Project.ID != first.Project.ID {
			t.Fatalf("replay=%+v err=%v", replay, err)
		}
		if _, err := svc.CreateProject(ctx, principal(), api.CreateProjectRequest{Name: "Other", IdempotencyKey: "contract-create-1"}); !errors.Is(err, api.ErrConflict) {
			t.Fatalf("same key different name err=%v", err)
		}
		if _, err := svc.CreateProject(ctx, otherPrincipal(), api.CreateProjectRequest{Name: "Alpha", IdempotencyKey: "contract-create-1"}); err != nil {
			// The key is owner-scoped: another owner may use the same key.
			t.Fatalf("owner-scoped key err=%v", err)
		}
		if page, err := svc.ListProjects(ctx, otherPrincipal(), api.ListQuery{}); err != nil || len(page.Items) != 1 || page.Items[0].OwnerUserID != "user-b" {
			t.Fatalf("other owner list=%+v err=%v", page, err)
		}
		if _, err := svc.GetProject(ctx, otherPrincipal(), first.Project.ID); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("foreign detail err=%v", err)
		}
		detail, err := svc.GetProject(ctx, principal(), first.Project.ID)
		if err != nil || detail.Project.ID != first.Project.ID || detail.Folders == nil || detail.AssetLinks == nil {
			t.Fatalf("detail=%+v err=%v", detail, err)
		}
		if _, err := svc.CreateProject(ctx, principal(), api.CreateProjectRequest{Name: "Beta", IdempotencyKey: "contract-create-2"}); err != nil {
			t.Fatal(err)
		}
		page, err := svc.ListProjects(ctx, principal(), api.ListQuery{Limit: 1})
		if err != nil || len(page.Items) != 1 || page.NextCursor == "" {
			t.Fatalf("page=%+v err=%v", page, err)
		}
		next, err := svc.ListProjects(ctx, principal(), api.ListQuery{Limit: 1, Cursor: page.NextCursor})
		if err != nil || len(next.Items) != 1 || next.Items[0].ID == page.Items[0].ID || next.NextCursor != "" {
			t.Fatalf("next=%+v err=%v", next, err)
		}
	})

	t.Run("rename_archive_and_write_gate", func(t *testing.T) {
		svc := newService(t)
		created, err := svc.CreateProject(ctx, principal(), api.CreateProjectRequest{Name: "Gate", IdempotencyKey: "contract-gate-1"})
		if err != nil {
			t.Fatal(err)
		}
		p := created.Project
		if _, err := svc.RenameProject(ctx, principal(), p.ID, "Gate2", p.Revision+5); !errors.Is(err, api.ErrRevisionConflict) {
			t.Fatalf("stale rename err=%v", err)
		}
		renamed, err := svc.RenameProject(ctx, principal(), p.ID, "Gate2", p.Revision)
		if err != nil || renamed.Revision != p.Revision+1 {
			t.Fatalf("rename=%+v err=%v", renamed, err)
		}
		lease, err := svc.BeginWrite(ctx, principal(), api.WriteIntent{ProjectID: p.ID, Kind: api.WriteKindContent, TargetID: "draft-1", ExpectedRevision: renamed.Revision})
		if err != nil || lease.Revision != renamed.Revision+1 {
			t.Fatalf("lease=%+v err=%v", lease, err)
		}
		if _, err := svc.ArchiveProject(ctx, principal(), p.ID, 0); !errors.Is(err, api.ErrWriteBusy) {
			t.Fatalf("archive with live claim err=%v", err)
		}
		receipt, err := svc.CommitWrite(ctx, principal(), lease.ID)
		if err != nil || receipt.Revision != lease.Revision {
			t.Fatalf("receipt=%+v err=%v", receipt, err)
		}
		archived, err := svc.ArchiveProject(ctx, principal(), p.ID, receipt.Revision)
		if err != nil || archived.Status != api.StatusArchived {
			t.Fatalf("archive=%+v err=%v", archived, err)
		}
		if _, err := svc.CommitWrite(ctx, principal(), lease.ID); !errors.Is(err, api.ErrArchived) {
			t.Fatalf("commit after archive err=%v", err)
		}
		if _, err := svc.BeginWrite(ctx, principal(), api.WriteIntent{ProjectID: p.ID, Kind: api.WriteKindDispatch}); !errors.Is(err, api.ErrArchived) {
			t.Fatalf("dispatch after archive err=%v", err)
		}
		if _, err := svc.RenameProject(ctx, principal(), p.ID, "Nope", 0); !errors.Is(err, api.ErrArchived) {
			t.Fatalf("rename after archive err=%v", err)
		}
		note, err := svc.AppendHistory(ctx, principal(), p.ID, api.HistoryNote{Action: "task.settled", TargetID: "task-1", Summary: "settled"})
		if err != nil || note.Revision != archived.Revision {
			t.Fatalf("history note=%+v err=%v", note, err)
		}
		after, err := svc.ReadProject(ctx, principal(), p.ID)
		if err != nil || after.Revision != archived.Revision || after.Status != api.StatusArchived {
			t.Fatalf("history changed project=%+v err=%v", after, err)
		}
		history, err := svc.History(ctx, principal(), p.ID, 50)
		if err != nil || len(history) == 0 {
			t.Fatalf("history=%+v err=%v", history, err)
		}
	})

	t.Run("folders_tree_and_asset_pin_unlink", func(t *testing.T) {
		svc := newService(t)
		created, err := svc.CreateProject(ctx, principal(), api.CreateProjectRequest{Name: "Tree", IdempotencyKey: "contract-tree-1"})
		if err != nil {
			t.Fatal(err)
		}
		p := created.Project
		root, err := svc.CreateFolder(ctx, principal(), p.ID, api.CreateFolderRequest{Name: "Root"})
		if err != nil {
			t.Fatal(err)
		}
		child, err := svc.CreateFolder(ctx, principal(), p.ID, api.CreateFolderRequest{ParentID: root.ID, Name: "Child"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreateFolder(ctx, principal(), p.ID, api.CreateFolderRequest{Name: "Root"}); !errors.Is(err, api.ErrConflict) {
			t.Fatalf("duplicate sibling err=%v", err)
		}
		if _, err := svc.MoveFolder(ctx, principal(), p.ID, root.ID, child.ID); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("cycle move err=%v", err)
		}
		if err := svc.DeleteFolder(ctx, principal(), p.ID, root.ID); !errors.Is(err, api.ErrConflict) {
			t.Fatalf("delete non-empty folder err=%v", err)
		}
		if _, err := svc.LinkAsset(ctx, principal(), p.ID, api.LinkAssetRequest{AssetID: "asset-1", Version: 999}); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("wrong asset version err=%v", err)
		}
		link, err := svc.LinkAsset(ctx, principal(), p.ID, api.LinkAssetRequest{FolderID: child.ID, AssetID: "asset-1", Version: 2})
		if err != nil || link.AssetVersionID != "v-2" || link.ResourceID != "res-1" {
			t.Fatalf("link=%+v err=%v", link, err)
		}
		if _, err := svc.UnlinkAsset(ctx, otherPrincipal(), p.ID, link.ID); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("foreign unlink err=%v", err)
		}
		if _, err := svc.UnlinkAsset(ctx, principal(), p.ID, link.ID); err != nil {
			t.Fatalf("unlink: %v", err)
		}
		if err := svc.DeleteFolder(ctx, principal(), p.ID, child.ID); err != nil {
			t.Fatalf("delete freed child: %v", err)
		}
		links, err := svc.ListAssetLinks(ctx, principal(), p.ID)
		if err != nil || len(links) != 0 {
			t.Fatalf("links=%+v err=%v", links, err)
		}
	})

	t.Run("canvas_bind_unlink", func(t *testing.T) {
		svc := newService(t)
		created, err := svc.CreateProject(ctx, principal(), api.CreateProjectRequest{Name: "Canvas", IdempotencyKey: "contract-canvas-1"})
		if err != nil {
			t.Fatal(err)
		}
		p := created.Project

		if _, err := svc.LinkCanvas(ctx, principal(), p.ID, api.LinkCanvasRequest{CanvasID: "  "}); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("blank canvas err=%v", err)
		}
		link, err := svc.LinkCanvas(ctx, principal(), p.ID, api.LinkCanvasRequest{CanvasID: "canvas-c1"})
		if err != nil {
			t.Fatalf("bind: %v", err)
		}
		if link.CanvasID != "canvas-c1" {
			t.Fatalf("link=%+v", link)
		}
		summaries, err := svc.ListCanvasLinks(ctx, principal(), p.ID)
		if err != nil || len(summaries) != 1 || summaries[0].ID != "canvas-c1" {
			t.Fatalf("summaries=%+v err=%v", summaries, err)
		}
		detail, err := svc.GetProject(ctx, principal(), p.ID)
		if err != nil || len(detail.Canvases) != 1 || detail.Canvases[0].ID != "canvas-c1" {
			t.Fatalf("detail=%+v err=%v", detail, err)
		}
		if _, err := svc.LinkCanvas(ctx, principal(), p.ID, api.LinkCanvasRequest{CanvasID: "canvas-c1"}); !errors.Is(err, api.ErrConflict) {
			t.Fatalf("rebind err=%v", err)
		}
		if _, err := svc.UnlinkCanvas(ctx, otherPrincipal(), p.ID, "canvas-c1"); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("foreign unbind err=%v", err)
		}
		if _, err := svc.UnlinkCanvas(ctx, principal(), p.ID, "canvas-c1"); err != nil {
			t.Fatalf("unbind: %v", err)
		}
		summaries, err = svc.ListCanvasLinks(ctx, principal(), p.ID)
		if err != nil || len(summaries) != 0 {
			t.Fatalf("summaries after unbind=%+v err=%v", summaries, err)
		}
		if _, err := svc.ArchiveProject(ctx, principal(), p.ID, 0); err != nil {
			t.Fatalf("archive: %v", err)
		}
		if _, err := svc.LinkCanvas(ctx, principal(), p.ID, api.LinkCanvasRequest{CanvasID: "canvas-c2"}); !errors.Is(err, api.ErrArchived) {
			t.Fatalf("bind after archive err=%v", err)
		}
	})

	t.Run("admin_summary_requires_gate", func(t *testing.T) {
		svc := newService(t)
		if _, err := svc.CreateProject(ctx, principal(), api.CreateProjectRequest{Name: "Summary", IdempotencyKey: "contract-summary-1"}); err != nil {
			t.Fatal(err)
		}
		summary, err := svc.AdminSummary(ctx, principal())
		if err != nil {
			t.Fatalf("admin summary: %v", err)
		}
		if summary.Projects != 1 {
			t.Fatalf("summary=%+v", summary)
		}
	})

	t.Run("delete_with_clear_occupancy", func(t *testing.T) {
		svc := newService(t)
		created, err := svc.CreateProject(ctx, principal(), api.CreateProjectRequest{Name: "Delete", IdempotencyKey: "contract-delete-1"})
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.DeleteProject(ctx, principal(), created.Project.ID); err != nil {
			t.Fatalf("delete: %v", err)
		}
		if _, err := svc.GetProject(ctx, principal(), created.Project.ID); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("deleted project read err=%v", err)
		}
	})
}
