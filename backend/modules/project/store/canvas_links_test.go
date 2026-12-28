package store_test

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/modules/project/api"
)

func TestSQLite_CanvasLinkRoundTripAndConstraints(t *testing.T) {
	ctx := context.Background()
	f := newStoreFixture(t)
	p := f.createProject("user-a", "CanvasLinks")

	link := api.CanvasLink{ID: "cl-1", ProjectID: p.ID, OwnerUserID: "user-a", CanvasID: "canvas-c1"}
	if err := f.st.InsertCanvasLink(ctx, link, canvasLinkEvent(f, "user-a", "canvas.link", link.ID)); err != nil {
		t.Fatalf("insert canvas link: %v", err)
	}

	links, err := f.st.ListCanvasLinks(ctx, "user-a", p.ID)
	if err != nil || len(links) != 1 || links[0].CanvasID != "canvas-c1" {
		t.Fatalf("links=%+v err=%v", links, err)
	}
	if _, err := f.st.ListCanvasLinks(ctx, "user-b", p.ID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign list err=%v", err)
	}

	counts, err := f.st.ContentCounts(ctx, "user-a", p.ID)
	if err != nil || counts.CanvasLinks != 1 {
		t.Fatalf("counts=%+v err=%v", counts, err)
	}

	// Same canvas linked into the same project again conflicts.
	if err := f.st.InsertCanvasLink(ctx, api.CanvasLink{ID: "cl-dup", ProjectID: p.ID, OwnerUserID: "user-a", CanvasID: "canvas-c1"},
		canvasLinkEvent(f, "user-a", "canvas.link", "cl-dup")); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("duplicate project+canvas err=%v", err)
	}

	// The same canvas bound to another project conflicts on UNIQUE(canvas_id).
	other := f.createProject("user-a", "OtherCanvas")
	if err := f.st.InsertCanvasLink(ctx, api.CanvasLink{ID: "cl-other", ProjectID: other.ID, OwnerUserID: "user-a", CanvasID: "canvas-c1"},
		canvasLinkEvent(f, "user-a", "canvas.link", "cl-other")); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("cross-project canvas err=%v", err)
	}

	// A held canvas link blocks finalize delete.
	if err := f.st.BeginDelete(ctx, "user-a", p.ID, "del-cl", f.clock.now); err != nil {
		t.Fatalf("begin delete: %v", err)
	}
	if err := f.st.FinalizeDelete(ctx, "user-a", p.ID, "del-cl", f.clock.now); !errors.Is(err, api.ErrInUse) {
		t.Fatalf("finalize with canvas link err=%v", err)
	}
	if err := f.st.ReleaseDeleteClaim(ctx, p.ID, "del-cl"); err != nil {
		t.Fatalf("release claim: %v", err)
	}

	// Unbind removes the binding; foreign unbind is 404.
	if _, err := f.st.DeleteCanvasLink(ctx, "user-b", p.ID, "canvas-c1", canvasLinkEvent(f, "user-b", "canvas.unlink", "canvas-c1")); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign unbind err=%v", err)
	}
	if _, err := f.st.DeleteCanvasLink(ctx, "user-a", p.ID, "canvas-c1", canvasLinkEvent(f, "user-a", "canvas.unlink", "canvas-c1")); err != nil {
		t.Fatalf("unbind: %v", err)
	}
	links, err = f.st.ListCanvasLinks(ctx, "user-a", p.ID)
	if err != nil || len(links) != 0 {
		t.Fatalf("links after unbind=%+v err=%v", links, err)
	}
	counts, err = f.st.ContentCounts(ctx, "user-a", p.ID)
	if err != nil || counts.CanvasLinks != 0 {
		t.Fatalf("counts after unbind=%+v err=%v", counts, err)
	}
}

func TestSQLite_ProjectHeadDescriptionAndCover(t *testing.T) {
	ctx := context.Background()
	f := newStoreFixture(t)
	now := f.clock.now
	project := api.Project{ID: "prj-head", OwnerUserID: "user-a", Name: "Head", Description: "  一段纯文本描述  ",
		CoverResourceID: "res-cover-1", Status: api.StatusActive, Revision: 1, CreatedAt: now, UpdatedAt: now}
	saved, _, err := f.st.CreateProject(ctx, project, "key-head", "fp-Head",
		f.evt("user-a", "project.create", api.EventKindMutation, project.ID))
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	if saved.Description != "  一段纯文本描述  " || saved.CoverResourceID != "res-cover-1" {
		t.Fatalf("saved head=%+v", saved)
	}
	got, err := f.st.Project(ctx, "user-a", project.ID)
	if err != nil {
		t.Fatalf("read project: %v", err)
	}
	if got.Description != "  一段纯文本描述  " || got.CoverResourceID != "res-cover-1" {
		t.Fatalf("read back head=%+v", got)
	}
}

func canvasLinkEvent(f *storeFixture, actor, action, target string) api.EventRecord {
	ev := f.evt(actor, action, api.EventKindMutation, target)
	ev.TargetType = "project_canvas_link"
	return ev
}
