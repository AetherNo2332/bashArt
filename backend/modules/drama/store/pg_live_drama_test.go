//go:build pg_live

package store

// Real PostgreSQL live verification of the Drama schema and store. It runs
// against a dedicated, disposable database whose public schema it resets, and
// only under the pg_live build tag:
//
//	BASHART_TEST_PG_DSN=postgres://postgres:postgres@127.0.0.1:5432/bashart_drama_test?sslmode=disable \
//	  go test -tags pg_live ./modules/drama/store -run '^TestPG_Live_DramaStore$' -count=1 -v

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
	"bashart/backend/modules/drama/api"
)

func TestPG_Live_DramaStore(t *testing.T) {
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
	var version string
	if err := db.QueryRowContext(ctx, `SELECT version()`).Scan(&version); err != nil {
		t.Fatalf("select version: %v", err)
	}
	if _, err := db.ExecContext(ctx, `DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("apply migrations (postgres): %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("apply migrations second time (idempotent): %v", err)
	}
	var migrated int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&migrated); err != nil {
		t.Fatalf("count schema_migrations: %v", err)
	}
	all, err := migrations.All()
	if err != nil {
		t.Fatalf("list migrations: %v", err)
	}
	if migrated != len(all) {
		t.Fatalf("migration ledger has %d rows, expected %d", migrated, len(all))
	}
	t.Logf("PG_LIVE_DRAMA_OK postgres=%q migrations=%d", version, migrated)

	now := time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC)
	seq := 0
	wrapped, err := sqldb.Open(db, "postgres")
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Deps{DB: wrapped, Now: func() time.Time { return now },
		NewID: func() (string, error) { seq++; return fmt.Sprintf("pg-id-%d", seq), nil }})
	if err != nil {
		t.Fatal(err)
	}

	// Real table round-trip + migration-created unique/partial indexes.
	w := api.Work{ID: "w1", OwnerUserID: "u1", Settings: api.WorkSettings{Title: "剧", AspectRatio: "9:16", Language: "zh-CN",
		Mode: api.ModeEpisodeConfirm, Concurrency: 4, PromptMaxChars: 2000}, Status: api.WorkDraft, Phase: "bible",
		Revision: 1, CreatedAt: now, UpdatedAt: now}
	if err := s.CreateWork(ctx, w); err != nil {
		t.Fatalf("create work: %v", err)
	}
	gotWork, err := s.Work(ctx, "w1")
	if err != nil || gotWork.Settings.Title != "剧" || gotWork.OwnerUserID != "u1" {
		t.Fatalf("work roundtrip: %+v %v", gotWork, err)
	}
	chapters := []api.Chapter{
		{ID: "c1", WorkID: "w1", Index: 1, Title: "一", Content: "abcd", CharCount: 4, CreatedAt: now},
		{ID: "c2", WorkID: "w1", Index: 2, Title: "二", Content: "efgh", CharCount: 4, CreatedAt: now},
	}
	if err := s.ReplaceChapters(ctx, "w1", chapters); err != nil {
		t.Fatalf("replace chapters: %v", err)
	}
	// Transaction rollback: duplicate chapter index must abort and keep the old rows.
	bad := []api.Chapter{
		{ID: "x1", WorkID: "w1", Index: 1, Content: "a", CharCount: 1, CreatedAt: now},
		{ID: "x2", WorkID: "w1", Index: 1, Content: "b", CharCount: 1, CreatedAt: now},
	}
	if err := s.ReplaceChapters(ctx, "w1", bad); err == nil {
		t.Fatal("duplicate chapter index must fail in PostgreSQL")
	}
	after, err := s.Chapters(ctx, "w1")
	if err != nil || len(after) != 2 || after[0].ID != "c1" {
		t.Fatalf("failed replace must roll back in PostgreSQL: %+v %v", after, err)
	}

	ep := api.Episode{ID: "e1", WorkID: "w1", Index: 1, Title: "第1集", ChapterIndexes: []int{1, 2}, CharCount: 8,
		Stage: api.StageScript, Status: api.EpisodePending, Revision: 1, CreatedAt: now, UpdatedAt: now}
	if err := s.CreateEpisodes(ctx, "w1", []api.Episode{ep}); err != nil {
		t.Fatalf("create episodes: %v", err)
	}
	if _, err := s.Episode(ctx, "e1"); err != nil {
		t.Fatalf("episode roundtrip: %v", err)
	}
	v1, err := s.AppendVersion(ctx, api.Version{WorkID: "w1", EpisodeID: "e1", SubjectKind: api.VersionScript, SubjectID: "e1", PayloadJSON: `{"content":"a"}`, ContentHash: "h1", CreatedAt: now})
	if err != nil || v1.Version != 1 {
		t.Fatalf("append version 1: %+v %v", v1, err)
	}
	v2, err := s.AppendVersion(ctx, api.Version{WorkID: "w1", EpisodeID: "e1", SubjectKind: api.VersionScript, SubjectID: "e1", PayloadJSON: `{"content":"b"}`, ContentHash: "h2", CreatedAt: now})
	if err != nil || v2.Version != 2 {
		t.Fatalf("append version 2: %+v %v", v2, err)
	}
	shots := []api.Shot{{ID: "s1", WorkID: "w1", EpisodeID: "e1", Index: 1, DurationSeconds: 5, Status: "pending", CreatedAt: now, UpdatedAt: now}}
	if _, err := s.SaveStoryboard(ctx, api.Version{WorkID: "w1", EpisodeID: "e1", SubjectKind: api.VersionStoryboard, SubjectID: "e1", PayloadJSON: `{}`, ContentHash: "sb", CreatedAt: now}, shots); err != nil {
		t.Fatalf("save storyboard: %v", err)
	}
	if got, err := s.Shots(ctx, "e1"); err != nil || len(got) != 1 {
		t.Fatalf("shots roundtrip: %v %v", got, err)
	}
	if _, err := s.Shot(ctx, "s1"); err != nil {
		t.Fatalf("shot lookup: %v", err)
	}

	// Conditional UPDATE race: exactly one claim may win under READ COMMITTED.
	job := api.Job{ID: "j1", WorkID: "w1", EpisodeID: "e1", ShotID: "s1", Kind: api.JobVideo, State: api.JobQueued,
		InputHash: "ih1", IdempotencyKey: "drama:j1", Attempt: 1, CreatedAt: now, UpdatedAt: now}
	if err := s.InsertJob(ctx, job); err != nil {
		t.Fatalf("insert job: %v", err)
	}
	job.PinnedRefs = []api.ReferenceBinding{{ID: "pin-pg", AssetID: "a1", AssetVersion: 1, ResourceID: "res-pinned-pg"}}
	if err := s.SaveJob(ctx, job); err != nil {
		t.Fatalf("save pinned refs: %v", err)
	}
	wins := 0
	mu := sync.Mutex{}
	wg := sync.WaitGroup{}
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := s.ClaimJob(ctx, "j1", now)
			if err != nil {
				errs <- err
				return
			}
			if ok {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent claim error: %v", err)
	}
	if wins != 1 {
		t.Fatalf("exactly one concurrent claim must win, got %d", wins)
	}
	// Partial unique index on idempotency_key: non-empty duplicates are refused,
	// empty keys do not collide.
	dup := job
	dup.ID = "j2"
	if err := s.InsertJob(ctx, dup); err == nil {
		t.Fatal("duplicate non-empty idempotency key must fail in PostgreSQL")
	}
	empty := job
	empty.ID, empty.IdempotencyKey = "j3", ""
	if err := s.InsertJob(ctx, empty); err != nil {
		t.Fatalf("empty idempotency keys must not collide: %v", err)
	}

	item := api.BillingItem{ID: "bi1", WorkID: "w1", JobID: "j1", Kind: api.JobVideo, TaskID: "t1", OrderID: "o1",
		State: api.BillingSubmitted, AmountMicrocredits: 42, InputHash: "ih1", Attempt: 1, CreatedAt: now, UpdatedAt: now}
	if err := s.InsertBillingItem(ctx, item); err != nil {
		t.Fatalf("insert billing item: %v", err)
	}
	receipt := api.Receipt{ID: "r1", WorkID: "w1", JobID: "j1", BillingItemID: "bi1", OrderID: "o1", InputHash: "ih1",
		ObservedStatus: "settled", AmountMicrocredits: 42, Applied: true, CreatedAt: now}
	inserted, err := s.InsertReceipt(ctx, receipt)
	if err != nil || !inserted {
		t.Fatalf("first receipt: %v %v", inserted, err)
	}
	receipt.ID = "r2"
	inserted, err = s.InsertReceipt(ctx, receipt)
	if err != nil || inserted {
		t.Fatalf("duplicate receipt must be ignored: %v %v", inserted, err)
	}
	if _, err := s.LatestVersion(ctx, api.VersionPrompt, "missing"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing version must be ErrNotFound, got %v", err)
	}

	// Tree-level counts as a smoke check of real PG tables.
	var workCount, chapterCount, jobCount int
	if err := db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM drama_works), (SELECT COUNT(*) FROM drama_chapters), (SELECT COUNT(*) FROM drama_jobs)`).Scan(&workCount, &chapterCount, &jobCount); err != nil {
		t.Fatalf("count drama tables: %v", err)
	}
	if workCount != 1 || chapterCount != 2 || jobCount != 2 {
		t.Fatalf("unexpected PG row counts: works=%d chapters=%d jobs=%d", workCount, chapterCount, jobCount)
	}
	// Delete-arbitration reference projection on real PostgreSQL: the count
	// query and the LIKE/ESCAPE + exact JSON decode paths must work on PG too.
	if err := s.ReplaceReferenceBindings(ctx, "w1", "e1", "s1", []api.ReferenceBinding{{
		ID: "pg-bind", WorkID: "w1", EpisodeID: "e1", ShotID: "s1", Kind: "image", Ordinal: 1,
		AssetID: "a1", AssetVersion: 1, ResourceID: "res-binding-pg", CreatedAt: now,
	}}); err != nil {
		t.Fatalf("insert binding for reference projection: %v", err)
	}
	if err := s.UpsertCut(ctx, api.Cut{
		ID: "pg-cut", WorkID: "w1", EpisodeID: "e1", ShotID: "s1", Kind: api.CutClip,
		AssetID: "a1", AssetVersion: 1, ResourceID: "res-cut-pg", State: api.CutStale,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("insert cut for reference projection: %v", err)
	}
	if err := s.InsertExportArtifact(ctx, api.ExportArtifact{
		ID: "pg-art", WorkID: "w1", PackageID: "pg-pkg", AssetID: "a1", AssetVersion: 1,
		ResourceID: "res-artifact-pg", CreatedAt: now,
	}); err != nil {
		t.Fatalf("insert export artifact for reference projection: %v", err)
	}
	if err := s.InsertPackage(ctx, api.Package{
		ID: "pg-pkg", WorkID: "w1", OwnerUserID: "u1", Direction: api.PackageExport, State: api.PackageSucceeded,
		ManifestJSON: `{"work_id":"w1","zip_resource_id":"res-zip-pg","source_resource_id":"res-source-pg"}`,
		CreatedAt:    now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("insert package for reference projection: %v", err)
	}
	for _, resourceID := range []string{
		"res-binding-pg", "res-cut-pg", "res-pinned-pg", "res-artifact-pg", "res-zip-pg", "res-source-pg",
	} {
		referenced, err := s.ResourceReferenced(ctx, resourceID)
		if err != nil || !referenced {
			t.Fatalf("ResourceReferenced(%q) on PG = %v, %v; want true", resourceID, referenced, err)
		}
	}
	if referenced, err := s.ResourceReferenced(ctx, "res-pg-none"); err != nil || referenced {
		t.Fatalf("ResourceReferenced(unknown) on PG = %v, %v; want false", referenced, err)
	}
	if err := s.ReplaceReferenceBindings(ctx, "w1", "e1", "s1", nil); err != nil {
		t.Fatalf("clear binding for reference projection: %v", err)
	}
	if referenced, err := s.ResourceReferenced(ctx, "res-binding-pg"); err != nil || referenced {
		t.Fatalf("ResourceReferenced(cleared binding) on PG = %v, %v; want false", referenced, err)
	}
	t.Logf("PG_LIVE_DRAMA_ROUNDTRIP_OK wins=%d receipts=1 migrations=%d", wins, migrated)
}
