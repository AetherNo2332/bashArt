//go:build pg_live

package store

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
	"bashart/backend/modules/critique/api"
	"bashart/backend/modules/critique/rubric"
)

func TestPG_Live_CritiqueStore(t *testing.T) {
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
	if _, err := db.ExecContext(ctx, `DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("apply migrations (postgres): %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("apply migrations second time: %v", err)
	}
	var pgVersion, migrationName string
	if err := db.QueryRowContext(ctx, `SELECT version()`).Scan(&pgVersion); err != nil {
		t.Fatalf("pg version: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT name FROM schema_migrations WHERE version = '00025'`).Scan(&migrationName); err != nil {
		t.Fatalf("migration ledger 00025: %v", err)
	}
	if migrationName != "critique" {
		t.Fatalf("migration 00025 name = %q", migrationName)
	}
	t.Logf("pg_live critique: %s; migration 00025 name=%s", pgVersion, migrationName)

	wrapped, err := sqldb.Open(db, "postgres")
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Deps{DB: wrapped, Now: func() time.Time { return fixedNow }})
	if err != nil {
		t.Fatal(err)
	}
	// Rubric immutability and round trip.
	if err := s.PutRubric(ctx, rubric.Default()); err != nil {
		t.Fatalf("put rubric: %v", err)
	}
	if err := s.PutRubric(ctx, rubric.Default()); err != nil {
		t.Fatalf("idempotent put rubric: %v", err)
	}
	gotRubric, err := s.GetRubric(ctx, api.DefaultRubricVersion)
	if err != nil || len(gotRubric.Payload) == 0 {
		t.Fatalf("get rubric = %+v err=%v", gotRubric, err)
	}
	changed := rubric.Default()
	changed.Payload = []byte(`{"format":"critique-rubric/v1","version":"critique-rubric/v1","scenes":[{"id":"a","title":"A","dimensions":["a"]}],"dimensions":[{"id":"a","title":"A"}]}`)
	if err := s.PutRubric(ctx, changed); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("changed rubric payload = %v, want ErrConflict", err)
	}
	// Report version append, supersede, replay and owner isolation.
	u1 := api.Caller{UserID: "u1"}
	u2 := api.Caller{UserID: "u2"}
	r1, err := s.AppendReportVersion(ctx, sampleReport("rep-1", "u1"))
	if err != nil || r1.Version != 1 || r1.Status != api.ReportCurrent {
		t.Fatalf("append r1 = %+v err=%v", r1, err)
	}
	r2in := sampleReport("rep-2", "u1")
	r2in.Source.Version = "2"
	r2in.InputFingerprint = "sha256:fp2"
	r2in.CreatedAt = fixedNow.Add(time.Minute)
	r2, err := s.AppendReportVersion(ctx, r2in)
	if err != nil || r2.Version != 2 || r2.Status != api.ReportCurrent {
		t.Fatalf("append r2 = %+v err=%v", r2, err)
	}
	old, err := s.GetReport(ctx, u1, "rep-1")
	if err != nil || old.Status != api.ReportSuperseded || old.Version != 1 {
		t.Fatalf("old report = %+v err=%v", old, err)
	}
	replayReport := sampleReport("rep-1", "u1")
	replayReport.CreatedAt = fixedNow.Add(5 * time.Minute)
	replayed, err := s.AppendReportVersion(ctx, replayReport)
	if err != nil || replayed.Status != api.ReportSuperseded || replayed.Version != 1 {
		t.Fatalf("replay old report = %+v err=%v", replayed, err)
	}
	if _, err := s.GetReport(ctx, u2, "rep-1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign get report = %v", err)
	}
	// The partial unique index allows exactly one current report per lineage.
	_, err = db.ExecContext(ctx, `INSERT INTO critique_reports
(id, owner_user_id, scope_type, scope_id, source_object_id, source_version, source_kind, version, input_fingerprint, rubric_version, status, payload_json, created_at)
VALUES ('rep-direct', 'u1', 'asset', 'asset-1', 'asset-1', '2', 'image', 3, 'sha256:fp2', 'critique-rubric/v1', 'current', '{}', '2026-12-17T02:00:00Z')`)
	if err == nil {
		t.Fatal("partial unique current index accepted a second current report")
	}
	// Job idempotency slot, CAS and rollback.
	job := sampleJob("job-1", "u1", "key-1")
	if _, created, err := s.CreateJob(ctx, job); err != nil || !created {
		t.Fatalf("create job created=%v err=%v", created, err)
	}
	dup := job
	dup.ID = "job-2"
	if existing, created, err := s.CreateJob(ctx, dup); err != nil || created || existing.ID != "job-1" {
		t.Fatalf("request key dedupe existing=%+v created=%v err=%v", existing, created, err)
	}
	updated := job
	updated.Status = api.ReviewRunning
	updated.UpdatedAt = fixedNow.Add(time.Minute)
	next, err := s.UpdateJob(ctx, updated, 1)
	if err != nil || next.Revision != 2 {
		t.Fatalf("update job = %+v err=%v", next, err)
	}
	if _, err := s.UpdateJob(ctx, updated, 1); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("stale job CAS = %v, want ErrConflict", err)
	}
	// Trigger-injected rollback: the valid first row must not survive.
	if _, err := db.ExecContext(ctx, `CREATE OR REPLACE FUNCTION critique_pg_live_fail_step() RETURNS trigger AS $$
BEGIN
  IF NEW.dimension = 'boom' THEN
    RAISE EXCEPTION 'injected step failure';
  END IF;
  RETURN NEW;
END; $$ LANGUAGE plpgsql`); err != nil {
		t.Fatalf("create trigger function: %v", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER critique_pg_live_fail_step BEFORE INSERT ON critique_review_steps
FOR EACH ROW EXECUTE FUNCTION critique_pg_live_fail_step()`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	good := sampleStep("st-good", "job-1", "u1", api.StepKindDimension, "composition", "idem-good")
	boom := sampleStep("st-boom", "job-1", "u1", api.StepKindDimension, "boom", "idem-boom")
	if err := s.InsertSteps(ctx, []api.ReviewStep{good, boom}); err == nil {
		t.Fatal("trigger injected failure did not fail InsertSteps")
	}
	steps, err := s.ListSteps(ctx, u1, "job-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 0 {
		t.Fatalf("trigger rollback left %d steps behind", len(steps))
	}
	// Normal step insert then duplicate plan conflict proves the unique index.
	if err := s.InsertSteps(ctx, []api.ReviewStep{good}); err != nil {
		t.Fatalf("insert good step: %v", err)
	}
	samePlan := sampleStep("st-good-2", "job-1", "u1", api.StepKindDimension, "composition", "idem-good-2")
	if err := s.InsertSteps(ctx, []api.ReviewStep{samePlan}); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("duplicate plan = %v, want ErrConflict", err)
	}
	// Concurrent appends: exactly one winner at a version, the rest conflict,
	// and the final lineage has one contiguous version sequence with one current.
	const workers = 4
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	successes := make(chan string, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			report := sampleReport(fmt.Sprintf("rep-pg-%d", i), "u1")
			report.Source.ObjectID = "asset-pg-concurrent"
			report.Source.Scope.ID = "asset-pg-concurrent"
			saved, err := s.AppendReportVersion(ctx, report)
			if err == nil {
				successes <- saved.ID
			}
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	close(successes)
	successCount := 0
	for id := range successes {
		_ = id
		successCount++
	}
	for err := range errs {
		if err == nil {
			continue
		}
		if !errors.Is(err, api.ErrConflict) {
			t.Fatalf("concurrent append error = %v, want ErrConflict", err)
		}
	}
	if successCount < 1 {
		t.Fatal("no concurrent append succeeded")
	}
	history, err := s.ListReports(ctx, u1, api.SourceRef{
		Scope:    api.ScopeRef{Type: api.ScopeTypeAsset, ID: "asset-pg-concurrent"},
		ObjectID: "asset-pg-concurrent", Kind: api.SourceKindImage})
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != successCount {
		t.Fatalf("history rows = %d, successes = %d", len(history), successCount)
	}
	current := 0
	for i, report := range history {
		if report.Status == api.ReportCurrent {
			current++
		}
		if report.Version != successCount-i {
			t.Fatalf("non-contiguous versions: %+v", history)
		}
	}
	if current != 1 {
		t.Fatalf("current reports = %d, want 1", current)
	}
	t.Logf("pg_live critique: reports=%d concurrent successes=%d current=%d", len(history), successCount, current)
}
