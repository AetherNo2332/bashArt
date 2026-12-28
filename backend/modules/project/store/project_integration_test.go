package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	assetsapi "bashart/backend/capability/assets/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
	canvasapi "bashart/backend/modules/canvas/api"
	project "bashart/backend/modules/project"
	"bashart/backend/modules/project/api"
	"bashart/backend/modules/project/api/contracttest"
	projstore "bashart/backend/modules/project/store"
)

type assetVersionOwner struct {
	version assetsapi.AssetVersion
	owner   string
}

type fakeAssets struct {
	mu       sync.Mutex
	versions map[string]assetVersionOwner
	calls    int
}

func newFakeAssets() *fakeAssets {
	return &fakeAssets{versions: map[string]assetVersionOwner{
		"asset-1:1": {assetsapi.AssetVersion{ID: "v-1", AssetID: "asset-1", Version: 1, ResourceID: "res-1"}, "user-a"},
		"asset-1:2": {assetsapi.AssetVersion{ID: "v-2", AssetID: "asset-1", Version: 2, ResourceID: "res-1"}, "user-a"},
		"asset-2:1": {assetsapi.AssetVersion{ID: "v-3", AssetID: "asset-2", Version: 1, ResourceID: "res-2"}, "user-a"},
		"asset-b:1": {assetsapi.AssetVersion{ID: "v-b", AssetID: "asset-b", Version: 1, ResourceID: "res-b"}, "user-b"},
	}}
}

func (f *fakeAssets) Pin(_ context.Context, ownerUserID, assetID string, version int32) (assetsapi.AssetVersion, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	found, ok := f.versions[fmt.Sprintf("%s:%d", assetID, version)]
	if !ok || found.owner != ownerUserID {
		return assetsapi.AssetVersion{}, errors.New("asset version not found")
	}
	return found.version, nil
}

type fakeReferences struct {
	mu         sync.Mutex
	refs       map[string]api.AssetReference
	acquireErr error
	releaseErr error
	released   []string
}

func newFakeReferences() *fakeReferences {
	return &fakeReferences{refs: map[string]api.AssetReference{}}
}

func (f *fakeReferences) Acquire(_ context.Context, ref api.AssetReference) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.acquireErr != nil {
		return f.acquireErr
	}
	if _, exists := f.refs[ref.RefID]; exists {
		return errors.New("reference id already acquired")
	}
	if ref.RefID == "" || ref.ResourceID == "" || ref.Kind != api.AssetReferenceKindProject {
		return errors.New("invalid reference")
	}
	f.refs[ref.RefID] = ref
	return nil
}

func (f *fakeReferences) Release(_ context.Context, ref api.AssetReference) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.releaseErr != nil {
		return f.releaseErr
	}
	delete(f.refs, ref.RefID)
	f.released = append(f.released, ref.RefID)
	return nil
}

func (f *fakeReferences) countForResource(resourceID string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	count := 0
	for _, ref := range f.refs {
		if ref.ResourceID == resourceID {
			count++
		}
	}
	return count
}

// fakeCanvases mirrors the canvas catalog read port. Seeded summaries win;
// echo returns a summary for any other id (permissive default for contract
// tests); absent ids are simply omitted.
type fakeCanvases struct {
	mu        sync.Mutex
	summaries map[string]canvasapi.CanvasSummary
	echo      bool
	err       error
}

func (f *fakeCanvases) SummariesByIDs(_ context.Context, _ string, ids []string) ([]canvasapi.CanvasSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	out := []canvasapi.CanvasSummary{}
	for _, id := range ids {
		if summary, ok := f.summaries[id]; ok {
			out = append(out, summary)
			continue
		}
		if f.echo {
			out = append(out, canvasapi.CanvasSummary{ID: id, Title: "Canvas " + id})
		}
	}
	return out, nil
}

type fakeOccupancy struct {
	mu     sync.Mutex
	report api.OccupancyReport
	err    error
	calls  int
}

func (f *fakeOccupancy) Check(_ context.Context, _, _ string) (api.OccupancyReport, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return api.OccupancyReport{}, f.err
	}
	return f.report, nil
}

func clearOccupancyReport() api.OccupancyReport {
	return api.OccupancyReport{Sources: []api.SourceOccupancy{
		{Source: api.SourceTask, State: api.OccupancyClear},
		{Source: api.SourcePendingDispatch, State: api.OccupancyClear},
		{Source: api.SourceRelated, State: api.OccupancyClear},
		{Source: api.SourceCanvas, State: api.OccupancyClear},
	}}
}

type fakeAccess struct {
	mu    sync.Mutex
	allow bool
}

func (f *fakeAccess) AllowAdmin(context.Context, api.Principal) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.allow {
		return errors.New("not an administrator")
	}
	return nil
}

type fakeAudit struct {
	mu    sync.Mutex
	calls int
	err   error
}

func (f *fakeAudit) Record(context.Context, string, string, string, string, string, map[string]string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.calls++
	return nil
}

type moduleFixture struct {
	t        *testing.T
	mod      *project.Module
	st       *projstore.S
	db       *sql.DB
	assets   *fakeAssets
	refs     *fakeReferences
	canvases *fakeCanvases
	occ      *fakeOccupancy
	access   *fakeAccess
	audit    *fakeAudit
	now      time.Time
	idMu     sync.Mutex
	seq      int
}

func newModuleFixture(t *testing.T) *moduleFixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "project.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(10000)")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(context.Background(), db); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	wrapped, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatalf("open sqldb: %v", err)
	}
	st, err := projstore.New(projstore.Deps{DB: wrapped})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	f := &moduleFixture{t: t, st: st, db: db, assets: newFakeAssets(), refs: newFakeReferences(),
		canvases: &fakeCanvases{summaries: map[string]canvasapi.CanvasSummary{}, echo: true},
		occ:      &fakeOccupancy{report: clearOccupancyReport()}, access: &fakeAccess{allow: true}, audit: &fakeAudit{},
		now: time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)}
	mod, err := project.New(api.Deps{
		Store: st, Assets: f.assets, References: f.refs, Canvases: f.canvases, Occupancy: f.occ, Access: f.access, Audit: f.audit,
		Now: func() time.Time { return f.now },
		NewID: func() (string, error) {
			f.idMu.Lock()
			defer f.idMu.Unlock()
			f.seq++
			return fmt.Sprintf("m-%04d", f.seq), nil
		},
	})
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	f.mod = mod
	return f
}

func userA() api.Principal {
	return api.Principal{UserID: "user-a", OwnerKind: "user", Actor: "user-a"}
}
func userB() api.Principal {
	return api.Principal{UserID: "user-b", OwnerKind: "user", Actor: "user-b"}
}

func (f *moduleFixture) createProject(owner api.Principal, name, key string) api.Project {
	f.t.Helper()
	f.now = f.now.Add(time.Second)
	created, err := f.mod.CreateProject(context.Background(), owner, api.CreateProjectRequest{Name: name, IdempotencyKey: key})
	if err != nil {
		f.t.Fatalf("create project: %v", err)
	}
	return created.Project
}

func TestProject_CreateReplayListDetailRenameArchive(t *testing.T) {
	ctx := context.Background()
	f := newModuleFixture(t)
	created, err := f.mod.CreateProject(ctx, userA(), api.CreateProjectRequest{Name: "  My Project  ", IdempotencyKey: "create-1"})
	if err != nil || created.Replayed || created.Project.Name != "My Project" || created.Project.Status != api.StatusActive || created.Project.Revision != 1 {
		t.Fatalf("created=%+v err=%v", created, err)
	}
	replay, err := f.mod.CreateProject(ctx, userA(), api.CreateProjectRequest{Name: "My Project", IdempotencyKey: "create-1"})
	if err != nil || !replay.Replayed || replay.Project.ID != created.Project.ID {
		t.Fatalf("replay=%+v err=%v", replay, err)
	}
	if _, err := f.mod.CreateProject(ctx, userA(), api.CreateProjectRequest{Name: "Other", IdempotencyKey: "create-1"}); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("same key different body err=%v", err)
	}
	if _, err := f.mod.CreateProject(ctx, userA(), api.CreateProjectRequest{Name: "No Key"}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("missing idempotency key err=%v", err)
	}
	if _, err := f.mod.CreateProject(ctx, userA(), api.CreateProjectRequest{Name: "   ", IdempotencyKey: "create-blank"}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("blank name err=%v", err)
	}
	second := f.createProject(userA(), "Second", "create-2")
	// Cross-account invisible: detail not found, list empty.
	if _, err := f.mod.GetProject(ctx, userB(), second.ID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign detail err=%v", err)
	}
	if page, err := f.mod.ListProjects(ctx, userB(), api.ListQuery{}); err != nil || len(page.Items) != 0 {
		t.Fatalf("foreign list=%+v err=%v", page, err)
	}
	if _, err := f.mod.RenameProject(ctx, userB(), second.ID, "hijack", 0); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign rename err=%v", err)
	}
	// Keyset pagination.
	page1, err := f.mod.ListProjects(ctx, userA(), api.ListQuery{Limit: 1})
	if err != nil || len(page1.Items) != 1 || page1.NextCursor == "" || page1.Items[0].ID != second.ID {
		t.Fatalf("page1=%+v err=%v", page1, err)
	}
	page2, err := f.mod.ListProjects(ctx, userA(), api.ListQuery{Limit: 1, Cursor: page1.NextCursor})
	if err != nil || len(page2.Items) != 1 || page2.Items[0].ID != created.Project.ID || page2.NextCursor != "" {
		t.Fatalf("page2=%+v err=%v", page2, err)
	}
	// Detail is project-owned only.
	detail, err := f.mod.GetProject(ctx, userA(), second.ID)
	if err != nil || detail.Project.ID != second.ID || len(detail.Folders) != 0 || len(detail.AssetLinks) != 0 {
		t.Fatalf("detail=%+v err=%v", detail, err)
	}
	if _, err := f.mod.RenameProject(ctx, userA(), second.ID, "Renamed", second.Revision+1); !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("stale rename err=%v", err)
	}
	renamed, err := f.mod.RenameProject(ctx, userA(), second.ID, "Renamed", second.Revision)
	if err != nil || renamed.Revision != second.Revision+1 || renamed.Name != "Renamed" {
		t.Fatalf("rename=%+v err=%v", renamed, err)
	}
	archived, err := f.mod.ArchiveProject(ctx, userA(), second.ID, renamed.Revision)
	if err != nil || archived.Status != api.StatusArchived || archived.Revision != renamed.Revision+1 {
		t.Fatalf("archive=%+v err=%v", archived, err)
	}
	if _, err := f.mod.RenameProject(ctx, userA(), second.ID, "After", 0); !errors.Is(err, api.ErrArchived) {
		t.Fatalf("rename archived err=%v", err)
	}
	again, err := f.mod.ArchiveProject(ctx, userA(), second.ID, 0)
	if err != nil || again.Revision != archived.Revision || again.Status != api.StatusArchived {
		t.Fatalf("archive idempotent=%+v err=%v", again, err)
	}
}

func TestProject_HeadDescriptionAndCoverRoundTrip(t *testing.T) {
	ctx := context.Background()
	f := newModuleFixture(t)
	head, err := f.mod.CreateProject(ctx, userA(), api.CreateProjectRequest{
		Name: "Head", IdempotencyKey: "create-head", Description: "  一段纯文本描述  ", CoverResourceID: "res-head-1"})
	if err != nil {
		t.Fatalf("head create: %v", err)
	}
	if head.Project.Description != "一段纯文本描述" || head.Project.CoverResourceID != "res-head-1" {
		t.Fatalf("head=%+v", head.Project)
	}
	if _, err := f.mod.CreateProject(ctx, userA(), api.CreateProjectRequest{
		Name: "Bad Cover", IdempotencyKey: "create-bad", CoverResourceID: "res with space"}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("bad cover err=%v", err)
	}
	headDetail, err := f.mod.GetProject(ctx, userA(), head.Project.ID)
	if err != nil || headDetail.Project.Description != "一段纯文本描述" || headDetail.Project.CoverResourceID != "res-head-1" {
		t.Fatalf("detail head=%+v err=%v", headDetail.Project, err)
	}
}

func TestProject_WriteGateArchiveRaceAndHistory(t *testing.T) {
	ctx := context.Background()
	f := newModuleFixture(t)
	p := f.createProject(userA(), "Gate", "gate-1")
	lease, err := f.mod.BeginWrite(ctx, userA(), api.WriteIntent{ProjectID: p.ID, Kind: api.WriteKindContent, TargetID: "draft-1", ExpectedRevision: p.Revision})
	if err != nil || lease.Revision != p.Revision+1 || lease.ExpiresAt.IsZero() {
		t.Fatalf("lease=%+v err=%v", lease, err)
	}
	if _, err := f.mod.ArchiveProject(ctx, userA(), p.ID, 0); !errors.Is(err, api.ErrWriteBusy) {
		t.Fatalf("archive with open claim err=%v", err)
	}
	receipt, err := f.mod.CommitWrite(ctx, userA(), lease.ID)
	if err != nil || receipt.Revision != lease.Revision {
		t.Fatalf("commit=%+v err=%v", receipt, err)
	}
	archived, err := f.mod.ArchiveProject(ctx, userA(), p.ID, receipt.Revision)
	if err != nil || archived.Status != api.StatusArchived {
		t.Fatalf("archive after commit=%+v err=%v", archived, err)
	}
	if _, err := f.mod.CommitWrite(ctx, userA(), lease.ID); !errors.Is(err, api.ErrArchived) {
		t.Fatalf("commit after archive err=%v", err)
	}
	if _, err := f.mod.BeginWrite(ctx, userA(), api.WriteIntent{ProjectID: p.ID, Kind: api.WriteKindContent}); !errors.Is(err, api.ErrArchived) {
		t.Fatalf("write after archive err=%v", err)
	}
	if _, err := f.mod.BeginWrite(ctx, userA(), api.WriteIntent{ProjectID: p.ID, Kind: api.WriteKindDispatch}); !errors.Is(err, api.ErrArchived) {
		t.Fatalf("dispatch after archive err=%v", err)
	}
	// Task completion/billing history is appended after archive and never
	// changes content or revision.
	entry, err := f.mod.AppendHistory(ctx, userA(), p.ID, api.HistoryNote{Action: "task.settled", TargetID: "task-1", Summary: "task settled", Metadata: map[string]string{"order_id": "order-1"}})
	if err != nil || entry.Revision != archived.Revision {
		t.Fatalf("append history=%+v err=%v", entry, err)
	}
	after, err := f.mod.ReadProject(ctx, userA(), p.ID)
	if err != nil || after.Revision != archived.Revision || after.Status != api.StatusArchived {
		t.Fatalf("history changed project: %+v err=%v", after, err)
	}
	if _, err := f.mod.AppendHistory(ctx, userB(), p.ID, api.HistoryNote{Action: "task.settled"}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign history err=%v", err)
	}
	history, err := f.mod.History(ctx, userA(), p.ID, 10)
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	found := false
	for _, h := range history {
		if h.Action == "task.settled" && h.TargetID == "task-1" {
			found = true
		}
	}
	if !found {
		t.Fatalf("history does not include task note: %+v", history)
	}
	// Foreign history read is not found.
	if _, err := f.mod.History(ctx, userB(), p.ID, 10); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign history read err=%v", err)
	}
	// Abort releases the claim; a fresh write can then commit.
	q := f.createProject(userA(), "Abort", "abort-1")
	l2, err := f.mod.BeginWrite(ctx, userA(), api.WriteIntent{ProjectID: q.ID, Kind: api.WriteKindDispatch, TargetID: "seg-1"})
	if err != nil {
		t.Fatalf("begin abort claim: %v", err)
	}
	if err := f.mod.AbortWrite(ctx, userA(), l2.ID); err != nil {
		t.Fatalf("abort: %v", err)
	}
	if _, err := f.mod.CommitWrite(ctx, userA(), l2.ID); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("commit aborted err=%v", err)
	}
	if _, err := f.mod.ArchiveProject(ctx, userA(), q.ID, 0); err != nil {
		t.Fatalf("archive after abort: %v", err)
	}
}

func TestProject_DeleteRequiresEveryOccupancySourceToBeClear(t *testing.T) {
	ctx := context.Background()
	f := newModuleFixture(t)

	// All four sources clear: delete succeeds.
	ok := f.createProject(userA(), "Deletable", "del-ok")
	if f.occ.calls != 0 {
		t.Fatalf("occupancy called before delete")
	}
	if err := f.mod.DeleteProject(ctx, userA(), ok.ID); err != nil {
		t.Fatalf("delete with clear occupancy: %v", err)
	}
	if _, err := f.mod.GetProject(ctx, userA(), ok.ID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("deleted project still visible: %v", err)
	}

	cases := []struct {
		name   string
		report api.OccupancyReport
		want   error
	}{
		{name: "missing_canvas", report: api.OccupancyReport{Sources: []api.SourceOccupancy{
			{Source: api.SourceTask, State: api.OccupancyClear},
			{Source: api.SourcePendingDispatch, State: api.OccupancyClear},
			{Source: api.SourceRelated, State: api.OccupancyClear},
		}}, want: api.ErrUndecidable},
		{name: "canvas_unknown", report: func() api.OccupancyReport {
			r := clearOccupancyReport()
			r.Sources[3] = api.SourceOccupancy{Source: api.SourceCanvas, State: api.OccupancyUnknown}
			return r
		}(), want: api.ErrUndecidable},
		{name: "task_occupied", report: func() api.OccupancyReport {
			r := clearOccupancyReport()
			r.Sources[0] = api.SourceOccupancy{Source: api.SourceTask, State: api.OccupancyOccupied, Count: 1}
			return r
		}(), want: api.ErrInUse},
		{name: "dispatch_occupied", report: func() api.OccupancyReport {
			r := clearOccupancyReport()
			r.Sources[1] = api.SourceOccupancy{Source: api.SourcePendingDispatch, State: api.OccupancyOccupied, Count: 2}
			return r
		}(), want: api.ErrInUse},
		{name: "clear_state_with_nonzero_count_is_not_clear", report: func() api.OccupancyReport {
			r := clearOccupancyReport()
			r.Sources[2] = api.SourceOccupancy{Source: api.SourceRelated, State: api.OccupancyClear, Count: 3}
			return r
		}(), want: api.ErrInUse},
	}
	for i, tc := range cases {
		p := f.createProject(userA(), "Held"+tc.name, fmt.Sprintf("del-held-%d", i))
		f.occ.report = tc.report
		err := f.mod.DeleteProject(ctx, userA(), p.ID)
		if !errors.Is(err, tc.want) {
			t.Fatalf("%s: err=%v want %v", tc.name, err, tc.want)
		}
		// Project is retained and the delete claim was released: normal writes
		// work again.
		if _, err := f.mod.GetProject(ctx, userA(), p.ID); err != nil {
			t.Fatalf("%s: project should be retained: %v", tc.name, err)
		}
		lease, err := f.mod.BeginWrite(ctx, userA(), api.WriteIntent{ProjectID: p.ID, Kind: api.WriteKindContent})
		if err != nil {
			t.Fatalf("%s: delete claim not released: %v", tc.name, err)
		}
		if _, err := f.mod.CommitWrite(ctx, userA(), lease.ID); err != nil {
			t.Fatalf("%s: commit after blocked delete: %v", tc.name, err)
		}
	}
	// A failing occupancy query is undecidable, never zero.
	p := f.createProject(userA(), "QueryFails", "del-queryfail")
	f.occ.report = clearOccupancyReport()
	f.occ.err = errors.New("canvas unavailable")
	if err := f.mod.DeleteProject(ctx, userA(), p.ID); !errors.Is(err, api.ErrUndecidable) {
		t.Fatalf("occupancy error err=%v", err)
	}
	if _, err := f.mod.GetProject(ctx, userA(), p.ID); err != nil {
		t.Fatalf("project should be retained after occupancy error: %v", err)
	}
	f.occ.err = nil
	// Anonymous/foreign cannot delete.
	if err := f.mod.DeleteProject(ctx, userB(), p.ID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign delete err=%v", err)
	}
}

func TestProject_DeleteBlockedByAssetLinksAndPendingReleases(t *testing.T) {
	ctx := context.Background()
	f := newModuleFixture(t)
	p := f.createProject(userA(), "Linked", "del-link-1")
	link, err := f.mod.LinkAsset(ctx, userA(), p.ID, api.LinkAssetRequest{AssetID: "asset-1", Version: 2})
	if err != nil {
		t.Fatalf("link: %v", err)
	}
	if err := f.mod.DeleteProject(ctx, userA(), p.ID); !errors.Is(err, api.ErrInUse) {
		t.Fatalf("delete with asset link err=%v", err)
	}
	if _, err := f.mod.GetProject(ctx, userA(), p.ID); err != nil {
		t.Fatalf("project should be retained: %v", err)
	}
	// Unbind succeeds, but a failed assets release stays in the outbox and
	// keeps deletion blocked until the ledger confirms.
	f.refs.releaseErr = errors.New("assets ledger down")
	if _, err := f.mod.UnlinkAsset(ctx, userA(), p.ID, link.ID); err != nil {
		t.Fatalf("unlink with failing ledger: %v", err)
	}
	if err := f.mod.DeleteProject(ctx, userA(), p.ID); !errors.Is(err, api.ErrInUse) {
		t.Fatalf("delete with pending release err=%v", err)
	}
	if _, err := f.mod.GetProject(ctx, userA(), p.ID); err != nil {
		t.Fatalf("project should be retained while release pending: %v", err)
	}
	f.refs.releaseErr = nil
	released, err := f.mod.RetryPendingReleases(ctx, userA(), p.ID)
	if err != nil || released != 1 {
		t.Fatalf("retry pending releases=%d err=%v", released, err)
	}
	if err := f.mod.DeleteProject(ctx, userA(), p.ID); err != nil {
		t.Fatalf("delete after release confirmed: %v", err)
	}
}

func TestProject_LinkAssetPinsVersionAndReferenceLedger(t *testing.T) {
	ctx := context.Background()
	f := newModuleFixture(t)
	p := f.createProject(userA(), "Links", "link-1")
	other := f.createProject(userA(), "Other", "link-2")
	otherFolder, err := f.mod.CreateFolder(ctx, userA(), other.ID, api.CreateFolderRequest{Name: "OtherFolder"})
	if err != nil {
		t.Fatalf("other folder: %v", err)
	}

	// Wrong version is rejected before any reference is acquired.
	if _, err := f.mod.LinkAsset(ctx, userA(), p.ID, api.LinkAssetRequest{AssetID: "asset-1", Version: 99}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("wrong version err=%v", err)
	}
	// Foreign asset is rejected (the assets Pin port owns ownership).
	if _, err := f.mod.LinkAsset(ctx, userA(), p.ID, api.LinkAssetRequest{AssetID: "asset-b", Version: 1}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("foreign asset err=%v", err)
	}
	if len(f.refs.refs) != 0 {
		t.Fatalf("rejected links acquired references: %+v", f.refs.refs)
	}
	link, err := f.mod.LinkAsset(ctx, userA(), p.ID, api.LinkAssetRequest{AssetID: "asset-1", Version: 2})
	if err != nil {
		t.Fatalf("link: %v", err)
	}
	if link.AssetVersionID != "v-2" || link.Version != 2 || link.ResourceID != "res-1" {
		t.Fatalf("link=%+v", link)
	}
	ref, ok := f.refs.refs[link.ID]
	if !ok || ref.Kind != api.AssetReferenceKindProject || ref.ResourceID != "res-1" || ref.VersionID != "v-2" {
		t.Fatalf("reference=%+v ok=%v", ref, ok)
	}
	// Linking the same asset version again is a conflict; the extra reference
	// acquired for the attempt is given back.
	if _, err := f.mod.LinkAsset(ctx, userA(), p.ID, api.LinkAssetRequest{AssetID: "asset-1", Version: 2}); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("duplicate link err=%v", err)
	}
	if got := f.refs.countForResource("res-1"); got != 1 {
		t.Fatalf("references on res-1 = %d, want 1 after failed duplicate", got)
	}
	// A second asset version pointing at the same resource is an independent
	// link and an independent reference.
	link2, err := f.mod.LinkAsset(ctx, userA(), p.ID, api.LinkAssetRequest{AssetID: "asset-1", Version: 1})
	if err != nil {
		t.Fatalf("link version 1: %v", err)
	}
	if got := f.refs.countForResource("res-1"); got != 2 {
		t.Fatalf("references on res-1 = %d, want 2", got)
	}
	// Cross-project folder is refused (folder belongs to another project).
	if _, err := f.mod.MoveAssetLink(ctx, userA(), p.ID, link.ID, otherFolder.ID); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("cross-project move err=%v", err)
	}
	folder, err := f.mod.CreateFolder(ctx, userA(), p.ID, api.CreateFolderRequest{Name: "Materials"})
	if err != nil {
		t.Fatalf("folder: %v", err)
	}
	moved, err := f.mod.MoveAssetLink(ctx, userA(), p.ID, link.ID, folder.ID)
	if err != nil || moved.FolderID != folder.ID {
		t.Fatalf("move link=%+v err=%v", moved, err)
	}
	// Unbinding link releases only its own reference: the other link keeps
	// the resource referenced and assets are never deleted by project.
	if _, err := f.mod.UnlinkAsset(ctx, userA(), p.ID, link.ID); err != nil {
		t.Fatalf("unlink: %v", err)
	}
	if _, exists := f.refs.refs[link.ID]; exists {
		t.Fatalf("released reference still present")
	}
	remaining := f.refs.countForResource("res-1")
	if remaining != 1 {
		t.Fatalf("references on res-1 after unbind = %d, want 1", remaining)
	}
	if _, exists := f.refs.refs[link2.ID]; !exists {
		t.Fatalf("other link's reference was released")
	}
	if _, ok := f.assets.versions["asset-1:1"]; !ok {
		t.Fatalf("unlink deleted the asset version")
	}
	links, err := f.mod.ListAssetLinks(ctx, userA(), p.ID)
	if err != nil || len(links) != 1 || links[0].ID != link2.ID {
		t.Fatalf("links after unlink=%+v err=%v", links, err)
	}
	// Foreign project's links are not visible or movable.
	if _, err := f.mod.UnlinkAsset(ctx, userB(), p.ID, link2.ID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign unlink err=%v", err)
	}
	// Folder that still holds a link cannot be deleted.
	if _, err := f.mod.MoveAssetLink(ctx, userA(), p.ID, link2.ID, folder.ID); err != nil {
		t.Fatalf("move link2: %v", err)
	}
	if err := f.mod.DeleteFolder(ctx, userA(), p.ID, folder.ID); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("delete folder with link err=%v", err)
	}
}

func TestProject_FolderRulesCycleCrossProjectAndSiblingNames(t *testing.T) {
	ctx := context.Background()
	f := newModuleFixture(t)
	p := f.createProject(userA(), "Folders", "folder-1")
	q := f.createProject(userA(), "OtherFolders", "folder-2")
	root, err := f.mod.CreateFolder(ctx, userA(), p.ID, api.CreateFolderRequest{Name: "Root"})
	if err != nil {
		t.Fatalf("create root: %v", err)
	}
	child, err := f.mod.CreateFolder(ctx, userA(), p.ID, api.CreateFolderRequest{ParentID: root.ID, Name: "Child"})
	if err != nil || child.ParentID != root.ID {
		t.Fatalf("create child: %+v %v", child, err)
	}
	if _, err := f.mod.CreateFolder(ctx, userA(), p.ID, api.CreateFolderRequest{Name: "Root"}); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("duplicate sibling err=%v", err)
	}
	if _, err := f.mod.CreateFolder(ctx, userA(), p.ID, api.CreateFolderRequest{ParentID: "missing", Name: "X"}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("missing parent err=%v", err)
	}
	if _, err := f.mod.MoveFolder(ctx, userA(), p.ID, root.ID, child.ID); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("cycle move err=%v", err)
	}
	otherFolder, err := f.mod.CreateFolder(ctx, userA(), q.ID, api.CreateFolderRequest{Name: "OtherRoot"})
	if err != nil {
		t.Fatalf("other folder: %v", err)
	}
	if _, err := f.mod.MoveFolder(ctx, userA(), p.ID, child.ID, otherFolder.ID); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("cross-project parent err=%v", err)
	}
	if _, err := f.mod.MoveFolder(ctx, userA(), p.ID, otherFolder.ID, root.ID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign folder move err=%v", err)
	}
	sibling, err := f.mod.CreateFolder(ctx, userA(), p.ID, api.CreateFolderRequest{ParentID: root.ID, Name: "Sibling"})
	if err != nil {
		t.Fatalf("create sibling: %v", err)
	}
	if _, err := f.mod.RenameFolder(ctx, userA(), p.ID, child.ID, "Sibling"); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("rename to sibling name err=%v", err)
	}
	renamed, err := f.mod.RenameFolder(ctx, userA(), p.ID, child.ID, "Renamed")
	if err != nil || renamed.Name != "Renamed" {
		t.Fatalf("rename=%+v err=%v", renamed, err)
	}
	if err := f.mod.DeleteFolder(ctx, userA(), p.ID, root.ID); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("delete non-empty folder err=%v", err)
	}
	if err := f.mod.DeleteFolder(ctx, userA(), p.ID, sibling.ID); err != nil {
		t.Fatalf("delete sibling: %v", err)
	}
	if err := f.mod.DeleteFolder(ctx, userA(), p.ID, child.ID); err != nil {
		t.Fatalf("delete empty child: %v", err)
	}
	if err := f.mod.DeleteFolder(ctx, userA(), p.ID, root.ID); err != nil {
		t.Fatalf("delete empty root: %v", err)
	}
	// Archived project refuses all folder content writes.
	r := f.createProject(userA(), "ArchivedFolders", "folder-3")
	folder, err := f.mod.CreateFolder(ctx, userA(), r.ID, api.CreateFolderRequest{Name: "F"})
	if err != nil {
		t.Fatalf("folder on archived test project: %v", err)
	}
	if _, err := f.mod.ArchiveProject(ctx, userA(), r.ID, 0); err != nil {
		t.Fatalf("archive: %v", err)
	}
	if _, err := f.mod.CreateFolder(ctx, userA(), r.ID, api.CreateFolderRequest{Name: "G"}); !errors.Is(err, api.ErrArchived) {
		t.Fatalf("create folder after archive err=%v", err)
	}
	if _, err := f.mod.RenameFolder(ctx, userA(), r.ID, folder.ID, "G"); !errors.Is(err, api.ErrArchived) {
		t.Fatalf("rename folder after archive err=%v", err)
	}
	if _, err := f.mod.MoveFolder(ctx, userA(), r.ID, folder.ID, ""); !errors.Is(err, api.ErrArchived) {
		t.Fatalf("move folder after archive err=%v", err)
	}
	if err := f.mod.DeleteFolder(ctx, userA(), r.ID, folder.ID); !errors.Is(err, api.ErrArchived) {
		t.Fatalf("delete folder after archive err=%v", err)
	}
}

func TestProject_AdminSummaryIsGatedAndAudited(t *testing.T) {
	ctx := context.Background()
	f := newModuleFixture(t)
	p := f.createProject(userA(), "Summary", "summary-1")
	if _, err := f.mod.CreateFolder(ctx, userA(), p.ID, api.CreateFolderRequest{Name: "F"}); err != nil {
		t.Fatalf("folder: %v", err)
	}
	f.access.allow = false
	if _, err := f.mod.AdminSummary(ctx, userA()); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("non-admin summary err=%v", err)
	}
	if f.audit.calls != 0 {
		t.Fatalf("non-admin audit calls=%d", f.audit.calls)
	}
	f.access.allow = true
	summary, err := f.mod.AdminSummary(ctx, userA())
	if err != nil || summary.Projects != 1 || summary.ActiveProjects != 1 || summary.Folders != 1 {
		t.Fatalf("summary=%+v err=%v", summary, err)
	}
	if f.audit.calls != 1 {
		t.Fatalf("admin summary audit calls=%d, want 1", f.audit.calls)
	}
	f.audit.err = errors.New("audit down")
	if _, err := f.mod.AdminSummary(ctx, userA()); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("audit failure err=%v", err)
	}
	// Admin access is identity's decision: the module never bypasses a denied gate.
	f.access.allow = false
	f.audit.err = nil
	if _, err := f.mod.AdminSummary(ctx, userB()); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("foreign non-admin summary err=%v", err)
	}
}

func TestProject_DeleteRefusedWhileWriteClaimOpenThenCompletes(t *testing.T) {
	ctx := context.Background()
	f := newModuleFixture(t)
	p := f.createProject(userA(), "WriteDeleteRace", "race-delete-1")
	lease, err := f.mod.BeginWrite(ctx, userA(), api.WriteIntent{ProjectID: p.ID, Kind: api.WriteKindContent, TargetID: "content-1"})
	if err != nil {
		t.Fatalf("begin write: %v", err)
	}
	if err := f.mod.DeleteProject(ctx, userA(), p.ID); !errors.Is(err, api.ErrWriteBusy) {
		t.Fatalf("delete with open claim err=%v", err)
	}
	if _, err := f.mod.CommitWrite(ctx, userA(), lease.ID); err != nil {
		t.Fatalf("commit: %v", err)
	}
	// After the write resolved the delete can claim and finish.
	if err := f.mod.DeleteProject(ctx, userA(), p.ID); err != nil {
		t.Fatalf("delete after commit: %v", err)
	}
	// The late commit of a deleted project is not found.
	if _, err := f.mod.CommitWrite(ctx, userA(), lease.ID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("commit after delete err=%v", err)
	}
}

// TestProject_ConcurrentCreateSameKeyCreatesOneProject: two identical create
// requests race on the owner-scoped idempotency key; exactly one creates and
// the other replays the same project, leaving one row and one event.
func TestProject_ConcurrentCreateSameKeyCreatesOneProject(t *testing.T) {
	ctx := context.Background()
	for i := 0; i < 10; i++ {
		f := newModuleFixture(t)
		key := fmt.Sprintf("race-create-%d", i)
		var wg sync.WaitGroup
		results := make([]api.CreateProjectResult, 2)
		errs := make([]error, 2)
		for j := 0; j < 2; j++ {
			wg.Add(1)
			go func(j int) {
				defer wg.Done()
				results[j], errs[j] = f.mod.CreateProject(ctx, userA(), api.CreateProjectRequest{Name: "Concurrent", IdempotencyKey: key})
			}(j)
		}
		wg.Wait()
		created, replayed := 0, 0
		for j := 0; j < 2; j++ {
			if errs[j] != nil {
				t.Fatalf("iteration %d: create err=%v", i, errs[j])
			}
			if results[j].Project.ID != results[0].Project.ID || results[j].Project.ID == "" {
				t.Fatalf("iteration %d: different project ids: %+v", i, results)
			}
			if results[j].Replayed {
				replayed++
			} else {
				created++
			}
		}
		if created != 1 || replayed != 1 {
			t.Fatalf("iteration %d: created=%d replayed=%d results=%+v", i, created, replayed, results)
		}
		page, err := f.mod.ListProjects(ctx, userA(), api.ListQuery{})
		if err != nil || len(page.Items) != 1 {
			t.Fatalf("iteration %d: project rows=%d err=%v", i, len(page.Items), err)
		}
		history, err := f.mod.History(ctx, userA(), results[0].Project.ID, 50)
		if err != nil || len(history) != 1 || history[0].Action != "project.create" {
			t.Fatalf("iteration %d: history=%+v err=%v", i, history, err)
		}
	}
}

// TestProject_LinkAssetAndDeleteRaceHasSingleWinner proves the reference and
// delete deletes do not overlap: either the link wins (project kept, exactly one
// reference held) or the delete wins (project gone and no reference leaks).
func TestProject_LinkAssetAndDeleteRaceHasSingleWinner(t *testing.T) {
	ctx := context.Background()
	for i := 0; i < 12; i++ {
		f := newModuleFixture(t)
		p := f.createProject(userA(), fmt.Sprintf("LinkDeleteRace%d", i), fmt.Sprintf("race-link-del-%d", i))
		var wg sync.WaitGroup
		var link api.AssetLink
		var linkErr, deleteErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			link, linkErr = f.mod.LinkAsset(ctx, userA(), p.ID, api.LinkAssetRequest{AssetID: "asset-1", Version: 2})
		}()
		go func() {
			defer wg.Done()
			deleteErr = f.mod.DeleteProject(ctx, userA(), p.ID)
		}()
		wg.Wait()
		if (linkErr == nil) == (deleteErr == nil) {
			t.Fatalf("iteration %d: linkErr=%v deleteErr=%v (both success or both failure)", i, linkErr, deleteErr)
		}
		if deleteErr == nil {
			if _, err := f.mod.GetProject(ctx, userA(), p.ID); !errors.Is(err, api.ErrNotFound) {
				t.Fatalf("iteration %d: deleted project still visible: %v", i, err)
			}
			if got := f.refs.countForResource("res-1"); got != 0 {
				t.Fatalf("iteration %d: deleted project leaked %d asset references", i, got)
			}
			if len(f.refs.refs) != 0 {
				t.Fatalf("iteration %d: deleted project left references: %+v", i, f.refs.refs)
			}
			continue
		}
		if !errors.Is(deleteErr, api.ErrInUse) {
			t.Fatalf("iteration %d: delete failed with %v, want ErrInUse", i, deleteErr)
		}
		detail, err := f.mod.GetProject(ctx, userA(), p.ID)
		if err != nil || len(detail.AssetLinks) != 1 || detail.AssetLinks[0].ID != link.ID {
			t.Fatalf("iteration %d: link winner state detail=%+v err=%v", i, detail, err)
		}
		if got := f.refs.countForResource("res-1"); got != 1 {
			t.Fatalf("iteration %d: link winner holds %d references, want 1", i, got)
		}
	}
}

// TestProject_ConcurrentLinkSameAssetVersionKeepsOneReference: two identical
// link attempts race; one wins, the other is ErrConflict and gives its extra
// acquired reference back (no double reference, no duplicate row).
func TestProject_ConcurrentLinkSameAssetVersionKeepsOneReference(t *testing.T) {
	ctx := context.Background()
	for i := 0; i < 8; i++ {
		f := newModuleFixture(t)
		p := f.createProject(userA(), fmt.Sprintf("LinkSameVersion%d", i), fmt.Sprintf("race-link-same-%d", i))
		var wg sync.WaitGroup
		links := make([]api.AssetLink, 2)
		errs := make([]error, 2)
		for j := 0; j < 2; j++ {
			wg.Add(1)
			go func(j int) {
				defer wg.Done()
				links[j], errs[j] = f.mod.LinkAsset(ctx, userA(), p.ID, api.LinkAssetRequest{AssetID: "asset-1", Version: 2})
			}(j)
		}
		wg.Wait()
		ok, conflict := 0, 0
		winner := -1
		for j, err := range errs {
			switch {
			case err == nil:
				ok++
				winner = j
			case errors.Is(err, api.ErrConflict):
				conflict++
			default:
				t.Fatalf("iteration %d: unexpected link err=%v", i, err)
			}
		}
		if ok != 1 || conflict != 1 {
			t.Fatalf("iteration %d: ok=%d conflict=%d errs=%v", i, ok, conflict, errs)
		}
		got, err := f.mod.ListAssetLinks(ctx, userA(), p.ID)
		if err != nil || len(got) != 1 || got[0].ID != links[winner].ID {
			t.Fatalf("iteration %d: links=%+v err=%v", i, got, err)
		}
		if held := f.refs.countForResource("res-1"); held != 1 {
			t.Fatalf("iteration %d: references held=%d, want 1", i, held)
		}
		if len(f.refs.refs) != 1 {
			t.Fatalf("iteration %d: reference ledger=%+v, want one entry", i, f.refs.refs)
		}
	}
}

// TestProject_ContentWriteAndArchiveSerialise: an internal content write and
// Archive compete on the same project row lock. Whichever runs first wins; no
// folder is ever created after the archive succeeded.
func TestProject_ContentWriteAndArchiveSerialise(t *testing.T) {
	ctx := context.Background()
	for i := 0; i < 12; i++ {
		f := newModuleFixture(t)
		p := f.createProject(userA(), fmt.Sprintf("FolderArchiveRace%d", i), fmt.Sprintf("race-folder-archive-%d", i))
		var wg sync.WaitGroup
		var folder api.Folder
		var folderErr, archiveErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			folder, folderErr = f.mod.CreateFolder(ctx, userA(), p.ID, api.CreateFolderRequest{Name: "Race"})
		}()
		go func() {
			defer wg.Done()
			_, archiveErr = f.mod.ArchiveProject(ctx, userA(), p.ID, 0)
		}()
		wg.Wait()
		if archiveErr != nil {
			t.Fatalf("iteration %d: archive err=%v", i, archiveErr)
		}
		detail, err := f.mod.GetProject(ctx, userA(), p.ID)
		if err != nil || detail.Project.Status != api.StatusArchived {
			t.Fatalf("iteration %d: archived detail=%+v err=%v", i, detail, err)
		}
		if folderErr == nil {
			if len(detail.Folders) != 1 || detail.Folders[0].ID != folder.ID {
				t.Fatalf("iteration %d: folder winner state=%+v", i, detail.Folders)
			}
		} else {
			if !errors.Is(folderErr, api.ErrArchived) {
				t.Fatalf("iteration %d: folder err=%v, want ErrArchived", i, folderErr)
			}
			if len(detail.Folders) != 0 {
				t.Fatalf("iteration %d: archived project contains a later folder: %+v", i, detail.Folders)
			}
		}
		if _, err := f.mod.CreateFolder(ctx, userA(), p.ID, api.CreateFolderRequest{Name: "AfterArchive"}); !errors.Is(err, api.ErrArchived) {
			t.Fatalf("iteration %d: write after archive err=%v", i, err)
		}
	}
}

// TestProject_ExpiredUncommittedWriteRequiresCallerCompensation pins the
// WriteGate v1 boundary: a successful BeginWrite keeps Archive refused until the
// claim is closed or expires. When the caller's still-uncommitted content is
// overtaken by expiry, CommitWrite is refused (ErrWriteExpired) and the caller
// compensates its own content; no commit is recorded and archive can then win.
func TestProject_ExpiredUncommittedWriteRequiresCallerCompensation(t *testing.T) {
	ctx := context.Background()
	f := newModuleFixture(t)
	p := f.createProject(userA(), "Uncommitted", "comp-1")

	// The caller's draft lives in its own domain; the gate never sees it.
	draft := "v1"
	lease, err := f.mod.BeginWrite(ctx, userA(), api.WriteIntent{ProjectID: p.ID, Kind: api.WriteKindContent, TargetID: "draft-1", ExpectedRevision: p.Revision})
	if err != nil {
		t.Fatalf("begin write: %v", err)
	}
	draft = "v2-written-by-caller-not-committed"

	// Begin won: Archive must be refused and must not change the project head.
	if _, err := f.mod.ArchiveProject(ctx, userA(), p.ID, 0); !errors.Is(err, api.ErrWriteBusy) {
		t.Fatalf("archive while caller content is uncommitted err=%v", err)
	}
	still, err := f.mod.ReadProject(ctx, userA(), p.ID)
	if err != nil || still.Status != api.StatusActive || still.Revision != lease.Revision {
		t.Fatalf("after refused archive: %+v err=%v", still, err)
	}

	// The claim expires before the caller can commit: Commit must be refused.
	f.now = f.now.Add(api.WriteLeaseTTL + time.Second)
	if _, err := f.mod.CommitWrite(ctx, userA(), lease.ID); !errors.Is(err, api.ErrWriteExpired) {
		t.Fatalf("commit after expiry err=%v", err)
	}
	// Contract: after a refused commit the caller compensates its own
	// uncommitted content. The gate recorded no commit.
	draft = "v1"
	afterExpiry, err := f.mod.ReadProject(ctx, userA(), p.ID)
	if err != nil || afterExpiry.Status != api.StatusActive || afterExpiry.Revision != lease.Revision {
		t.Fatalf("expired commit changed project gate: %+v err=%v", afterExpiry, err)
	}
	// Once the expired claim is reaped, archive wins, the caller's compensated
	// content stays at v1 and the old claim can never commit again.
	archived, err := f.mod.ArchiveProject(ctx, userA(), p.ID, 0)
	if err != nil || archived.Status != api.StatusArchived || archived.Revision != lease.Revision+1 {
		t.Fatalf("archive after expiry: %+v err=%v", archived, err)
	}
	if _, err := f.mod.CommitWrite(ctx, userA(), lease.ID); !errors.Is(err, api.ErrArchived) {
		t.Fatalf("commit after archive err=%v", err)
	}
	if draft != "v1" {
		t.Fatalf("caller content was not compensated: %q", draft)
	}
	// A fresh write cannot reopen the archived project either.
	if _, err := f.mod.BeginWrite(ctx, userA(), api.WriteIntent{ProjectID: p.ID, Kind: api.WriteKindContent}); !errors.Is(err, api.ErrArchived) {
		t.Fatalf("begin after archive err=%v", err)
	}
}

func TestProject_Contract(t *testing.T) {
	contracttest.Run(t, func(t *testing.T) contracttest.Contract {
		return newModuleFixture(t).mod
	})
}

func TestProject_PrincipalMustBeUser(t *testing.T) {
	ctx := context.Background()
	f := newModuleFixture(t)
	if _, err := f.mod.ListProjects(ctx, api.Principal{UserID: "x", OwnerKind: "service"}, api.ListQuery{}); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("non-user principal err=%v", err)
	}
	if _, err := f.mod.ListProjects(ctx, api.Principal{}, api.ListQuery{}); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("empty principal err=%v", err)
	}
}
