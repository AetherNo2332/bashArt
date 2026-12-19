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

	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
	"bashart/backend/modules/project/api"
	projstore "bashart/backend/modules/project/store"
)

type testClock struct{ now time.Time }

func (c *testClock) advance(d time.Duration) { c.now = c.now.Add(d) }

type storeFixture struct {
	t     *testing.T
	st    *projstore.S
	db    *sql.DB
	clock *testClock
	seq   int
}

func newStoreFixture(t *testing.T) *storeFixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "project.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(10000)")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(8)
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
	return &storeFixture{t: t, st: st, db: db, clock: &testClock{now: time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)}}
}

func (f *storeFixture) id(prefix string) string {
	f.seq++
	return fmt.Sprintf("%s-%04d", prefix, f.seq)
}

func (f *storeFixture) evt(actor, action, kind, target string) api.EventRecord {
	return api.EventRecord{ID: f.id("ev"), ActorUserID: actor, Action: action, Kind: kind,
		TargetType: "project", TargetID: target, Summary: action, At: f.clock.now}
}

func (f *storeFixture) createProject(owner, name string) api.Project {
	f.t.Helper()
	f.clock.advance(time.Second)
	now := f.clock.now
	p := api.Project{ID: f.id("prj"), OwnerUserID: owner, Name: name, Status: api.StatusActive,
		Revision: 1, CreatedAt: now, UpdatedAt: now}
	saved, _, err := f.st.CreateProject(context.Background(), p, "key-"+p.ID, "fp-"+name,
		f.evt(owner, "project.create", api.EventKindMutation, p.ID))
	if err != nil {
		f.t.Fatalf("create project: %v", err)
	}
	return saved
}

func TestSQLite_ProjectCreateReplayRevisionAndCursor(t *testing.T) {
	ctx := context.Background()
	f := newStoreFixture(t)
	first := f.createProject("user-a", "Alpha")
	for i := 0; i < 3; i++ {
		f.createProject("user-a", fmt.Sprintf("P%d", i))
	}
	other := f.createProject("user-b", "Beta")

	// Idempotent replay: same owner+key+fingerprint returns the stored row.
	replay, replayed, err := f.st.CreateProject(ctx, api.Project{ID: f.id("prj"), OwnerUserID: "user-a",
		Name: "Alpha", Status: api.StatusActive, Revision: 1, CreatedAt: f.clock.now, UpdatedAt: f.clock.now},
		"key-"+first.ID, "fp-Alpha", f.evt("user-a", "project.create", api.EventKindMutation, first.ID))
	if err != nil || !replayed || replay.ID != first.ID {
		t.Fatalf("replay=%+v replayed=%v err=%v", replay, replayed, err)
	}
	// Same key with a different request fingerprint is a conflict.
	if _, _, err := f.st.CreateProject(ctx, api.Project{ID: f.id("prj"), OwnerUserID: "user-a",
		Name: "Changed", Status: api.StatusActive, Revision: 1, CreatedAt: f.clock.now, UpdatedAt: f.clock.now},
		"key-"+first.ID, "fp-Changed", f.evt("user-a", "project.create", api.EventKindMutation, first.ID)); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("idempotency conflict err=%v", err)
	}

	// Foreign project is never visible.
	if _, err := f.st.Project(ctx, "user-b", first.ID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign project err=%v", err)
	}
	if _, err := f.st.Project(ctx, "user-a", other.ID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign project err=%v", err)
	}

	// Keyset pagination walks every own project exactly once, newest first.
	seen := map[string]bool{}
	cursor := ""
	var order []string
	for page := 0; page < 10; page++ {
		got, err := f.st.ListProjects(ctx, "user-a", 2, cursor)
		if err != nil {
			t.Fatalf("list page: %v", err)
		}
		for _, p := range got.Items {
			if seen[p.ID] {
				t.Fatalf("duplicate project %s across pages", p.ID)
			}
			seen[p.ID] = true
			order = append(order, p.ID)
			if p.OwnerUserID != "user-a" {
				t.Fatalf("foreign project leaked: %+v", p)
			}
		}
		if got.NextCursor == "" {
			break
		}
		cursor = got.NextCursor
	}
	if len(seen) != 4 {
		t.Fatalf("listed %d projects, want 4", len(seen))
	}
	all, err := f.st.ListProjects(ctx, "user-a", 100, "")
	if err != nil || len(all.Items) != 4 {
		t.Fatalf("full list=%d err=%v", len(all.Items), err)
	}
	for i := 1; i < len(all.Items); i++ {
		if all.Items[i-1].CreatedAt.Before(all.Items[i].CreatedAt) {
			t.Fatalf("list is not newest-first: %v before %v", all.Items[i-1].CreatedAt, all.Items[i].CreatedAt)
		}
	}
	if len(order) == 0 || order[0] != all.Items[0].ID {
		t.Fatalf("paged order %v does not match full list head %s", order, all.Items[0].ID)
	}
	if empty, err := f.st.ListProjects(ctx, "user-c", 10, ""); err != nil || len(empty.Items) != 0 {
		t.Fatalf("other owner list=%v err=%v", empty.Items, err)
	}
	if _, err := f.st.ListProjects(ctx, "user-a", 10, "not-a-cursor"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("bad cursor err=%v", err)
	}

	// Rename is optimistic on the business revision.
	if _, err := f.st.RenameProject(ctx, "user-a", first.ID, "Alpha2", first.Revision+7,
		f.evt("user-a", "project.rename", api.EventKindMutation, first.ID)); !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("stale rename err=%v", err)
	}
	renamed, err := f.st.RenameProject(ctx, "user-a", first.ID, "Alpha2", first.Revision,
		f.evt("user-a", "project.rename", api.EventKindMutation, first.ID))
	if err != nil || renamed.Revision != first.Revision+1 || renamed.Name != "Alpha2" {
		t.Fatalf("renamed=%+v err=%v", renamed, err)
	}
	archived, err := f.st.ArchiveProject(ctx, "user-a", first.ID, renamed.Revision,
		f.evt("user-a", "project.archive", api.EventKindMutation, first.ID))
	if err != nil || archived.Status != api.StatusArchived || archived.Revision != renamed.Revision+1 {
		t.Fatalf("archived=%+v err=%v", archived, err)
	}
	if _, err := f.st.RenameProject(ctx, "user-a", first.ID, "Nope", 0,
		f.evt("user-a", "project.rename", api.EventKindMutation, first.ID)); !errors.Is(err, api.ErrArchived) {
		t.Fatalf("rename archived err=%v", err)
	}
}

func TestSQLite_WriteGateCommitAbortExpireAndArchive(t *testing.T) {
	ctx := context.Background()
	f := newStoreFixture(t)
	p := f.createProject("user-a", "Gate")

	lease, err := f.st.BeginWrite(ctx, "user-a", p.ID, p.Revision, api.WriteKindContent, "target-1", "claim-1", f.clock.now, api.WriteLeaseTTL)
	if err != nil {
		t.Fatalf("begin write: %v", err)
	}
	if lease.Revision != p.Revision+1 || lease.ExpiresAt.IsZero() {
		t.Fatalf("lease=%+v", lease)
	}
	// An open live claim refuses archive; no archive winner exists while a
	// caller may still commit its content.
	if _, err := f.st.ArchiveProject(ctx, "user-a", p.ID, 0,
		f.evt("user-a", "project.archive", api.EventKindMutation, p.ID)); !errors.Is(err, api.ErrWriteBusy) {
		t.Fatalf("archive with open claim err=%v", err)
	}
	// Dispatch is gated by the same rule.
	f.clock.advance(5 * time.Second)
	if _, err := f.st.BeginWrite(ctx, "user-a", p.ID, 0, api.WriteKindDispatch, "target-2", "claim-2", f.clock.now, api.WriteLeaseTTL); err != nil {
		t.Fatalf("begin dispatch: %v", err)
	}
	if err := f.st.AbortWrite(ctx, "user-a", "claim-2", f.evt("user-a", "project.write.abort", api.EventKindHistory, "claim-2")); err != nil {
		t.Fatalf("abort dispatch: %v", err)
	}
	if err := f.st.AbortWrite(ctx, "user-a", "claim-2", f.evt("user-a", "project.write.abort", api.EventKindHistory, "claim-2")); err != nil {
		t.Fatalf("abort is idempotent: %v", err)
	}
	receipt, err := f.st.CommitWrite(ctx, "user-a", "claim-1", f.evt("user-a", "project.write.commit", api.EventKindMutation, "claim-1"))
	if err != nil || receipt.Revision != lease.Revision || receipt.ProjectID != p.ID {
		t.Fatalf("commit receipt=%+v err=%v", receipt, err)
	}
	// Replaying a committed claim returns the original receipt while active.
	replay, err := f.st.CommitWrite(ctx, "user-a", "claim-1", f.evt("user-a", "project.write.commit", api.EventKindMutation, "claim-1"))
	if err != nil || replay.Revision != receipt.Revision {
		t.Fatalf("commit replay=%+v err=%v", replay, err)
	}
	// Now no live claim: archive wins.
	archived, err := f.st.ArchiveProject(ctx, "user-a", p.ID, 0,
		f.evt("user-a", "project.archive", api.EventKindMutation, p.ID))
	if err != nil || archived.Status != api.StatusArchived {
		t.Fatalf("archive=%+v err=%v", archived, err)
	}
	if _, err := f.st.BeginWrite(ctx, "user-a", p.ID, 0, api.WriteKindContent, "t", "claim-3", f.clock.now, api.WriteLeaseTTL); !errors.Is(err, api.ErrArchived) {
		t.Fatalf("begin write after archive err=%v", err)
	}
	if _, err := f.st.BeginWrite(ctx, "user-a", p.ID, 0, api.WriteKindDispatch, "t", "claim-4", f.clock.now, api.WriteLeaseTTL); !errors.Is(err, api.ErrArchived) {
		t.Fatalf("begin dispatch after archive err=%v", err)
	}
	// Archived refuses even a replay of an already-committed claim.
	if _, err := f.st.CommitWrite(ctx, "user-a", "claim-1", f.evt("user-a", "project.write.commit", api.EventKindMutation, "claim-1")); !errors.Is(err, api.ErrArchived) {
		t.Fatalf("commit after archive err=%v", err)
	}

	// Expiry: an expired claim never authorizes a commit and stops blocking
	// archive after it is reaped.
	q := f.createProject("user-a", "Expire")
	if _, err := f.st.BeginWrite(ctx, "user-a", q.ID, 0, api.WriteKindContent, "t", "claim-exp", f.clock.now, time.Minute); err != nil {
		t.Fatalf("begin expiring claim: %v", err)
	}
	f.clock.advance(2 * time.Minute)
	if _, err := f.st.CommitWrite(ctx, "user-a", "claim-exp", f.evt("user-a", "project.write.commit", api.EventKindMutation, "claim-exp")); !errors.Is(err, api.ErrWriteExpired) {
		t.Fatalf("commit expired err=%v", err)
	}
	if _, err := f.st.ArchiveProject(ctx, "user-a", q.ID, 0,
		f.evt("user-a", "project.archive", api.EventKindMutation, q.ID)); err != nil {
		t.Fatalf("archive after expiry reap: %v", err)
	}
	if _, err := f.st.CommitWrite(ctx, "user-a", "claim-exp", f.evt("user-a", "project.write.commit", api.EventKindMutation, "claim-exp")); !errors.Is(err, api.ErrArchived) {
		t.Fatalf("commit expired claim after archive err=%v", err)
	}

	// Aborted claims no longer block archive and are refused even before it.
	r := f.createProject("user-a", "Abort")
	if _, err := f.st.BeginWrite(ctx, "user-a", r.ID, 0, api.WriteKindContent, "t", "claim-ab", f.clock.now, api.WriteLeaseTTL); err != nil {
		t.Fatalf("begin abort claim: %v", err)
	}
	if err := f.st.AbortWrite(ctx, "user-a", "claim-ab", f.evt("user-a", "project.write.abort", api.EventKindHistory, "claim-ab")); err != nil {
		t.Fatalf("abort: %v", err)
	}
	if _, err := f.st.CommitWrite(ctx, "user-a", "claim-ab", f.evt("user-a", "project.write.commit", api.EventKindMutation, "claim-ab")); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("commit aborted err=%v", err)
	}
	if _, err := f.st.ArchiveProject(ctx, "user-a", r.ID, 0,
		f.evt("user-a", "project.archive", api.EventKindMutation, r.ID)); err != nil {
		t.Fatalf("archive after abort: %v", err)
	}
}

func TestSQLite_WriteGateArchiveRaceHasOneWinner(t *testing.T) {
	ctx := context.Background()
	f := newStoreFixture(t)
	for i := 0; i < 24; i++ {
		p := f.createProject("user-a", fmt.Sprintf("Race%d", i))
		f.clock.advance(time.Millisecond)
		now := f.clock.now
		archiveEvent := f.evt("user-a", "project.archive", api.EventKindMutation, p.ID)
		var wg sync.WaitGroup
		var beginLease api.WriteLease
		var beginErr, archiveErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			beginLease, beginErr = f.st.BeginWrite(ctx, "user-a", p.ID, 0, api.WriteKindContent, "t", "claim-race-"+p.ID, now, api.WriteLeaseTTL)
		}()
		go func() {
			defer wg.Done()
			_, archiveErr = f.st.ArchiveProject(ctx, "user-a", p.ID, 0, archiveEvent)
		}()
		wg.Wait()
		beginOK := beginErr == nil
		archiveOK := archiveErr == nil
		if beginOK && archiveOK {
			t.Fatalf("iteration %d: both BeginWrite and Archive succeeded (lease=%+v)", i, beginLease)
		}
		if !beginOK && !archiveOK {
			t.Fatalf("iteration %d: neither succeeded: beginErr=%v archiveErr=%v", i, beginErr, archiveErr)
		}
		if beginOK {
			if !errors.Is(archiveErr, api.ErrWriteBusy) {
				t.Fatalf("iteration %d: archive err=%v, want ErrWriteBusy", i, archiveErr)
			}
			if _, err := f.st.CommitWrite(ctx, "user-a", beginLease.ID, f.evt("user-a", "project.write.commit", api.EventKindMutation, beginLease.ID)); err != nil {
				t.Fatalf("iteration %d: winner cannot commit: %v", i, err)
			}
		} else if !errors.Is(beginErr, api.ErrArchived) {
			t.Fatalf("iteration %d: begin err=%v, want ErrArchived", i, beginErr)
		}
	}
}

func TestSQLite_WriteGateDeleteRaceHasOneWinner(t *testing.T) {
	ctx := context.Background()
	f := newStoreFixture(t)
	for i := 0; i < 24; i++ {
		p := f.createProject("user-a", fmt.Sprintf("DeleteRace%d", i))
		f.clock.advance(time.Millisecond)
		now := f.clock.now
		var wg sync.WaitGroup
		var lease api.WriteLease
		var beginErr, deleteErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			lease, beginErr = f.st.BeginWrite(ctx, "user-a", p.ID, 0, api.WriteKindContent, "t", "claim-del-race-"+p.ID, now, api.WriteLeaseTTL)
		}()
		go func() {
			defer wg.Done()
			deleteErr = f.st.BeginDelete(ctx, "user-a", p.ID, "del-race-"+p.ID, now)
		}()
		wg.Wait()
		beginOK, deleteOK := beginErr == nil, deleteErr == nil
		if beginOK && deleteOK {
			t.Fatalf("iteration %d: both BeginWrite and BeginDelete succeeded", i)
		}
		if !beginOK && !deleteOK {
			t.Fatalf("iteration %d: neither succeeded: beginErr=%v deleteErr=%v", i, beginErr, deleteErr)
		}
		if beginOK {
			if !errors.Is(deleteErr, api.ErrWriteBusy) {
				t.Fatalf("iteration %d: delete err=%v want ErrWriteBusy", i, deleteErr)
			}
			if _, err := f.st.CommitWrite(ctx, "user-a", lease.ID, f.evt("user-a", "project.write.commit", api.EventKindMutation, lease.ID)); err != nil {
				t.Fatalf("iteration %d: write winner cannot commit: %v", i, err)
			}
		} else if !errors.Is(beginErr, api.ErrWriteBusy) {
			t.Fatalf("iteration %d: begin err=%v want ErrWriteBusy", i, beginErr)
		}
	}
}

func TestSQLite_WriteGateConcurrentBeginSameRevisionOneWinner(t *testing.T) {
	ctx := context.Background()
	f := newStoreFixture(t)
	p := f.createProject("user-a", "SameRevision")
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = f.st.BeginWrite(ctx, "user-a", p.ID, p.Revision, api.WriteKindContent, "t", fmt.Sprintf("claim-same-%d", i), f.clock.now, api.WriteLeaseTTL)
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
			t.Fatalf("unexpected begin error: %v", err)
		}
	}
	if ok != 1 || conflict != 1 {
		t.Fatalf("same-revision race: ok=%d conflict=%d errs=%v", ok, conflict, errs)
	}
}

func TestSQLite_DeleteBarrierAndOccupancyClaims(t *testing.T) {
	ctx := context.Background()
	f := newStoreFixture(t)
	p := f.createProject("user-a", "Barrier")
	if err := f.st.BeginDelete(ctx, "user-a", p.ID, "del-1", f.clock.now); err != nil {
		t.Fatalf("begin delete: %v", err)
	}
	if _, err := f.st.BeginWrite(ctx, "user-a", p.ID, 0, api.WriteKindContent, "t", "c1", f.clock.now, api.WriteLeaseTTL); !errors.Is(err, api.ErrWriteBusy) {
		t.Fatalf("write during delete claim err=%v", err)
	}
	if _, err := f.st.ArchiveProject(ctx, "user-a", p.ID, 0, f.evt("user-a", "project.archive", api.EventKindMutation, p.ID)); !errors.Is(err, api.ErrWriteBusy) {
		t.Fatalf("archive during delete claim err=%v", err)
	}
	if err := f.st.BeginDelete(ctx, "user-a", p.ID, "del-2", f.clock.now); !errors.Is(err, api.ErrWriteBusy) {
		t.Fatalf("second delete claim err=%v", err)
	}
	if err := f.st.ReleaseDeleteClaim(ctx, p.ID, "del-1"); err != nil {
		t.Fatalf("release delete claim: %v", err)
	}
	// Blocked deletion hands normal writes back.
	lease, err := f.st.BeginWrite(ctx, "user-a", p.ID, 0, api.WriteKindContent, "t", "c2", f.clock.now, api.WriteLeaseTTL)
	if err != nil {
		t.Fatalf("write after released delete claim: %v", err)
	}
	if _, err := f.st.CommitWrite(ctx, "user-a", lease.ID, f.evt("user-a", "project.write.commit", api.EventKindMutation, lease.ID)); err != nil {
		t.Fatalf("commit: %v", err)
	}
	// Delete refuses while an open write claim exists.
	if err := f.st.BeginDelete(ctx, "user-a", p.ID, "del-3", f.clock.now); err != nil {
		t.Fatalf("begin delete after commit: %v", err)
	}
	if err := f.st.ReleaseDeleteClaim(ctx, p.ID, "del-3"); err != nil {
		t.Fatalf("release del-3: %v", err)
	}
	if err := f.st.BeginDelete(ctx, "user-a", p.ID, "del-4", f.clock.now); err != nil {
		t.Fatalf("begin delete del-4: %v", err)
	}
	if err := f.st.FinalizeDelete(ctx, "user-a", p.ID, "wrong-claim", f.clock.now); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("finalize with wrong claim err=%v", err)
	}
	if err := f.st.FinalizeDelete(ctx, "user-a", p.ID, "del-4", f.clock.now); err != nil {
		t.Fatalf("finalize delete: %v", err)
	}
	if _, err := f.st.Project(ctx, "user-a", p.ID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("project after delete err=%v", err)
	}

	// A live write claim blocks BeginDelete.
	q := f.createProject("user-a", "DeleteWithClaim")
	if _, err := f.st.BeginWrite(ctx, "user-a", q.ID, 0, api.WriteKindContent, "t", "cq", f.clock.now, api.WriteLeaseTTL); err != nil {
		t.Fatalf("begin write q: %v", err)
	}
	if err := f.st.BeginDelete(ctx, "user-a", q.ID, "dq", f.clock.now); !errors.Is(err, api.ErrWriteBusy) {
		t.Fatalf("begin delete with live claim err=%v", err)
	}
}

func TestSQLite_DeleteRefusesAssetLinksAndPendingReleases(t *testing.T) {
	ctx := context.Background()
	f := newStoreFixture(t)
	p := f.createProject("user-a", "Associations")
	link := api.AssetLink{ID: "link-1", ProjectID: p.ID, OwnerUserID: "user-a", FolderID: "",
		AssetID: "asset-1", AssetVersionID: "ver-1", Version: 1, ResourceID: "res-1"}
	if err := f.st.InsertAssetLink(ctx, link, f.evt("user-a", "asset.link", api.EventKindMutation, link.ID)); err != nil {
		t.Fatalf("insert link: %v", err)
	}
	// Duplicate (project, asset, version) is refused.
	if err := f.st.InsertAssetLink(ctx, api.AssetLink{ID: "link-dup", ProjectID: p.ID, OwnerUserID: "user-a",
		AssetID: "asset-1", AssetVersionID: "ver-1", Version: 1, ResourceID: "res-1"},
		f.evt("user-a", "asset.link", api.EventKindMutation, "link-dup")); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("duplicate link err=%v", err)
	}
	if err := f.st.BeginDelete(ctx, "user-a", p.ID, "del-links", f.clock.now); err != nil {
		t.Fatalf("begin delete: %v", err)
	}
	if err := f.st.FinalizeDelete(ctx, "user-a", p.ID, "del-links", f.clock.now); !errors.Is(err, api.ErrInUse) {
		t.Fatalf("finalize with link err=%v", err)
	}
	if err := f.st.ReleaseDeleteClaim(ctx, p.ID, "del-links"); err != nil {
		t.Fatalf("release claim: %v", err)
	}
	counts, err := f.st.ContentCounts(ctx, "user-a", p.ID)
	if err != nil || counts.AssetLinks != 1 || counts.PendingReleases != 0 {
		t.Fatalf("counts=%+v err=%v", counts, err)
	}
	// Unlink writes a durable pending release row; it does not delete assets.
	if _, release, err := f.st.DeleteAssetLink(ctx, "user-a", p.ID, link.ID, f.evt("user-a", "asset.unlink", api.EventKindMutation, link.ID)); err != nil || release.RefID != link.ID {
		t.Fatalf("unlink release=%+v err=%v", release, err)
	}
	counts, err = f.st.ContentCounts(ctx, "user-a", p.ID)
	if err != nil || counts.AssetLinks != 0 || counts.PendingReleases != 1 {
		t.Fatalf("counts after unlink=%+v err=%v", counts, err)
	}
	if err := f.st.BeginDelete(ctx, "user-a", p.ID, "del-pending", f.clock.now); err != nil {
		t.Fatalf("begin delete pending: %v", err)
	}
	if err := f.st.FinalizeDelete(ctx, "user-a", p.ID, "del-pending", f.clock.now); !errors.Is(err, api.ErrInUse) {
		t.Fatalf("finalize with pending release err=%v", err)
	}
	if err := f.st.ReleaseDeleteClaim(ctx, p.ID, "del-pending"); err != nil {
		t.Fatalf("release pending claim: %v", err)
	}
	pending, err := f.st.PendingReleases(ctx, p.ID, 10)
	if err != nil || len(pending) != 1 || pending[0].ResourceID != "res-1" {
		t.Fatalf("pending=%+v err=%v", pending, err)
	}
	if err := f.st.MarkReferenceReleased(ctx, pending[0].ID, f.clock.now); err != nil {
		t.Fatalf("mark released: %v", err)
	}
	if err := f.st.BeginDelete(ctx, "user-a", p.ID, "del-final", f.clock.now); err != nil {
		t.Fatalf("begin final delete: %v", err)
	}
	if err := f.st.FinalizeDelete(ctx, "user-a", p.ID, "del-final", f.clock.now); err != nil {
		t.Fatalf("final delete: %v", err)
	}
}

func TestSQLite_FolderTreeMoveCycleAndCrossProject(t *testing.T) {
	ctx := context.Background()
	f := newStoreFixture(t)
	p := f.createProject("user-a", "Folders")
	q := f.createProject("user-a", "Other")

	root, err := f.st.CreateFolder(ctx, "user-a", p.ID, "f-root", "", "Root", f.evt("user-a", "folder.create", api.EventKindMutation, "f-root"))
	if err != nil {
		t.Fatalf("create root: %v", err)
	}
	child, err := f.st.CreateFolder(ctx, "user-a", p.ID, "f-child", root.ID, "Child", f.evt("user-a", "folder.create", api.EventKindMutation, "f-child"))
	if err != nil {
		t.Fatalf("create child: %v", err)
	}
	if _, err := f.st.CreateFolder(ctx, "user-a", p.ID, "f-dup", "", "Root", f.evt("user-a", "folder.create", api.EventKindMutation, "f-dup")); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("duplicate sibling err=%v", err)
	}
	if _, err := f.st.CreateFolder(ctx, "user-a", p.ID, "f-orphan", "missing-parent", "X", f.evt("user-a", "folder.create", api.EventKindMutation, "f-orphan")); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("missing parent err=%v", err)
	}
	if _, err := f.st.CreateFolder(ctx, "user-b", p.ID, "f-foreign", "", "X", f.evt("user-b", "folder.create", api.EventKindMutation, "f-foreign")); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign project folder err=%v", err)
	}
	// Moving a parent under its own descendant is a cycle.
	if _, err := f.st.MoveFolder(ctx, "user-a", p.ID, root.ID, child.ID, f.evt("user-a", "folder.move", api.EventKindMutation, root.ID)); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("cycle move err=%v", err)
	}
	if _, err := f.st.MoveFolder(ctx, "user-a", p.ID, root.ID, root.ID, f.evt("user-a", "folder.move", api.EventKindMutation, root.ID)); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("self move err=%v", err)
	}
	otherFolder, err := f.st.CreateFolder(ctx, "user-a", q.ID, "f-other", "", "Root", f.evt("user-a", "folder.create", api.EventKindMutation, "f-other"))
	if err != nil {
		t.Fatalf("create other project folder: %v", err)
	}
	// Cross-project move target is invisible from this project.
	if _, err := f.st.MoveFolder(ctx, "user-a", p.ID, root.ID, otherFolder.ID, f.evt("user-a", "folder.move", api.EventKindMutation, root.ID)); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("cross-project move err=%v", err)
	}
	if _, err := f.st.MoveFolder(ctx, "user-a", p.ID, otherFolder.ID, "", f.evt("user-a", "folder.move", api.EventKindMutation, otherFolder.ID)); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("move foreign folder err=%v", err)
	}
	moved, err := f.st.MoveFolder(ctx, "user-a", p.ID, child.ID, "", f.evt("user-a", "folder.move", api.EventKindMutation, child.ID))
	if err != nil || moved.ParentID != "" {
		t.Fatalf("move child to root=%+v err=%v", moved, err)
	}
	renamed, err := f.st.RenameFolder(ctx, "user-a", p.ID, child.ID, "Renamed", f.evt("user-a", "folder.rename", api.EventKindMutation, child.ID))
	if err != nil || renamed.Name != "Renamed" {
		t.Fatalf("rename folder=%+v err=%v", renamed, err)
	}
	// Non-empty folder refuses delete (child folder).
	grand, err := f.st.CreateFolder(ctx, "user-a", p.ID, "f-grand", root.ID, "Grand", f.evt("user-a", "folder.create", api.EventKindMutation, "f-grand"))
	if err != nil || grand.ParentID != root.ID {
		t.Fatalf("create grand: %+v %v", grand, err)
	}
	if err := f.st.DeleteFolder(ctx, "user-a", p.ID, root.ID, f.evt("user-a", "folder.delete", api.EventKindMutation, root.ID)); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("delete non-empty folder err=%v", err)
	}
	if err := f.st.DeleteFolder(ctx, "user-a", p.ID, grand.ID, f.evt("user-a", "folder.delete", api.EventKindMutation, grand.ID)); err != nil {
		t.Fatalf("delete empty grand: %v", err)
	}
	folders, err := f.st.ListFolders(ctx, "user-a", p.ID)
	if err != nil || len(folders) != 2 {
		t.Fatalf("folders=%d err=%v", len(folders), err)
	}
}

func TestSQLite_AssetLinkMoveAndFolderBindingRules(t *testing.T) {
	ctx := context.Background()
	f := newStoreFixture(t)
	p := f.createProject("user-a", "Links")
	q := f.createProject("user-a", "OtherLinks")
	folderP, err := f.st.CreateFolder(ctx, "user-a", p.ID, "lp-folder", "", "Materials", f.evt("user-a", "folder.create", api.EventKindMutation, "lp-folder"))
	if err != nil {
		t.Fatalf("create folder: %v", err)
	}
	folderQ, err := f.st.CreateFolder(ctx, "user-a", q.ID, "lq-folder", "", "Materials", f.evt("user-a", "folder.create", api.EventKindMutation, "lq-folder"))
	if err != nil {
		t.Fatalf("create other folder: %v", err)
	}
	link := api.AssetLink{ID: "link-a", ProjectID: p.ID, OwnerUserID: "user-a", FolderID: folderP.ID,
		AssetID: "asset-a", AssetVersionID: "ver-a1", Version: 1, ResourceID: "res-a"}
	if err := f.st.InsertAssetLink(ctx, link, f.evt("user-a", "asset.link", api.EventKindMutation, link.ID)); err != nil {
		t.Fatalf("insert link: %v", err)
	}
	// Same resource, another asset version: a second independent link.
	link2 := api.AssetLink{ID: "link-b", ProjectID: p.ID, OwnerUserID: "user-a", FolderID: "",
		AssetID: "asset-a", AssetVersionID: "ver-a2", Version: 2, ResourceID: "res-a"}
	if err := f.st.InsertAssetLink(ctx, link2, f.evt("user-a", "asset.link", api.EventKindMutation, link2.ID)); err != nil {
		t.Fatalf("insert second link: %v", err)
	}
	// Folder from another project is refused.
	if _, err := f.st.MoveAssetLink(ctx, "user-a", p.ID, link.ID, folderQ.ID, f.evt("user-a", "asset.move", api.EventKindMutation, link.ID)); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("cross-project folder move err=%v", err)
	}
	if _, err := f.st.MoveAssetLink(ctx, "user-a", q.ID, link.ID, folderQ.ID, f.evt("user-a", "asset.move", api.EventKindMutation, link.ID)); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("move foreign link err=%v", err)
	}
	// Unbind link-a: link-b (same resource) stays untouched and no asset
	// deletion is expressed by the project.
	deleted, release, err := f.st.DeleteAssetLink(ctx, "user-a", p.ID, link.ID, f.evt("user-a", "asset.unlink", api.EventKindMutation, link.ID))
	if err != nil || deleted.ID != link.ID || release.RefID != link.ID {
		t.Fatalf("unlink=%+v release=%+v err=%v", deleted, release, err)
	}
	if _, err := f.st.MoveAssetLink(ctx, "user-a", p.ID, link.ID, "", f.evt("user-a", "asset.move", api.EventKindMutation, link.ID)); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("move unlinked link err=%v", err)
	}
	links, err := f.st.ListAssetLinks(ctx, "user-a", p.ID)
	if err != nil || len(links) != 1 || links[0].ID != link2.ID {
		t.Fatalf("remaining links=%+v err=%v", links, err)
	}
	// A folder that still holds a link cannot be deleted.
	if _, err := f.st.MoveAssetLink(ctx, "user-a", p.ID, link2.ID, folderP.ID, f.evt("user-a", "asset.move", api.EventKindMutation, link2.ID)); err != nil {
		t.Fatalf("move link2 into folder: %v", err)
	}
	if err := f.st.DeleteFolder(ctx, "user-a", p.ID, folderP.ID, f.evt("user-a", "folder.delete", api.EventKindMutation, folderP.ID)); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("delete folder holding link err=%v", err)
	}
	// Moving the last link out frees the folder.
	if _, err := f.st.MoveAssetLink(ctx, "user-a", p.ID, link2.ID, "", f.evt("user-a", "asset.move", api.EventKindMutation, link2.ID)); err != nil {
		t.Fatalf("move link2 out: %v", err)
	}
	if err := f.st.DeleteFolder(ctx, "user-a", p.ID, folderP.ID, f.evt("user-a", "folder.delete", api.EventKindMutation, folderP.ID)); err != nil {
		t.Fatalf("delete freed folder: %v", err)
	}
}

func TestSQLite_HistorySurvivesArchiveWithoutBumpingRevision(t *testing.T) {
	ctx := context.Background()
	f := newStoreFixture(t)
	p := f.createProject("user-a", "History")
	archived, err := f.st.ArchiveProject(ctx, "user-a", p.ID, p.Revision, f.evt("user-a", "project.archive", api.EventKindMutation, p.ID))
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	note := f.evt("user-a", "task.settled", api.EventKindHistory, "task-1")
	note.TargetType = "project_history"
	note.Summary = "task settled"
	entry, err := f.st.AppendHistory(ctx, "user-a", p.ID, note)
	if err != nil || entry.Revision != archived.Revision {
		t.Fatalf("append history after archive: %+v err=%v", entry, err)
	}
	after, err := f.st.Project(ctx, "user-a", p.ID)
	if err != nil || after.Revision != archived.Revision || after.Status != api.StatusArchived || !after.UpdatedAt.Equal(archived.UpdatedAt) {
		t.Fatalf("history changed project state: before=%+v after=%+v err=%v", archived, after, err)
	}
	if _, err := f.st.AppendHistory(ctx, "user-b", p.ID, f.evt("user-b", "hijack", api.EventKindHistory, "task-2")); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign history append err=%v", err)
	}
	entries, err := f.st.ListHistory(ctx, "user-a", p.ID, 10)
	if err != nil || len(entries) != 3 || entries[len(entries)-1].Action != "task.settled" {
		t.Fatalf("history=%+v err=%v", entries, err)
	}
	if _, err := f.st.ListHistory(ctx, "user-b", p.ID, 10); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign history read err=%v", err)
	}
}

func TestSQLite_AdminSummaryCountsOnlyProjectTables(t *testing.T) {
	ctx := context.Background()
	f := newStoreFixture(t)
	a := f.createProject("user-a", "A")
	f.createProject("user-b", "B")
	if _, err := f.st.CreateFolder(ctx, "user-a", a.ID, "sum-folder", "", "One", f.evt("user-a", "folder.create", api.EventKindMutation, "sum-folder")); err != nil {
		t.Fatalf("folder: %v", err)
	}
	if err := f.st.InsertAssetLink(ctx, api.AssetLink{ID: "sum-link", ProjectID: a.ID, OwnerUserID: "user-a",
		AssetID: "asset", AssetVersionID: "ver", Version: 1, ResourceID: "res"}, f.evt("user-a", "asset.link", api.EventKindMutation, "sum-link")); err != nil {
		t.Fatalf("link: %v", err)
	}
	summary, err := f.st.AdminSummary(ctx)
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	if summary.Projects != 2 || summary.ActiveProjects != 2 || summary.ArchivedProjects != 0 ||
		summary.Folders != 1 || summary.AssetLinks != 1 || summary.HistoryEntries < 3 {
		t.Fatalf("summary=%+v", summary)
	}
}

// TestSQLite_AppendHistoryAndDeleteRaceLeavesNoOrphanHistory: a task history
// append racing a project delete either lands before the delete (and is
// removed with the project) or is refused with ErrNotFound after the delete
// won. It must never leave an event row behind for a deleted project.
func TestSQLite_AppendHistoryAndDeleteRaceLeavesNoOrphanHistory(t *testing.T) {
	ctx := context.Background()
	f := newStoreFixture(t)
	for i := 0; i < 20; i++ {
		p := f.createProject("user-a", fmt.Sprintf("HistoryRace%d", i))
		f.clock.advance(time.Millisecond)
		now := f.clock.now
		event := f.evt("user-a", "task.settled", api.EventKindHistory, "task-"+p.ID)
		event.TargetType = "project_history"
		claimID := fmt.Sprintf("del-hist-%d", i)
		var wg sync.WaitGroup
		var appendErr, deleteErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, appendErr = f.st.AppendHistory(ctx, "user-a", p.ID, event)
		}()
		go func() {
			defer wg.Done()
			if err := f.st.BeginDelete(ctx, "user-a", p.ID, claimID, now); err != nil {
				deleteErr = err
				return
			}
			deleteErr = f.st.FinalizeDelete(ctx, "user-a", p.ID, claimID, now)
		}()
		wg.Wait()
		if deleteErr != nil {
			t.Fatalf("iteration %d: deleteErr=%v appendErr=%v", i, deleteErr, appendErr)
		}
		if appendErr != nil && !errors.Is(appendErr, api.ErrNotFound) {
			t.Fatalf("iteration %d: appendErr=%v", i, appendErr)
		}
		var events int
		if err := f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM project_events WHERE project_id = ?`, p.ID).Scan(&events); err != nil {
			t.Fatalf("iteration %d: count events: %v", i, err)
		}
		if events != 0 {
			t.Fatalf("iteration %d: orphan history rows after delete = %d", i, events)
		}
		if _, err := f.st.Project(ctx, "user-a", p.ID); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("iteration %d: project after delete err=%v", i, err)
		}
	}
}

// TestSQLite_ConcurrentRenameSameRevisionOneWins: two renames with the same
// expected business revision race; exactly one changes the name and the other
// receives ErrRevisionConflict. The winning name is durable at revision+1.
func TestSQLite_ConcurrentRenameSameRevisionOneWins(t *testing.T) {
	ctx := context.Background()
	f := newStoreFixture(t)
	for i := 0; i < 12; i++ {
		p := f.createProject("user-a", fmt.Sprintf("RenameRace%d", i))
		names := []string{fmt.Sprintf("WinnerA%d", i), fmt.Sprintf("WinnerB%d", i)}
		events := []api.EventRecord{
			f.evt("user-a", "project.rename", api.EventKindMutation, p.ID),
			f.evt("user-a", "project.rename", api.EventKindMutation, p.ID),
		}
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for j := 0; j < 2; j++ {
			wg.Add(1)
			go func(j int) {
				defer wg.Done()
				_, errs[j] = f.st.RenameProject(ctx, "user-a", p.ID, names[j], p.Revision, events[j])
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
			case errors.Is(err, api.ErrRevisionConflict):
				conflict++
			default:
				t.Fatalf("iteration %d: unexpected rename err=%v", i, err)
			}
		}
		if ok != 1 || conflict != 1 {
			t.Fatalf("iteration %d: ok=%d conflict=%d errs=%v", i, ok, conflict, errs)
		}
		after, err := f.st.Project(ctx, "user-a", p.ID)
		if err != nil || after.Name != names[winner] || after.Revision != p.Revision+1 {
			t.Fatalf("iteration %d: after=%+v err=%v", i, after, err)
		}
	}
}
