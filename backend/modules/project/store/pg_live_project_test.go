//go:build pg_live

package store_test

// PostgreSQL live verification for the project store: real pgx + real
// PostgreSQL schema built by migrations.ApplyDialect("postgres"). The test
// resets the public schema of the dedicated test database supplied through
// BASHART_TEST_PG_DSN. Run with -tags pg_live; plain SQLite runs never skip it.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
	"bashart/backend/modules/project/api"
	projstore "bashart/backend/modules/project/store"
)

func pgLiveCountProject(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", query, err)
	}
	return n
}

type pgFixture struct {
	t     *testing.T
	st    *projstore.S
	db    *sql.DB
	now   time.Time
	seq   int
	owner string
}

func newPGFixture(t *testing.T, db *sql.DB) *pgFixture {
	t.Helper()
	wrapped, err := sqldb.Open(db, "postgres")
	if err != nil {
		t.Fatalf("open sqldb: %v", err)
	}
	st, err := projstore.New(projstore.Deps{DB: wrapped})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	return &pgFixture{t: t, st: st, db: db, now: time.Date(2026, 12, 17, 11, 0, 0, 0, time.UTC), owner: "user-pg"}
}

func (f *pgFixture) id(prefix string) string {
	f.seq++
	return fmt.Sprintf("%s-pg-%04d", prefix, f.seq)
}

func (f *pgFixture) evt(action, kind, target string) api.EventRecord {
	return api.EventRecord{ID: f.id("ev"), ActorUserID: f.owner, Action: action, Kind: kind,
		TargetType: "project", TargetID: target, Summary: action, At: f.now}
}

func (f *pgFixture) createProject(name string) api.Project {
	f.t.Helper()
	f.now = f.now.Add(time.Second)
	p := api.Project{ID: f.id("prj"), OwnerUserID: f.owner, Name: name, Status: api.StatusActive,
		Revision: 1, CreatedAt: f.now, UpdatedAt: f.now}
	saved, _, err := f.st.CreateProject(context.Background(), p, "key-"+p.ID, "fp-"+name,
		f.evt("project.create", api.EventKindMutation, p.ID))
	if err != nil {
		f.t.Fatalf("create project: %v", err)
	}
	return saved
}

func TestPG_Live_ProjectStore(t *testing.T) {
	ctx := context.Background()
	dsn := os.Getenv("BASHART_TEST_PG_DSN")
	if dsn == "" {
		t.Fatal("BASHART_TEST_PG_DSN is required for the pg_live tag")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open pgx: %v", err)
	}
	db.SetMaxOpenConns(8)
	t.Cleanup(func() { _ = db.Close() })
	var pgVersion string
	if err := db.QueryRowContext(ctx, `SELECT version()`).Scan(&pgVersion); err != nil {
		t.Fatalf("postgres version: %v", err)
	}
	t.Logf("postgres: %s", pgVersion)
	if _, err := db.ExecContext(ctx, `DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	// Migration idempotency: the first run builds the schema, the second run is
	// a ledger no-op after the real migrations 00021..00024 have been applied.
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("apply migrations (postgres): %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("apply migrations second time: %v", err)
	}
	all, err := migrations.All()
	if err != nil {
		t.Fatalf("list migrations: %v", err)
	}
	if got := pgLiveCountProject(t, db, `SELECT COUNT(*) FROM schema_migrations`); got != len(all) {
		t.Fatalf("schema_migrations rows = %d, want %d", got, len(all))
	}
	for _, version := range []string{"00021", "00022", "00023", "00024"} {
		if got := pgLiveCountProject(t, db, `SELECT COUNT(*) FROM schema_migrations WHERE version = $1`, version); got != 1 {
			t.Fatalf("migration %s applied = %d, want 1", version, got)
		}
	}
	tables := []string{"project_projects", "project_folders", "project_asset_links", "project_canvas_links", "project_events",
		"project_write_claims", "project_delete_claims", "project_reference_releases"}
	for _, table := range tables {
		if got := pgLiveCountProject(t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = $1`, table); got != 1 {
			t.Fatalf("table %s present = %d, want 1", table, got)
		}
	}

	f := newPGFixture(t, db)

	// Real table round-trip, idempotent create, owner isolation and keyset page.
	a := f.createProject("Alpha")
	replayed, rp, err := f.st.CreateProject(ctx, api.Project{ID: f.id("prj"), OwnerUserID: f.owner, Name: "Alpha",
		Status: api.StatusActive, Revision: 1, CreatedAt: f.now, UpdatedAt: f.now}, "key-"+a.ID, "fp-Alpha",
		f.evt("project.create", api.EventKindMutation, a.ID))
	if err != nil || !rp || replayed.ID != a.ID {
		t.Fatalf("replay=%+v replayed=%v err=%v", replayed, rp, err)
	}
	if _, _, err := f.st.CreateProject(ctx, api.Project{ID: f.id("prj"), OwnerUserID: f.owner, Name: "Changed",
		Status: api.StatusActive, Revision: 1, CreatedAt: f.now, UpdatedAt: f.now}, "key-"+a.ID, "fp-Changed",
		f.evt("project.create", api.EventKindMutation, a.ID)); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("idempotency conflict err=%v", err)
	}
	for i := 0; i < 3; i++ {
		f.createProject(fmt.Sprintf("P%d", i))
	}
	seen := map[string]bool{}
	cursor := ""
	for page := 0; page < 5; page++ {
		got, err := f.st.ListProjects(ctx, f.owner, 2, cursor)
		if err != nil {
			t.Fatalf("list page: %v", err)
		}
		for _, p := range got.Items {
			if seen[p.ID] {
				t.Fatalf("duplicate id across pages: %s", p.ID)
			}
			seen[p.ID] = true
		}
		if got.NextCursor == "" {
			break
		}
		cursor = got.NextCursor
	}
	if len(seen) != 4 {
		t.Fatalf("paged %d projects, want 4", len(seen))
	}
	// Another owner can neither read nor use the same create key result.
	if _, err := f.st.Project(ctx, "user-other", a.ID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign project err=%v", err)
	}
	other, _, err := f.st.CreateProject(ctx, api.Project{ID: f.id("prj"), OwnerUserID: "user-other", Name: "Alpha",
		Status: api.StatusActive, Revision: 1, CreatedAt: f.now, UpdatedAt: f.now}, "key-"+a.ID, "fp-Alpha",
		f.evt("project.create", api.EventKindMutation, "other"))
	if err != nil || other.OwnerUserID != "user-other" {
		t.Fatalf("same key for another owner should be independent: %+v err=%v", other, err)
	}
	// Partial unique index: empty create keys never collide; a non-empty key
	// repeats only as a conflict.
	if _, err := db.ExecContext(ctx, `INSERT INTO project_projects
(id, owner_user_id, name, status, revision, write_claims, create_key, create_fingerprint, created_at, updated_at, archived_at)
VALUES ($1,$2,$3,$4,1,0,'','', $5, $5, '')`, "raw-pg-1", "user-raw", "R1", api.StatusActive, "2026-01-01T00:00:00.000000000Z"); err != nil {
		t.Fatalf("insert raw empty key 1: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO project_projects
(id, owner_user_id, name, status, revision, write_claims, create_key, create_fingerprint, created_at, updated_at, archived_at)
VALUES ($1,$2,$3,$4,1,0,'','', $5, $5, '')`, "raw-pg-2", "user-raw", "R2", api.StatusActive, "2026-01-01T00:00:00.000000000Z"); err != nil {
		t.Fatalf("insert raw empty key 2 (partial unique index must allow): %v", err)
	}
	// Rename with a stale revision rolls back completely (no name change, no
	// extra event row).
	eventsBefore := pgLiveCountProject(t, db, `SELECT COUNT(*) FROM project_events WHERE project_id = $1`, a.ID)
	if _, err := f.st.RenameProject(ctx, f.owner, a.ID, "Stale", a.Revision+5, f.evt("project.rename", api.EventKindMutation, a.ID)); !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("stale rename err=%v", err)
	}
	afterStale, err := f.st.Project(ctx, f.owner, a.ID)
	if err != nil || afterStale.Name != "Alpha" || afterStale.Revision != a.Revision {
		t.Fatalf("stale rename changed project: %+v err=%v", afterStale, err)
	}
	if got := pgLiveCountProject(t, db, `SELECT COUNT(*) FROM project_events WHERE project_id = $1`, a.ID); got != eventsBefore {
		t.Fatalf("stale rename wrote event rows: before=%d after=%d", eventsBefore, got)
	}
	renamed, err := f.st.RenameProject(ctx, f.owner, a.ID, "Alpha2", a.Revision, f.evt("project.rename", api.EventKindMutation, a.ID))
	if err != nil || renamed.Name != "Alpha2" || renamed.Revision != a.Revision+1 {
		t.Fatalf("rename=%+v err=%v", renamed, err)
	}

	// Folders / asset links round-trip with real SQL.
	folder, err := f.st.CreateFolder(ctx, f.owner, a.ID, "pg-folder", "", "Materials", f.evt("folder.create", api.EventKindMutation, "pg-folder"))
	if err != nil {
		t.Fatalf("create folder: %v", err)
	}
	child, err := f.st.CreateFolder(ctx, f.owner, a.ID, "pg-child", folder.ID, "Child", f.evt("folder.create", api.EventKindMutation, "pg-child"))
	if err != nil {
		t.Fatalf("create child: %v", err)
	}
	if _, err := f.st.MoveFolder(ctx, f.owner, a.ID, folder.ID, child.ID, f.evt("folder.move", api.EventKindMutation, folder.ID)); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("cycle move err=%v", err)
	}
	link := api.AssetLink{ID: "pg-link-1", ProjectID: a.ID, OwnerUserID: f.owner, FolderID: folder.ID,
		AssetID: "asset-pg", AssetVersionID: "ver-pg-1", Version: 1, ResourceID: "res-pg"}
	if err := f.st.InsertAssetLink(ctx, link, f.evt("asset.link", api.EventKindMutation, link.ID)); err != nil {
		t.Fatalf("insert asset link: %v", err)
	}
	if err := f.st.InsertAssetLink(ctx, api.AssetLink{ID: "pg-link-dup", ProjectID: a.ID, OwnerUserID: f.owner,
		AssetID: "asset-pg", AssetVersionID: "ver-pg-1", Version: 1, ResourceID: "res-pg"},
		f.evt("asset.link", api.EventKindMutation, "pg-link-dup")); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("duplicate asset link err=%v", err)
	}

	// Canvas link round-trip on PostgreSQL: one binding per canvas, the
	// (project_id, canvas_id) and UNIQUE(canvas_id) constraints, and a failed
	// conflict insert rolls back without a row or an extra event.
	cl := api.CanvasLink{ID: "pg-canvas-1", ProjectID: a.ID, OwnerUserID: f.owner, CanvasID: "canvas-pg-1"}
	if err := f.st.InsertCanvasLink(ctx, cl, f.evt("canvas.link", api.EventKindMutation, cl.ID)); err != nil {
		t.Fatalf("insert canvas link: %v", err)
	}
	if err := f.st.InsertCanvasLink(ctx, api.CanvasLink{ID: "pg-canvas-dup", ProjectID: a.ID, OwnerUserID: f.owner, CanvasID: "canvas-pg-1"},
		f.evt("canvas.link", api.EventKindMutation, "pg-canvas-dup")); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("duplicate canvas link err=%v", err)
	}
	otherPg := f.createProject("CanvasOtherPG")
	if err := f.st.InsertCanvasLink(ctx, api.CanvasLink{ID: "pg-canvas-other", ProjectID: otherPg.ID, OwnerUserID: f.owner, CanvasID: "canvas-pg-1"},
		f.evt("canvas.link", api.EventKindMutation, "pg-canvas-other")); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("cross-project canvas err=%v", err)
	}
	pgCounts, err := f.st.ContentCounts(ctx, f.owner, a.ID)
	if err != nil || pgCounts.CanvasLinks != 1 {
		t.Fatalf("pg counts=%+v err=%v", pgCounts, err)
	}
	eventsBeforeRollback := pgLiveCountProject(t, db, `SELECT COUNT(*) FROM project_events WHERE project_id = $1`, a.ID)
	if err := f.st.InsertCanvasLink(ctx, api.CanvasLink{ID: "pg-canvas-rollback", ProjectID: a.ID, OwnerUserID: f.owner, CanvasID: "canvas-pg-1"},
		f.evt("canvas.link", api.EventKindMutation, "pg-canvas-rollback")); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("rollback insert err=%v", err)
	}
	if got := pgLiveCountProject(t, db, `SELECT COUNT(*) FROM project_canvas_links WHERE project_id = $1 AND canvas_id = $2`, a.ID, "canvas-pg-1"); got != 1 {
		t.Fatalf("conflict left duplicate row: %d", got)
	}
	if got := pgLiveCountProject(t, db, `SELECT COUNT(*) FROM project_events WHERE project_id = $1`, a.ID); got != eventsBeforeRollback {
		t.Fatalf("conflict wrote events: before=%d after=%d", eventsBeforeRollback, got)
	}
	if _, err := f.st.DeleteCanvasLink(ctx, f.owner, a.ID, "canvas-pg-1", f.evt("canvas.unlink", api.EventKindMutation, "canvas-pg-1")); err != nil {
		t.Fatalf("unbind pg canvas: %v", err)
	}
	if pgCounts, err = f.st.ContentCounts(ctx, f.owner, a.ID); err != nil || pgCounts.CanvasLinks != 0 {
		t.Fatalf("pg counts after unbind=%+v err=%v", pgCounts, err)
	}
	// Unlink outbox: pending release blocks delete, mark released allows it.
	_, release, err := f.st.DeleteAssetLink(ctx, f.owner, a.ID, link.ID, f.evt("asset.unlink", api.EventKindMutation, link.ID))
	if err != nil || release.RefID != link.ID {
		t.Fatalf("unlink release=%+v err=%v", release, err)
	}
	if err := f.st.BeginDelete(ctx, f.owner, a.ID, "pg-del-1", f.now); err != nil {
		t.Fatalf("begin delete: %v", err)
	}
	if err := f.st.FinalizeDelete(ctx, f.owner, a.ID, "pg-del-1", f.now); !errors.Is(err, api.ErrInUse) {
		t.Fatalf("finalize with pending release err=%v", err)
	}
	if err := f.st.ReleaseDeleteClaim(ctx, a.ID, "pg-del-1"); err != nil {
		t.Fatalf("release delete claim: %v", err)
	}
	if err := f.st.MarkReferenceReleased(ctx, release.ID, f.now); err != nil {
		t.Fatalf("mark released: %v", err)
	}
	if err := f.st.BeginDelete(ctx, f.owner, a.ID, "pg-del-2", f.now); err != nil {
		t.Fatalf("begin delete 2: %v", err)
	}
	// Open write claim refuses delete; abort frees it.
	q := f.createProject("ClaimDelete")
	lease, err := f.st.BeginWrite(ctx, f.owner, q.ID, 0, api.WriteKindContent, "t", "pg-lease-1", f.now, api.WriteLeaseTTL)
	if err != nil {
		t.Fatalf("begin write: %v", err)
	}
	if err := f.st.BeginDelete(ctx, f.owner, q.ID, "pg-del-q", f.now); !errors.Is(err, api.ErrWriteBusy) {
		t.Fatalf("delete with open claim err=%v", err)
	}
	if _, err := f.st.CommitWrite(ctx, f.owner, lease.ID, f.evt("project.write.commit", api.EventKindMutation, lease.ID)); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := f.st.FinalizeDelete(ctx, f.owner, a.ID, "pg-del-2", f.now); err != nil {
		t.Fatalf("finalize delete: %v", err)
	}
	if _, err := f.st.Project(ctx, f.owner, a.ID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("deleted project err=%v", err)
	}

	// Archive vs write gate on PostgreSQL (FOR UPDATE path).
	g := f.createProject("GatePG")
	gl, err := f.st.BeginWrite(ctx, f.owner, g.ID, g.Revision, api.WriteKindContent, "t", "pg-lease-gate", f.now, api.WriteLeaseTTL)
	if err != nil || gl.Revision != g.Revision+1 {
		t.Fatalf("begin write gate=%+v err=%v", gl, err)
	}
	if _, err := f.st.ArchiveProject(ctx, f.owner, g.ID, 0, f.evt("project.archive", api.EventKindMutation, g.ID)); !errors.Is(err, api.ErrWriteBusy) {
		t.Fatalf("archive with open claim err=%v", err)
	}
	if _, err := f.st.CommitWrite(ctx, f.owner, gl.ID, f.evt("project.write.commit", api.EventKindMutation, gl.ID)); err != nil {
		t.Fatalf("commit gate: %v", err)
	}
	archived, err := f.st.ArchiveProject(ctx, f.owner, g.ID, 0, f.evt("project.archive", api.EventKindMutation, g.ID))
	if err != nil || archived.Status != api.StatusArchived {
		t.Fatalf("archive=%+v err=%v", archived, err)
	}
	// After archive every commit (even a replay) is refused; AppendHistory is
	// allowed and leaves revision untouched.
	if _, err := f.st.CommitWrite(ctx, f.owner, gl.ID, f.evt("project.write.commit", api.EventKindMutation, gl.ID)); !errors.Is(err, api.ErrArchived) {
		t.Fatalf("commit after archive err=%v", err)
	}
	note := f.evt("task.settled", api.EventKindHistory, "task-pg")
	entry, err := f.st.AppendHistory(ctx, f.owner, g.ID, note)
	if err != nil || entry.Revision != archived.Revision {
		t.Fatalf("history after archive=%+v err=%v", entry, err)
	}
	afterHistory, err := f.st.Project(ctx, f.owner, g.ID)
	if err != nil || afterHistory.Revision != archived.Revision || afterHistory.Status != api.StatusArchived {
		t.Fatalf("history changed project: %+v err=%v", afterHistory, err)
	}
	// Expiry: ttl of 1ms expires before the commit.
	e := f.createProject("ExpirePG")
	if _, err := f.st.BeginWrite(ctx, f.owner, e.ID, 0, api.WriteKindContent, "t", "pg-lease-exp", f.now, time.Millisecond); err != nil {
		t.Fatalf("begin expiring claim: %v", err)
	}
	// The store compares against the injected time, not the wall clock.
	f.now = f.now.Add(time.Second)
	if _, err := f.st.CommitWrite(ctx, f.owner, "pg-lease-exp", f.evt("project.write.commit", api.EventKindMutation, "pg-lease-exp")); !errors.Is(err, api.ErrWriteExpired) {
		t.Fatalf("commit expired err=%v", err)
	}
	if _, err := f.st.ArchiveProject(ctx, f.owner, e.ID, 0, f.evt("project.archive", api.EventKindMutation, e.ID)); err != nil {
		t.Fatalf("archive after expiry: %v", err)
	}

	// Concurrent write gate races on PostgreSQL (row lock path): BeginWrite vs
	// Archive has exactly one winner per iteration, and same-revision BeginWrite
	// has exactly one winner.
	for i := 0; i < 16; i++ {
		p := f.createProject(fmt.Sprintf("RacePG%d", i))
		var wg sync.WaitGroup
		var gl api.WriteLease
		var beginErr, archiveErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			gl, beginErr = f.st.BeginWrite(ctx, f.owner, p.ID, 0, api.WriteKindContent, "t", "pg-race-claim-"+p.ID, f.now, api.WriteLeaseTTL)
		}()
		go func() {
			defer wg.Done()
			_, archiveErr = f.st.ArchiveProject(ctx, f.owner, p.ID, 0, f.evt("project.archive", api.EventKindMutation, p.ID))
		}()
		wg.Wait()
		beginOK, archiveOK := beginErr == nil, archiveErr == nil
		if beginOK && archiveOK {
			t.Fatalf("pg iteration %d: BeginWrite and Archive both succeeded", i)
		}
		if !beginOK && !archiveOK {
			t.Fatalf("pg iteration %d: both failed: begin=%v archive=%v", i, beginErr, archiveErr)
		}
		if beginOK {
			if !errors.Is(archiveErr, api.ErrWriteBusy) {
				t.Fatalf("pg iteration %d: archive err=%v want ErrWriteBusy", i, archiveErr)
			}
			if _, err := f.st.CommitWrite(ctx, f.owner, gl.ID, f.evt("project.write.commit", api.EventKindMutation, gl.ID)); err != nil {
				t.Fatalf("pg iteration %d: commit winner: %v", i, err)
			}
		} else if !errors.Is(beginErr, api.ErrArchived) {
			t.Fatalf("pg iteration %d: begin err=%v want ErrArchived", i, beginErr)
		}
	}
	same := f.createProject("SameRevPG")
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = f.st.BeginWrite(ctx, f.owner, same.ID, same.Revision, api.WriteKindContent, "t", fmt.Sprintf("pg-same-%d", i), f.now, api.WriteLeaseTTL)
		}(i)
	}
	wg.Wait()
	ok, conflict := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, api.ErrRevisionConflict):
			conflict++
		default:
			t.Fatalf("same-revision pg err=%v", err)
		}
	}
	if ok != 1 || conflict != 1 {
		t.Fatalf("same-revision pg race: ok=%d conflict=%d errs=%v", ok, conflict, errs)
	}
	// Concurrent idempotent create on PostgreSQL: two identical requests with
	// the same owner-scoped key end in one row and one event; one creates and
	// the other replays the same project id.
	for i := 0; i < 8; i++ {
		key := fmt.Sprintf("pg-race-create-%d", i)
		ids := []string{f.id("prj"), f.id("prj")}
		events := []api.EventRecord{
			f.evt("project.create", api.EventKindMutation, "pg-race-create"),
			f.evt("project.create", api.EventKindMutation, "pg-race-create"),
		}
		results := make([]api.Project, 2)
		replayed := make([]bool, 2)
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for j := 0; j < 2; j++ {
			wg.Add(1)
			go func(j int) {
				defer wg.Done()
				results[j], replayed[j], errs[j] = f.st.CreateProject(ctx, api.Project{ID: ids[j], OwnerUserID: f.owner,
					Name: "ConcurrentPG", Status: api.StatusActive, Revision: 1, CreatedAt: f.now, UpdatedAt: f.now},
					key, "fp-ConcurrentPG", events[j])
			}(j)
		}
		wg.Wait()
		created, replays := 0, 0
		for j := 0; j < 2; j++ {
			if errs[j] != nil {
				t.Fatalf("pg create iteration %d: err=%v", i, errs[j])
			}
			if results[j].ID != results[0].ID || results[j].ID == "" {
				t.Fatalf("pg create iteration %d: different ids: %+v", i, results)
			}
			if replayed[j] {
				replays++
			} else {
				created++
			}
		}
		if created != 1 || replays != 1 {
			t.Fatalf("pg create iteration %d: created=%d replayed=%d", i, created, replays)
		}
		if got := pgLiveCountProject(t, db, `SELECT COUNT(*) FROM project_projects WHERE owner_user_id = $1 AND create_key = $2`, f.owner, key); got != 1 {
			t.Fatalf("pg create iteration %d: rows=%d, want 1", i, got)
		}
		if got := pgLiveCountProject(t, db, `SELECT COUNT(*) FROM project_events WHERE project_id = $1 AND action = 'project.create'`, results[0].ID); got != 1 {
			t.Fatalf("pg create iteration %d: create events=%d, want 1", i, got)
		}
	}

	// AppendHistory vs delete on PostgreSQL: the project lock must keep the
	// revision read and the history insert atomic with the delete, so after a
	// concurrent delete no event row survives for the project.
	for i := 0; i < 8; i++ {
		h := f.createProject(fmt.Sprintf("HistRacePG%d", i))
		event := f.evt("task.settled", api.EventKindHistory, "task-"+h.ID)
		event.TargetType = "project_history"
		claimID := "pg-del-hist-" + h.ID
		var wg sync.WaitGroup
		var appendErr, deleteErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, appendErr = f.st.AppendHistory(ctx, f.owner, h.ID, event)
		}()
		go func() {
			defer wg.Done()
			if err := f.st.BeginDelete(ctx, f.owner, h.ID, claimID, f.now); err != nil {
				deleteErr = err
				return
			}
			deleteErr = f.st.FinalizeDelete(ctx, f.owner, h.ID, claimID, f.now)
		}()
		wg.Wait()
		if deleteErr != nil {
			t.Fatalf("pg history iteration %d: deleteErr=%v appendErr=%v", i, deleteErr, appendErr)
		}
		if appendErr != nil && !errors.Is(appendErr, api.ErrNotFound) {
			t.Fatalf("pg history iteration %d: appendErr=%v", i, appendErr)
		}
		if got := pgLiveCountProject(t, db, `SELECT COUNT(*) FROM project_events WHERE project_id = $1`, h.ID); got != 0 {
			t.Fatalf("pg history iteration %d: orphan history rows after delete = %d", i, got)
		}
		if _, err := f.st.Project(ctx, f.owner, h.ID); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("pg history iteration %d: project after delete err=%v", i, err)
		}
	}
}
