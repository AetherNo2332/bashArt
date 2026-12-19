package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
	"bashart/backend/modules/drama/api"

	_ "modernc.org/sqlite"
)

func newDramaStore(t *testing.T) (*S, time.Time) {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "drama.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 17, 2, 0, 0, 0, time.UTC)
	seq := 0
	wrapped, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Deps{DB: wrapped, Now: func() time.Time { return now },
		NewID: func() (string, error) { seq++; return "auto-" + itoa(seq), nil }})
	if err != nil {
		t.Fatal(err)
	}
	return s, now
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}

func seedWork(t *testing.T, s *S, now time.Time) api.Work {
	t.Helper()
	w := api.Work{
		ID: "w1", OwnerUserID: "u1", Settings: api.WorkSettings{Title: "剧", AspectRatio: "9:16", Language: "zh-CN",
			Mode: api.ModeEpisodeConfirm, Concurrency: 4, PromptMaxChars: 2000},
		Status: api.WorkDraft, Phase: "bible", Revision: 1, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.CreateWork(context.Background(), w); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestSQLite_WorkChapterEpisodeRoundTrip(t *testing.T) {
	ctx := context.Background()
	s, now := newDramaStore(t)
	w := seedWork(t, s, now)
	got, err := s.Work(ctx, w.ID)
	if err != nil || got.Settings.Title != "剧" || got.OwnerUserID != "u1" || got.Revision != 1 {
		t.Fatalf("work roundtrip failed: %+v %v", got, err)
	}
	list, err := s.ListWorks(ctx, "u1")
	if err != nil || len(list) != 1 {
		t.Fatalf("list works failed: %v %v", list, err)
	}
	chapters := []api.Chapter{
		{ID: "c1", WorkID: "w1", Index: 1, Title: "一", Content: "abc", CharCount: 3, CreatedAt: now},
		{ID: "c2", WorkID: "w1", Index: 2, Title: "二", Content: "defg", CharCount: 4, CreatedAt: now},
	}
	if err := s.ReplaceChapters(ctx, "w1", chapters); err != nil {
		t.Fatal(err)
	}
	gotChapters, err := s.Chapters(ctx, "w1")
	if err != nil || len(gotChapters) != 2 || gotChapters[1].Content != "defg" {
		t.Fatalf("chapters roundtrip failed: %+v %v", gotChapters, err)
	}
	ep := api.Episode{ID: "e1", WorkID: "w1", Index: 1, Title: "第1集", ChapterIndexes: []int{1, 2}, CharCount: 7,
		Stage: api.StageScript, Status: api.EpisodePending, Revision: 1, CreatedAt: now, UpdatedAt: now}
	if err := s.CreateEpisodes(ctx, "w1", []api.Episode{ep}); err != nil {
		t.Fatal(err)
	}
	gotEp, err := s.Episode(ctx, "e1")
	if err != nil || len(gotEp.ChapterIndexes) != 2 || gotEp.ChapterIndexes[1] != 2 || gotEp.Stage != api.StageScript {
		t.Fatalf("episode roundtrip failed: %+v %v", gotEp, err)
	}
	// CAS: saving with the old revision succeeds once, a second stale save conflicts.
	gotEp.Stage = api.StagePrompt
	gotEp.Revision = 2
	if err := s.SaveEpisode(ctx, gotEp, 1); err != nil {
		t.Fatal(err)
	}
	gotEp.Stage = api.StageConfirm
	gotEp.Revision = 3
	if err := s.SaveEpisode(ctx, gotEp, 1); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("stale revision must conflict, got %v", err)
	}
	// A failed ReplaceChapters rolls the whole transaction back.
	bad := []api.Chapter{
		{ID: "x1", WorkID: "w1", Index: 1, Content: "a", CharCount: 1, CreatedAt: now},
		{ID: "x2", WorkID: "w1", Index: 1, Content: "b", CharCount: 1, CreatedAt: now},
	}
	if err := s.ReplaceChapters(ctx, "w1", bad); err == nil {
		t.Fatal("duplicate chapter index must fail")
	}
	after, err := s.Chapters(ctx, "w1")
	if err != nil || len(after) != 2 || after[0].ID != "c1" {
		t.Fatalf("failed replace must roll back, got %+v %v", after, err)
	}
}

func TestSQLite_VersionsStoryboardCutsConfirmations(t *testing.T) {
	ctx := context.Background()
	s, now := newDramaStore(t)
	seedWork(t, s, now)
	if err := s.ReplaceChapters(ctx, "w1", []api.Chapter{
		{ID: "c1", WorkID: "w1", Index: 1, Title: "一", Content: "正文", CharCount: 2, CreatedAt: now},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.InsertCharacter(ctx, api.Character{ID: "ch1", WorkID: "w1", Name: "阿一", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	ch, ok, err := s.CharacterByName(ctx, "w1", "阿一")
	if err != nil || !ok || ch.ID != "ch1" {
		t.Fatalf("character lookup failed: %+v %v %v", ch, ok, err)
	}
	v1, err := s.AppendVersion(ctx, api.Version{WorkID: "w1", SubjectKind: api.VersionCharacter, SubjectID: "ch1", PayloadJSON: `{"description":"a"}`, ContentHash: "h1", CreatedAt: now})
	if err != nil || v1.Version != 1 {
		t.Fatalf("first version must be 1: %+v %v", v1, err)
	}
	v2, err := s.AppendVersion(ctx, api.Version{WorkID: "w1", SubjectKind: api.VersionCharacter, SubjectID: "ch1", PayloadJSON: `{"description":"b"}`, ContentHash: "h2", CreatedAt: now})
	if err != nil || v2.Version != 2 {
		t.Fatalf("second version must be 2: %+v %v", v2, err)
	}
	latest, err := s.LatestVersion(ctx, api.VersionCharacter, "ch1")
	if err != nil || latest.Version != 2 || latest.ContentHash != "h2" {
		t.Fatalf("latest version failed: %+v %v", latest, err)
	}
	versions, err := s.Versions(ctx, api.VersionCharacter, "ch1")
	if err != nil || len(versions) != 2 {
		t.Fatalf("version history failed: %v %v", versions, err)
	}
	if _, err := s.LatestVersion(ctx, api.VersionPrompt, "missing"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing version must be ErrNotFound, got %v", err)
	}

	ep := api.Episode{ID: "e1", WorkID: "w1", Index: 1, Title: "第1集", ChapterIndexes: []int{1}, CharCount: 3,
		Stage: api.StageScript, Status: api.EpisodePending, Revision: 1, CreatedAt: now, UpdatedAt: now}
	if err := s.CreateEpisodes(ctx, "w1", []api.Episode{ep}); err != nil {
		t.Fatal(err)
	}
	paragraphs := []api.Paragraph{{ID: "p1", WorkID: "w1", EpisodeID: "e1", Index: 1, Title: "段", CreatedAt: now}}
	if err := s.ReplaceParagraphs(ctx, "w1", "e1", paragraphs); err != nil {
		t.Fatal(err)
	}
	shots := []api.Shot{
		{ID: "s1", WorkID: "w1", EpisodeID: "e1", ParagraphID: "p1", Index: 1, DurationSeconds: 5, Status: "pending", CreatedAt: now, UpdatedAt: now},
		{ID: "s2", WorkID: "w1", EpisodeID: "e1", ParagraphID: "p1", Index: 2, DurationSeconds: 6, Status: "pending", CreatedAt: now, UpdatedAt: now},
	}
	sb, err := s.SaveStoryboard(ctx, api.Version{WorkID: "w1", EpisodeID: "e1", SubjectKind: api.VersionStoryboard, SubjectID: "e1", PayloadJSON: `{"shots":[]}`, ContentHash: "sb1", CreatedAt: now}, shots)
	if err != nil || sb.Version != 1 {
		t.Fatalf("save storyboard failed: %+v %v", sb, err)
	}
	gotShots, err := s.Shots(ctx, "e1")
	if err != nil || len(gotShots) != 2 || gotShots[1].ID != "s2" {
		t.Fatalf("shots roundtrip failed: %+v %v", gotShots, err)
	}
	sh, err := s.Shot(ctx, "s2")
	if err != nil || sh.Index != 2 {
		t.Fatalf("shot lookup failed: %+v %v", sh, err)
	}

	refs := []api.ReferenceBinding{{ID: "r1", WorkID: "w1", EpisodeID: "e1", ShotID: "s1", Kind: "image", Role: "hero",
		Ordinal: 1, AssetID: "a1", AssetVersion: 1, ResourceID: "res1", CreatedAt: now}}
	if err := s.ReplaceReferenceBindings(ctx, "w1", "e1", "s1", refs); err != nil {
		t.Fatal(err)
	}
	gotRefs, err := s.ReferenceBindings(ctx, "s1")
	if err != nil || len(gotRefs) != 1 || gotRefs[0].AssetVersion != 1 {
		t.Fatalf("reference bindings failed: %+v %v", gotRefs, err)
	}

	clip := api.Cut{ID: "cut1", WorkID: "w1", EpisodeID: "e1", ShotID: "s1", Kind: api.CutClip, AssetID: "a2", AssetVersion: 1,
		ResourceID: "res2", DurationMillis: 5000, State: api.CutCurrent, CreatedAt: now, UpdatedAt: now}
	final := api.Cut{ID: "cut2", WorkID: "w1", EpisodeID: "e1", Kind: api.CutFinal, AssetID: "a3", AssetVersion: 1,
		ResourceID: "res3", DurationMillis: 5000, State: api.CutCurrent, CreatedAt: now, UpdatedAt: now}
	if err := s.UpsertCut(ctx, clip); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertCut(ctx, final); err != nil {
		t.Fatal(err)
	}
	// A shot-scoped invalidation stales that shot's clip and the final cut, not another shot's clip.
	other := clip
	other.ID, other.ShotID = "cut3", "s2"
	if err := s.UpsertCut(ctx, other); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkCutsStale(ctx, "e1", "s1", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	cuts, err := s.Cuts(ctx, "e1")
	if err != nil || len(cuts) != 3 {
		t.Fatalf("cuts must be retained: %+v %v", cuts, err)
	}
	state := map[string]string{}
	for _, c := range cuts {
		state[c.ID] = c.State
	}
	if state["cut1"] != api.CutStale || state["cut2"] != api.CutStale || state["cut3"] != api.CutCurrent {
		t.Fatalf("unexpected cut states: %v", state)
	}

	if err := s.AddConfirmation(ctx, api.Confirmation{ID: "conf1", WorkID: "w1", EpisodeID: "e1", Mode: api.ModeEpisodeConfirm,
		Scope: api.ScopeEpisode, Fingerprint: "fp1", ConfirmedBy: "u1", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	confirms, err := s.Confirmations(ctx, "e1")
	if err != nil || len(confirms) != 1 || confirms[0].Fingerprint != "fp1" {
		t.Fatalf("confirmations failed: %+v %v", confirms, err)
	}
	if err := s.AddConfirmation(ctx, api.Confirmation{ID: "conf2", WorkID: "w1", EpisodeID: "e1", Mode: api.ModeEpisodeConfirm,
		Scope: api.ScopeEpisode, Fingerprint: "fp1", ConfirmedBy: "u1", CreatedAt: now}); err == nil {
		t.Fatal("duplicate confirmation fingerprint must be rejected by the unique index")
	}
}

func TestSQLite_JobClaimBillingReceiptsPackages(t *testing.T) {
	ctx := context.Background()
	s, now := newDramaStore(t)
	seedWork(t, s, now)
	job := api.Job{ID: "j1", WorkID: "w1", EpisodeID: "e1", ShotID: "s1", Kind: api.JobVideo, Priority: 5,
		State: api.JobQueued, DependsOn: []string{"j0"}, InputHash: "ih1", IdempotencyKey: "drama:j1",
		Attempt: 1, CreatedAt: now, UpdatedAt: now}
	if err := s.InsertJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	if _, err := s.JobByIdempotencyKey(ctx, "drama:j1"); err != nil {
		t.Fatalf("idempotency lookup failed: %v", err)
	}
	duplicate := job
	duplicate.ID = "j2"
	if err := s.InsertJob(ctx, duplicate); err == nil {
		t.Fatal("duplicate idempotency key must be rejected")
	}
	claimed, err := s.ClaimJob(ctx, "j1", now)
	if err != nil || !claimed {
		t.Fatalf("first claim must win: %v %v", claimed, err)
	}
	again, err := s.ClaimJob(ctx, "j1", now)
	if err != nil || again {
		t.Fatalf("second claim must lose: %v %v", again, err)
	}
	got, err := s.Job(ctx, "j1")
	if err != nil || got.State != api.JobDispatching {
		t.Fatalf("job state after claim: %+v %v", got, err)
	}
	got.State = api.JobRunning
	got.TaskID = "t1"
	got.PinnedRefs = []api.ReferenceBinding{{ID: "r1", ShotID: "s1", AssetID: "a1", AssetVersion: 2}}
	got.UpdatedAt = now
	if err := s.SaveJob(ctx, got); err != nil {
		t.Fatal(err)
	}
	got2, _ := s.Job(ctx, "j1")
	if got2.State != api.JobRunning || got2.TaskID != "t1" || len(got2.PinnedRefs) != 1 || len(got2.DependsOn) != 1 {
		t.Fatalf("job save roundtrip failed: %+v", got2)
	}
	byWork, _ := s.JobsByWork(ctx, "w1")
	if len(byWork) != 1 {
		t.Fatalf("jobs by work failed: %v", byWork)
	}

	item := api.BillingItem{ID: "bi1", WorkID: "w1", JobID: "j1", Kind: api.JobVideo, TaskID: "t1", OrderID: "o1",
		State: api.BillingSubmitted, AmountMicrocredits: 123, InputHash: "ih1", Attempt: 1, CreatedAt: now, UpdatedAt: now}
	if err := s.InsertBillingItem(ctx, item); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BillingItemByJob(ctx, "j1"); err != nil {
		t.Fatalf("billing item lookup failed: %v", err)
	}
	item.State = api.BillingSettled
	if err := s.SaveBillingItem(ctx, item); err != nil {
		t.Fatal(err)
	}
	gotItem, _ := s.BillingItemByJob(ctx, "j1")
	if gotItem.State != api.BillingSettled || gotItem.AmountMicrocredits != 123 {
		t.Fatalf("billing item save failed: %+v", gotItem)
	}

	r := api.Receipt{ID: "rec1", WorkID: "w1", JobID: "j1", BillingItemID: "bi1", OrderID: "o1", InputHash: "ih1",
		ObservedStatus: "settled", AmountMicrocredits: 123, Applied: true, CreatedAt: now}
	inserted, err := s.InsertReceipt(ctx, r)
	if err != nil || !inserted {
		t.Fatalf("first receipt must insert: %v %v", inserted, err)
	}
	r2 := r
	r2.ID = "rec2"
	inserted, err = s.InsertReceipt(ctx, r2)
	if err != nil || inserted {
		t.Fatalf("duplicate receipt must be ignored: %v %v", inserted, err)
	}
	receipts, err := s.Receipts(ctx, "j1")
	if err != nil || len(receipts) != 1 {
		t.Fatalf("receipts list failed: %v %v", receipts, err)
	}

	pkg := api.Package{ID: "pk1", WorkID: "w1", OwnerUserID: "u1", Direction: api.PackageExport, State: api.PackagePending,
		ManifestJSON: "{}", CreatedAt: now, UpdatedAt: now}
	if err := s.InsertPackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}
	pkg.State = api.PackageSucceeded
	pkg.ZipBytes = 1024
	if err := s.SavePackage(ctx, pkg); err != nil {
		t.Fatal(err)
	}
	gotPkg, err := s.Package(ctx, "pk1")
	if err != nil || gotPkg.State != api.PackageSucceeded || gotPkg.ZipBytes != 1024 {
		t.Fatalf("package roundtrip failed: %+v %v", gotPkg, err)
	}
	art := api.ExportArtifact{ID: "art1", WorkID: "w1", PackageID: "pk1", AssetID: "a1", AssetVersion: 2, ResourceID: "res1", CreatedAt: now}
	if err := s.InsertExportArtifact(ctx, art); err != nil {
		t.Fatal(err)
	}
	arts, err := s.ExportArtifacts(ctx, "pk1")
	if err != nil || len(arts) != 1 || arts[0].ResourceID != "res1" {
		t.Fatalf("export artifacts failed: %v %v", arts, err)
	}
}
