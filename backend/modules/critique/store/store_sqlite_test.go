package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
	"bashart/backend/modules/critique/api"
	"bashart/backend/modules/critique/rubric"

	_ "modernc.org/sqlite"
)

var fixedNow = time.Date(2026, 12, 17, 2, 0, 0, 0, time.UTC)

func newSQLiteStore(t *testing.T) *S {
	t.Helper()
	dsn := "file:" + filepath.Join(t.TempDir(), "critique.db") + "?_pragma=busy_timeout(15000)&_pragma=journal_mode(WAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(context.Background(), db); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	wrapped, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Deps{DB: wrapped, Now: func() time.Time { return fixedNow }})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func sampleSourceRef() api.SourceRef {
	return api.SourceRef{
		Scope: api.ScopeRef{Type: api.ScopeTypeAsset, ID: "asset-1"}, ObjectID: "asset-1",
		Version: "1", Kind: api.SourceKindImage,
	}
}

func sampleReport(id, owner string) api.CritiqueReport {
	return api.CritiqueReport{
		ID: id, OwnerUserID: owner, Source: sampleSourceRef(), InputFingerprint: "sha256:fp1",
		RubricVersion: api.DefaultRubricVersion, Payload: json.RawMessage(`{"schema_version":"critique-report/v1"}`),
		CreatedAt: fixedNow,
	}
}

func sampleJob(id, owner, key string) api.ReviewJob {
	return api.ReviewJob{
		ID: id, OwnerUserID: owner, Source: sampleSourceRef(), InputFingerprint: "sha256:fp1",
		RubricVersion: api.DefaultRubricVersion, Intent: api.ReviewIntent{Goal: "让主体更突出"},
		MaxChargeMicrocredits: 500, Status: api.ReviewPending, IdempotencyKey: key, RequestHash: "hash-" + id,
		CreatedAt: fixedNow, UpdatedAt: fixedNow,
	}
}

func sampleStep(id, jobID, owner, kind, dimension, idem string) api.ReviewStep {
	return api.ReviewStep{
		ID: id, JobID: jobID, OwnerUserID: owner, Seq: 1, Kind: kind, Dimension: dimension,
		Status: api.StepPending, IdempotencyKey: idem, InputFingerprint: "sha256:stepfp",
		InputJSON: `{"kind":"scene","prompt":"p","rubric_version":"v","references":[]}`,
		CreatedAt: fixedNow, UpdatedAt: fixedNow,
	}
}

func TestSQLite_RubricImmutableAndIdempotent(t *testing.T) {
	ctx := context.Background()
	s := newSQLiteStore(t)
	rv := rubric.Default()
	if err := s.PutRubric(ctx, rv); err != nil {
		t.Fatalf("put default rubric: %v", err)
	}
	got, err := s.GetRubric(ctx, api.DefaultRubricVersion)
	if err != nil {
		t.Fatal(err)
	}
	if string(got.Payload) != string(rv.Payload) || got.Version != rv.Version || got.CreatedAt.IsZero() {
		t.Fatalf("rubric round trip = %+v", got)
	}
	if err := s.PutRubric(ctx, rv); err != nil {
		t.Fatalf("idempotent put: %v", err)
	}
	changed := rv
	changed.Payload = json.RawMessage(`{"format":"critique-rubric/v1","version":"critique-rubric/v1","scenes":[],"dimensions":[]}`)
	if err := s.PutRubric(ctx, changed); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("changed payload under same version = %v, want ErrConflict", err)
	}
	got, _ = s.GetRubric(ctx, api.DefaultRubricVersion)
	if string(got.Payload) != string(rv.Payload) {
		t.Fatal("immutable rubric payload was overwritten")
	}
	if _, err := s.GetRubric(ctx, "missing-version"); !errors.Is(err, api.ErrRubricMissing) {
		t.Fatalf("missing rubric = %v", err)
	}
}

func TestSQLite_ReportVersionsImmutableHistory(t *testing.T) {
	ctx := context.Background()
	s := newSQLiteStore(t)
	u1 := api.Caller{UserID: "u1"}
	r1, err := s.AppendReportVersion(ctx, sampleReport("rep-1", "u1"))
	if err != nil {
		t.Fatal(err)
	}
	if r1.Version != 1 || r1.Status != api.ReportCurrent {
		t.Fatalf("first append = version %d status %q", r1.Version, r1.Status)
	}
	r2in := sampleReport("rep-2", "u1")
	r2in.Source.Version = "2"
	r2in.InputFingerprint = "sha256:fp2"
	r2in.CreatedAt = fixedNow.Add(time.Minute)
	r2, err := s.AppendReportVersion(ctx, r2in)
	if err != nil {
		t.Fatal(err)
	}
	if r2.Version != 2 || r2.Status != api.ReportCurrent {
		t.Fatalf("second append = version %d status %q", r2.Version, r2.Status)
	}
	old, err := s.GetReport(ctx, u1, "rep-1")
	if err != nil {
		t.Fatal(err)
	}
	if old.Status != api.ReportSuperseded || old.Version != 1 || string(old.Payload) != string(r1.Payload) ||
		old.Source.Version != "1" || old.InputFingerprint != "sha256:fp1" {
		t.Fatalf("old report changed: %+v", old)
	}
	// An idempotent replay of the old report returns the stored row (status is
	// derived) and never rewrites its payload.
	replayed, err := s.AppendReportVersion(ctx, sampleReport("rep-1", "u1"))
	if err != nil || replayed.Status != api.ReportSuperseded || replayed.Version != 1 {
		t.Fatalf("replay old report = %+v err=%v", replayed, err)
	}
	history, err := s.ListReports(ctx, u1, api.SourceRef{Scope: sampleSourceRef().Scope, ObjectID: "asset-1", Kind: api.SourceKindImage})
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 || history[0].ID != "rep-2" || history[1].ID != "rep-1" {
		t.Fatalf("history order = %+v", history)
	}
	// A different lineage starts its own version sequence.
	other := sampleReport("rep-3", "u1")
	other.Source.ObjectID = "asset-2"
	other.Source.Scope.ID = "asset-2"
	saved, err := s.AppendReportVersion(ctx, other)
	if err != nil || saved.Version != 1 {
		t.Fatalf("other lineage append = %+v err=%v", saved, err)
	}
}

func TestSQLite_ReportConflictAndOwnerScopeIsolation(t *testing.T) {
	ctx := context.Background()
	s := newSQLiteStore(t)
	u1 := api.Caller{UserID: "u1"}
	u2 := api.Caller{UserID: "u2"}
	if _, err := s.AppendReportVersion(ctx, sampleReport("rep-1", "u1")); err != nil {
		t.Fatal(err)
	}
	changed := sampleReport("rep-1", "u1")
	changed.Payload = json.RawMessage(`{"schema_version":"critique-report/v1","changed":true}`)
	if _, err := s.AppendReportVersion(ctx, changed); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("same id different payload = %v, want ErrConflict", err)
	}
	wrongVersion := sampleReport("rep-x", "u1")
	wrongVersion.Version = 9
	if _, err := s.AppendReportVersion(ctx, wrongVersion); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("wrong explicit version = %v, want ErrConflict", err)
	}
	if _, err := s.GetReport(ctx, u2, "rep-1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign get report = %v, want ErrNotFound", err)
	}
	list, err := s.ListReports(ctx, u2, api.SourceRef{Scope: sampleSourceRef().Scope, ObjectID: "asset-1", Kind: api.SourceKindImage})
	if err != nil || len(list) != 0 {
		t.Fatalf("foreign list reports = %+v err=%v", list, err)
	}
	empty, err := s.ListReports(ctx, u1, api.SourceRef{Scope: sampleSourceRef().Scope, ObjectID: "asset-other", Kind: api.SourceKindImage})
	if err != nil || len(empty) != 0 {
		t.Fatalf("other scope list reports = %+v err=%v", empty, err)
	}
	if _, err := s.AppendReportVersion(ctx, api.CritiqueReport{}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("empty report = %v, want ErrInvalid", err)
	}
}

func TestSQLite_ReportConcurrentAppendKeepsSingleCurrent(t *testing.T) {
	ctx := context.Background()
	s := newSQLiteStore(t)
	const workers = 4
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			report := sampleReport("rep-c-"+string(rune('a'+i)), "u1")
			report.CreatedAt = fixedNow
			_, err := s.AppendReportVersion(ctx, report)
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	success := 0
	for err := range errs {
		if err == nil {
			success++
			continue
		}
		if !errors.Is(err, api.ErrConflict) {
			t.Fatalf("concurrent append error = %v, want ErrConflict", err)
		}
	}
	if success < 1 {
		t.Fatal("no concurrent append succeeded")
	}
	history, err := s.ListReports(ctx, api.Caller{UserID: "u1"}, api.SourceRef{
		Scope: sampleSourceRef().Scope, ObjectID: "asset-1", Kind: api.SourceKindImage})
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != success {
		t.Fatalf("persisted rows = %d, successes = %d", len(history), success)
	}
	current := 0
	for i, report := range history {
		if report.Status == api.ReportCurrent {
			current++
		}
		if report.Version != success-i {
			t.Fatalf("version sequence is not contiguous: %+v", history)
		}
	}
	if current != 1 {
		t.Fatalf("current report count = %d, want 1", current)
	}
}

func TestSQLite_JobAndStepLifecycleCAS(t *testing.T) {
	ctx := context.Background()
	s := newSQLiteStore(t)
	u1 := api.Caller{UserID: "u1"}
	u2 := api.Caller{UserID: "u2"}
	job := sampleJob("job-1", "u1", "key-1")
	saved, created, err := s.CreateJob(ctx, job)
	if err != nil || !created || saved.Revision != 1 || saved.CreatedAt.IsZero() {
		t.Fatalf("create job = %+v created=%v err=%v", saved, created, err)
	}
	again, created, err := s.CreateJob(ctx, job)
	if err != nil || created || again.ID != "job-1" {
		t.Fatalf("replay create job = %+v created=%v err=%v", again, created, err)
	}
	otherID := job
	otherID.ID = "job-2"
	otherID.RequestHash = "other"
	existing, created, err := s.CreateJob(ctx, otherID)
	if err != nil || created || existing.ID != "job-1" {
		t.Fatalf("request-key dedupe = %+v created=%v err=%v", existing, created, err)
	}
	anonymous := job
	anonymous.ID = "job-3"
	anonymous.IdempotencyKey = ""
	if _, created, err := s.CreateJob(ctx, anonymous); err != nil || !created {
		t.Fatalf("anonymous job = created %v err %v", created, err)
	}
	if _, err := s.GetJob(ctx, u2, "job-1"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("foreign get job = %v", err)
	}
	byKey, found, err := s.JobByRequestKey(ctx, "u1", "key-1")
	if err != nil || !found || byKey.ID != "job-1" {
		t.Fatalf("job by request key = %+v found=%v err=%v", byKey, found, err)
	}
	// CAS: a stale revision is a conflict and never overwrites.
	updated := saved
	updated.Status = api.ReviewRunning
	updated.UpdatedAt = fixedNow.Add(time.Minute)
	next, err := s.UpdateJob(ctx, updated, saved.Revision)
	if err != nil || next.Revision != 2 {
		t.Fatalf("update job = %+v err=%v", next, err)
	}
	if _, err := s.UpdateJob(ctx, updated, saved.Revision); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("stale job revision = %v, want ErrConflict", err)
	}
	if _, err := s.UpdateJob(ctx, api.ReviewJob{ID: "missing", OwnerUserID: "u1"}, 1); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing job update = %v", err)
	}
	step := sampleStep("step-1", "job-1", "u1", api.StepKindScene, "", "idem-1")
	if err := s.InsertSteps(ctx, []api.ReviewStep{step}); err != nil {
		t.Fatal(err)
	}
	steps, err := s.ListSteps(ctx, u1, "job-1")
	if err != nil || len(steps) != 1 || steps[0].ID != "step-1" || steps[0].Revision != 1 {
		t.Fatalf("list steps = %+v err=%v", steps, err)
	}
	foreignSteps, err := s.ListSteps(ctx, u2, "job-1")
	if err != nil || len(foreignSteps) != 0 {
		t.Fatalf("foreign list steps = %+v err=%v", foreignSteps, err)
	}
	submitted := steps[0]
	submitted.Status = api.StepSubmitted
	submitted.TaskID = "task-1"
	submitted.Attempt = 1
	submitted.UpdatedAt = fixedNow.Add(time.Minute)
	nextStep, err := s.UpdateStep(ctx, submitted, steps[0].Revision)
	if err != nil || nextStep.Revision != 2 || nextStep.TaskID != "task-1" {
		t.Fatalf("update step = %+v err=%v", nextStep, err)
	}
	if _, err := s.UpdateStep(ctx, submitted, steps[0].Revision); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("stale step revision = %v, want ErrConflict", err)
	}
	dup := sampleStep("step-2", "job-1", "u1", api.StepKindScene, "", "idem-2")
	if err := s.InsertSteps(ctx, []api.ReviewStep{dup}); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("duplicate plan step = %v, want ErrConflict", err)
	}
	// JobByReportID is owner scoped.
	jobWithReport := next
	jobWithReport.ReportID = "rep-1"
	jobWithReport.UpdatedAt = fixedNow.Add(2 * time.Minute)
	if _, err := s.UpdateJob(ctx, jobWithReport, next.Revision); err != nil {
		t.Fatal(err)
	}
	if _, found, err := s.JobByReportID(ctx, u2, "rep-1"); err != nil || found {
		t.Fatalf("foreign job by report = found %v err %v", found, err)
	}
	if job, found, err := s.JobByReportID(ctx, u1, "rep-1"); err != nil || !found || job.ID != "job-1" {
		t.Fatalf("job by report = %+v found=%v err=%v", job, found, err)
	}
}

func TestSQLite_StepInsertRollsBackAtomically(t *testing.T) {
	ctx := context.Background()
	s := newSQLiteStore(t)
	job := sampleJob("job-rollback", "u1", "")
	if _, _, err := s.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	a := sampleStep("st-a", "job-rollback", "u1", api.StepKindScene, "", "idem-a")
	b := sampleStep("st-b", "job-rollback", "u1", api.StepKindScene, "", "idem-b")
	if err := s.InsertSteps(ctx, []api.ReviewStep{a, b}); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("duplicate step batch = %v, want ErrConflict", err)
	}
	steps, err := s.ListSteps(ctx, api.Caller{UserID: "u1"}, "job-rollback")
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 0 {
		t.Fatalf("rollback left %d steps behind", len(steps))
	}
}

func TestSQLite_ReportReplayIgnoresClockAndConcurrentSameID(t *testing.T) {
	ctx := context.Background()
	s := newSQLiteStore(t)
	u1 := api.Caller{UserID: "u1"}
	first := sampleReport("critique-report-job-1", "u1")
	first.CreatedAt = fixedNow
	saved, err := s.AppendReportVersion(ctx, first)
	if err != nil || saved.Version != 1 {
		t.Fatalf("first append = %+v err=%v", saved, err)
	}
	// The same report identity replayed with a later clock reading is the
	// immutable report already stored; no second version is created.
	replay := sampleReport("critique-report-job-1", "u1")
	replay.CreatedAt = fixedNow.Add(5 * time.Minute)
	got, err := s.AppendReportVersion(ctx, replay)
	if err != nil || got.ID != first.ID || got.Version != 1 || !got.CreatedAt.Equal(fixedNow) {
		t.Fatalf("replay = %+v err=%v", got, err)
	}
	changed := replay
	changed.Payload = json.RawMessage(`{"schema_version":"critique-report/v1","changed":true}`)
	if _, err := s.AppendReportVersion(ctx, changed); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("same report id different payload = %v, want ErrConflict", err)
	}
	// Concurrent aggregation of the same job id converges on one report row:
	// the loser gets ErrConflict (or replay) and retries reading the winner.
	const workers = 4
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			report := sampleReport("critique-report-job-2", "u1")
			report.Source.ObjectID = "asset-2"
			report.Source.Scope.ID = "asset-2"
			report.CreatedAt = fixedNow.Add(time.Duration(i) * time.Second)
			for attempt := 0; attempt < 6; attempt++ {
				if _, err := s.AppendReportVersion(ctx, report); err == nil {
					errs <- nil
					return
				} else if !errors.Is(err, api.ErrConflict) {
					errs <- err
					return
				}
			}
			errs <- errors.New("concurrent same-id append did not converge")
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	history, err := s.ListReports(ctx, u1, api.SourceRef{
		Scope: api.ScopeRef{Type: api.ScopeTypeAsset, ID: "asset-2"}, ObjectID: "asset-2", Kind: api.SourceKindImage})
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0].Version != 1 || history[0].ID != "critique-report-job-2" {
		t.Fatalf("same-job concurrent reports = %+v", history)
	}
}
