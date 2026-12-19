package http_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
	drama "bashart/backend/modules/drama"
	"bashart/backend/modules/drama/api"
	"bashart/backend/modules/drama/store"

	_ "modernc.org/sqlite"
)

// ---- test doubles: unit tests only, never wired in production ----

type fakeAccess struct{}

func (a *fakeAccess) Authorize(_ context.Context, caller api.Caller, _ string, target api.AuthTarget) error {
	if caller.UserID == "" {
		return api.ErrDenied
	}
	if caller.UserID != target.OwnerUserID {
		return fmt.Errorf("%w: not the owner", api.ErrDenied)
	}
	return nil
}

type fakeFeatures struct{ on bool }

func (f *fakeFeatures) Enabled(context.Context, string) (bool, error) { return f.on, nil }

type fakeProjects struct {
	err     error
	calls   int
	commits int
	aborts  int
}

func (p *fakeProjects) BeginWrite(_ context.Context, _ api.Caller, projectID, _ string, _ string) (api.ProjectWriteLease, error) {
	p.calls++
	if p.err != nil {
		return api.ProjectWriteLease{}, p.err
	}
	return api.ProjectWriteLease{ID: "lease-" + projectID, ProjectID: projectID}, nil
}

func (p *fakeProjects) CommitWrite(context.Context, api.Caller, string) error {
	p.commits++
	return nil
}

func (p *fakeProjects) AbortWrite(context.Context, api.Caller, string) error {
	p.aborts++
	return nil
}

type fakeTasks struct {
	quote     int64
	seq       int
	submits   []api.TaskSubmission
	views     map[string]api.TaskView
	orders    map[string]string
	submitErr error
}

func (t *fakeTasks) Submit(_ context.Context, _ api.Caller, sub api.TaskSubmission) (api.TaskHandle, error) {
	if t.submitErr != nil {
		return api.TaskHandle{}, t.submitErr
	}
	t.submits = append(t.submits, sub)
	t.seq++
	id := fmt.Sprintf("task-%d", t.seq)
	if t.views == nil {
		t.views = map[string]api.TaskView{}
	}
	order := "order-" + id
	t.views[id] = api.TaskView{TaskID: id, OrderID: order, Status: "running", BillingStatus: "running"}
	if t.orders == nil {
		t.orders = map[string]string{}
	}
	t.orders[order] = "running"
	return api.TaskHandle{TaskID: id, OrderID: order, Status: "running"}, nil
}

func (t *fakeTasks) Quote(context.Context, api.Caller, api.TaskSubmission) (int64, error) {
	return t.quote, nil
}

func (t *fakeTasks) Snapshot(_ context.Context, _ api.Caller, taskID string) (api.TaskView, error) {
	v, ok := t.views[taskID]
	if !ok {
		return api.TaskView{}, api.ErrNotFound
	}
	if b, ok := t.orders[v.OrderID]; ok {
		v.BillingStatus = b
	}
	return v, nil
}

type fakeBilling struct{ orders map[string]api.BillingOrder }

func (b *fakeBilling) Order(_ context.Context, orderID string) (api.BillingOrder, error) {
	o, ok := b.orders[orderID]
	if !ok {
		return api.BillingOrder{}, api.ErrNotFound
	}
	return o, nil
}

type fakeWallet struct{ available int64 }

func (w *fakeWallet) Available(context.Context, string) (int64, error) { return w.available, nil }

type fakeAssets struct{ calls int }

func (a *fakeAssets) Pin(_ context.Context, _ string, assetID string, version int) (api.AssetVersion, error) {
	a.calls++
	if strings.HasPrefix(assetID, "missing") {
		return api.AssetVersion{}, api.ErrNotFound
	}
	return api.AssetVersion{AssetID: assetID, Version: version, AssetVersionID: fmt.Sprintf("%s-v%d", assetID, version), ResourceID: "res-" + assetID}, nil
}

type fakeMedia struct{ readable bool }

func (m *fakeMedia) Readable(context.Context, string, string) (api.MediaProbe, error) {
	return api.MediaProbe{Readable: m.readable, Bytes: 100, Reason: "test"}, nil
}

type fakeRenderer struct {
	requests []api.RenderRequest
	result   api.RenderResult
	err      error
}

func (r *fakeRenderer) Render(_ context.Context, req api.RenderRequest) (api.RenderResult, error) {
	r.requests = append(r.requests, req)
	if r.err != nil {
		return api.RenderResult{}, r.err
	}
	if r.result.ResourceID == "" {
		return api.RenderResult{AssetID: "final-asset", AssetVersion: 1, ResourceID: "final-res", DurationMillis: req.TargetDurationMillis}, nil
	}
	return r.result, nil
}

type fakePackager struct {
	exportZip   int64
	exportCover int64
	exportErr   error
	exports     []api.ExportRequest
	imports     []api.ImportRequest
}

func (p *fakePackager) Export(_ context.Context, req api.ExportRequest) (api.ExportResult, error) {
	if p.exportErr != nil {
		return api.ExportResult{}, p.exportErr
	}
	p.exports = append(p.exports, req)
	zip := p.exportZip
	if zip == 0 {
		zip = 1024
	}
	cover := p.exportCover
	if cover == 0 {
		cover = 128
	}
	return api.ExportResult{ZipResourceID: "zip-res", ZipBytes: zip, CoverResourceID: "cover-res", CoverBytes: cover, ManifestJSON: `{"ok":true}`}, nil
}

func (p *fakePackager) Import(_ context.Context, req api.ImportRequest) (api.ImportExecution, error) {
	p.imports = append(p.imports, req)
	return api.ImportExecution{ManifestJSON: `{"imported":true}`}, nil
}

type testEnv struct {
	m        *drama.Module
	store    *store.S
	tasks    *fakeTasks
	billing  *fakeBilling
	wallet   *fakeWallet
	assets   *fakeAssets
	media    *fakeMedia
	renderer *fakeRenderer
	packager *fakePackager
	access   *fakeAccess
	features *fakeFeatures
	projects *fakeProjects
}

func newTestEnv(t *testing.T) *testEnv {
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
	now := time.Date(2026, 12, 17, 2, 30, 0, 0, time.UTC)
	seq := 0
	wrapped, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.New(store.Deps{DB: wrapped, Now: func() time.Time { return now },
		NewID: func() (string, error) { seq++; return fmt.Sprintf("id%d", seq), nil }})
	if err != nil {
		t.Fatal(err)
	}
	env := &testEnv{store: st, tasks: &fakeTasks{quote: 100}, billing: &fakeBilling{orders: map[string]api.BillingOrder{}},
		wallet: &fakeWallet{available: 1000}, assets: &fakeAssets{}, media: &fakeMedia{readable: true},
		renderer: &fakeRenderer{}, packager: &fakePackager{}, access: &fakeAccess{}, features: &fakeFeatures{on: true}, projects: &fakeProjects{}}
	mod, err := drama.New(api.Deps{
		Store: st, Access: env.access, Features: env.features, Projects: env.projects, Tasks: env.tasks,
		Billing: env.billing, Wallet: env.wallet, Assets: env.assets, Media: env.media, Renderer: env.renderer, Packager: env.packager,
		Now:   func() time.Time { now = now.Add(time.Second); return now },
		NewID: func() (string, error) { seq++; return fmt.Sprintf("id%d", seq), nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	env.m = mod
	return env
}

var owner = api.Caller{UserID: "owner-1"}

func (e *testEnv) createDraft(t *testing.T, mode string) api.Work {
	t.Helper()
	ctx := context.Background()
	w, err := e.m.CreateWork(ctx, owner, api.CreateWorkRequest{Title: "短剧", Mode: mode, Concurrency: 2})
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.m.ImportChapters(ctx, owner, api.ImportChaptersRequest{WorkID: w.ID, Revision: w.Revision,
		Chapters: []api.ChapterInput{{Title: "一", Content: "第一章正文"}, {Title: "二", Content: "第二章正文"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.AutoSplitEpisodes(ctx, owner, api.AutoSplitRequest{WorkID: res.Work.ID}); err != nil {
		t.Fatal(err)
	}
	return w
}

func (e *testEnv) episode(t *testing.T, workID string) api.Episode {
	t.Helper()
	eps, err := e.m.ListEpisodes(context.Background(), owner, workID)
	if err != nil || len(eps) == 0 {
		t.Fatalf("list episodes: %v %v", eps, err)
	}
	return eps[0]
}

func TestModule_CatalogOwnershipAndRules(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	w := env.createDraft(t, api.ModeEpisodeConfirm)
	if w.Settings.Concurrency != 2 || w.Status != api.WorkDraft {
		t.Fatalf("unexpected created work: %+v", w)
	}
	if _, err := env.m.GetWork(ctx, api.Caller{UserID: "intruder"}, w.ID); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("foreign caller must be denied, got %v", err)
	}
	if _, err := env.m.ImportChapters(ctx, owner, api.ImportChaptersRequest{WorkID: w.ID, Revision: w.Revision,
		Chapters: []api.ChapterInput{{Content: "x"}}}); err == nil {
		t.Fatal("chapter replacement after episodes exist must be rejected")
	}
	if _, err := env.m.CreateEpisodes(ctx, owner, api.CreateEpisodesRequest{WorkID: w.ID,
		Episodes: []api.EpisodeSelection{{Index: 2, ChapterIndexes: []int{1, 2}}}}); err != nil {
		t.Fatalf("creating a non-overlapping episode must pass: %v", err)
	}
	if _, err := env.m.CreateEpisodes(ctx, owner, api.CreateEpisodesRequest{WorkID: w.ID,
		Episodes: []api.EpisodeSelection{{Index: 3, ChapterIndexes: []int{2, 1}}}}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("unsorted chapter selection must be invalid, got %v", err)
	}

	// Cross-work episodeID use is rejected.
	other, err := env.m.CreateWork(ctx, owner, api.CreateWorkRequest{Title: "另一部"})
	if err != nil {
		t.Fatal(err)
	}
	ep := env.episode(t, w.ID)
	if _, err := env.m.SaveScript(ctx, owner, api.SaveScriptRequest{WorkID: other.ID, EpisodeID: ep.ID, Content: "x"}); !errors.Is(err, api.ErrCrossWork) {
		t.Fatalf("mixed episode id must be rejected with ErrCrossWork, got %v", err)
	}

	// Feature switch disabled fails closed.
	env.features.on = false
	if _, err := env.m.ListWorks(ctx, owner); !errors.Is(err, api.ErrFeatureDisabled) {
		t.Fatalf("disabled feature must fail closed, got %v", err)
	}
	env.features.on = true

	// Project binding calls the write gate.
	env.projects.err = api.ErrDenied
	if _, err := env.m.CreateWork(ctx, owner, api.CreateWorkRequest{Title: "绑定项目", ProjectID: "proj-1"}); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("project gate denial must propagate, got %v", err)
	}
	if env.projects.calls == 0 {
		t.Fatal("project write gate was not called")
	}
	env.projects.err = nil
	bound, err := env.m.CreateWork(ctx, owner, api.CreateWorkRequest{Title: "绑定项目", ProjectID: "proj-1"})
	if err != nil || bound.ProjectID != "proj-1" {
		t.Fatalf("explicit project binding must pass with gate: %+v %v", bound, err)
	}
	if env.projects.commits != 1 {
		t.Fatalf("a successful project-bound create must commit its write lease: %+v", env.projects)
	}
	// A bound work write holds the project lease: denial fails, abort is called,
	// and a successful write commits the lease.
	env.projects.err = api.ErrDenied
	if _, err := env.m.UpdateSettings(ctx, owner, api.UpdateSettingsRequest{WorkID: bound.ID, Revision: bound.Revision, Settings: bound.Settings}); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("a write on a bound work must go through the project lease, got %v", err)
	}
	env.projects.err = nil
	updated, err := env.m.UpdateSettings(ctx, owner, api.UpdateSettingsRequest{WorkID: bound.ID, Revision: bound.Revision,
		Settings: api.WorkSettings{Title: "改名", AspectRatio: "9:16", Language: "zh-CN", Mode: api.ModeAuto, Concurrency: 4, PromptMaxChars: 2000}})
	if err != nil || updated.Settings.Title != "改名" {
		t.Fatalf("bound work update failed: %+v %v", updated, err)
	}
	if env.projects.commits != 2 {
		t.Fatalf("a successful bound write must commit its lease: %+v", env.projects)
	}
}

func TestModule_VersioningConfirmationAndCuts(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	w := env.createDraft(t, api.ModeEpisodeConfirm)
	ep := env.episode(t, w.ID)

	if _, err := env.m.SaveScript(ctx, owner, api.SaveScriptRequest{WorkID: w.ID, EpisodeID: ep.ID, Content: "剧本正文"}); err != nil {
		t.Fatal(err)
	}
	ep, err := env.m.AdvanceEpisode(ctx, owner, api.AdvanceEpisodeRequest{WorkID: w.ID, EpisodeID: ep.ID, ToStage: api.StagePrompt})
	if err != nil || ep.Stage != api.StagePrompt {
		t.Fatalf("advance to prompt failed: %+v %v", ep, err)
	}
	sb, err := env.m.SaveStoryboard(ctx, owner, api.SaveStoryboardRequest{WorkID: w.ID, EpisodeID: ep.ID, Shots: []api.StoryboardShotInput{
		{Index: 1, DurationSeconds: 5, Action: "动作一"}, {Index: 2, DurationSeconds: 0, Action: "bad"},
	}})
	if !errors.Is(err, api.ErrInvalid) || sb.Version != 0 {
		t.Fatalf("invalid shot duration must be rejected before storing a version, got %+v %v", sb, err)
	}
	if _, err := env.m.SaveStoryboard(ctx, owner, api.SaveStoryboardRequest{WorkID: w.ID, EpisodeID: ep.ID, Shots: []api.StoryboardShotInput{
		{Index: 1, DurationSeconds: 5, Action: "动作一"}, {Index: 2, DurationSeconds: 6, Action: "动作二"},
	}}); err != nil {
		t.Fatal(err)
	}
	ec, err := env.m.EpisodeContext(ctx, owner, w.ID, ep.ID)
	if err != nil || len(ec.Shots) != 2 {
		t.Fatalf("episode context shots failed: %+v %v", ec, err)
	}
	shot1 := ec.Shots[0].ID

	short := strings.Repeat("字", 299)
	if _, err := env.m.SavePrompt(ctx, owner, api.SavePromptRequest{WorkID: w.ID, ShotID: shot1, Prompt: short}); !errors.Is(err, api.ErrPromptTooShort) {
		t.Fatalf("short prompt must be rejected, got %v", err)
	}
	header := "[refs:hero]\n"
	good := header + strings.Repeat("字", 300)
	if _, err := env.m.SavePrompt(ctx, owner, api.SavePromptRequest{WorkID: w.ID, ShotID: shot1, Prompt: good, RefHeader: header}); err != nil {
		t.Fatalf("valid prompt must be stored: %v", err)
	}
	long := strings.Repeat("字", 2500)
	if _, err := env.m.SavePrompt(ctx, owner, api.SavePromptRequest{WorkID: w.ID, ShotID: shot1, Prompt: long, CondenseAttempts: 0}); !errors.Is(err, api.ErrCondenseRequired) {
		t.Fatalf("overlong prompt must ask for condense, got %v", err)
	}
	if _, err := env.m.SavePrompt(ctx, owner, api.SavePromptRequest{WorkID: w.ID, ShotID: shot1, Prompt: long, CondenseAttempts: 2}); !errors.Is(err, api.ErrPromptTooLong) {
		t.Fatalf("overlong prompt after two attempts must be rejected, got %v", err)
	}

	ep, _ = env.m.AdvanceEpisode(ctx, owner, api.AdvanceEpisodeRequest{WorkID: w.ID, EpisodeID: ep.ID, ToStage: api.StageConfirm})
	if ep.Stage != api.StageConfirm {
		t.Fatalf("expected confirm stage, got %s", ep.Stage)
	}
	if _, err := env.m.AdvanceEpisode(ctx, owner, api.AdvanceEpisodeRequest{WorkID: w.ID, EpisodeID: ep.ID, ToStage: api.StageVideo}); !errors.Is(err, api.ErrConfirmationRequired) {
		t.Fatalf("video without confirmation must fail, got %v", err)
	}
	conf, ep, err := env.m.ConfirmEpisode(ctx, owner, api.ConfirmRequest{WorkID: w.ID, EpisodeID: ep.ID, Scope: api.ScopeEpisode})
	if err != nil || conf.Fingerprint == "" {
		t.Fatalf("confirm failed: %+v %v", conf, err)
	}
	if _, err := env.m.AdvanceEpisode(ctx, owner, api.AdvanceEpisodeRequest{WorkID: w.ID, EpisodeID: ep.ID, ToStage: api.StageVideo}); err != nil {
		t.Fatalf("confirmed episode must enter video: %v", err)
	}

	// A new prompt rewinds to prompt, keeps the old confirmation, and the old
	// confirmation no longer releases the new prompt.
	if _, err := env.m.SavePrompt(ctx, owner, api.SavePromptRequest{WorkID: w.ID, ShotID: shot1, Prompt: good + "改"}); err != nil {
		t.Fatal(err)
	}
	eps, _ := env.m.ListEpisodes(ctx, owner, w.ID)
	if eps[0].Stage != api.StagePrompt {
		t.Fatalf("prompt change must rewind to prompt stage, got %s", eps[0].Stage)
	}
	if _, err := env.m.AdvanceEpisode(ctx, owner, api.AdvanceEpisodeRequest{WorkID: w.ID, EpisodeID: ep.ID, ToStage: api.StageConfirm}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.m.AdvanceEpisode(ctx, owner, api.AdvanceEpisodeRequest{WorkID: w.ID, EpisodeID: ep.ID, ToStage: api.StageVideo}); !errors.Is(err, api.ErrConfirmationStale) {
		t.Fatalf("old confirmation must not release a new prompt, got %v", err)
	}

	// Confirm again, record a clip, then render and record the final cut.
	if _, _, err := env.m.ConfirmEpisode(ctx, owner, api.ConfirmRequest{WorkID: w.ID, EpisodeID: ep.ID, Scope: api.ScopeEpisode}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.m.AdvanceEpisode(ctx, owner, api.AdvanceEpisodeRequest{WorkID: w.ID, EpisodeID: ep.ID, ToStage: api.StageVideo}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.m.RecordCut(ctx, owner, api.RecordCutRequest{WorkID: w.ID, EpisodeID: ep.ID, ShotID: shot1, Kind: api.CutClip,
		AssetID: "asset-clip", AssetVersion: 1, ResourceID: "res-clip", DurationMillis: 5000}); err != nil {
		t.Fatalf("readable clip must be recorded: %v", err)
	}
	env.media.readable = false
	if _, err := env.m.RecordCut(ctx, owner, api.RecordCutRequest{WorkID: w.ID, EpisodeID: ep.ID, Kind: api.CutFinal,
		AssetID: "asset-final", AssetVersion: 1, ResourceID: "res-final", DurationMillis: 5000}); err == nil {
		t.Fatal("unreadable final cut must not complete the episode")
	}
	env.media.readable = true
	if _, err := env.m.AdvanceEpisode(ctx, owner, api.AdvanceEpisodeRequest{WorkID: w.ID, EpisodeID: ep.ID, ToStage: api.StageRender}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.m.RecordCut(ctx, owner, api.RecordCutRequest{WorkID: w.ID, EpisodeID: ep.ID, Kind: api.CutFinal,
		AssetID: "asset-final", AssetVersion: 1, ResourceID: "res-final", DurationMillis: 5000}); err != nil {
		t.Fatalf("readable final cut must complete: %v", err)
	}
	eps, _ = env.m.ListEpisodes(ctx, owner, w.ID)
	if eps[0].Stage != api.StageDone || eps[0].Status != api.EpisodeDone {
		t.Fatalf("episode must be done after readable final cut, got %+v", eps[0])
	}
	afterFinal, err := env.m.EpisodeContext(ctx, owner, w.ID, ep.ID)
	if err != nil {
		t.Fatal(err)
	}
	clipCurrent, finalCurrent := false, false
	for _, c := range afterFinal.Cuts {
		if c.Kind == api.CutClip && c.State == api.CutCurrent {
			clipCurrent = true
		}
		if c.Kind == api.CutFinal && c.State == api.CutCurrent {
			finalCurrent = true
		}
	}
	if !clipCurrent || !finalCurrent {
		t.Fatalf("recording a final cut must keep clips current and add a current final cut: %+v", afterFinal.Cuts)
	}

	// A later script change preserves the all cuts but marks them stale.
	if _, err := env.m.SaveScript(ctx, owner, api.SaveScriptRequest{WorkID: w.ID, EpisodeID: ep.ID, Content: "新剧本"}); err != nil {
		t.Fatal(err)
	}
	ec, _ = env.m.EpisodeContext(ctx, owner, w.ID, ep.ID)
	if ec.Episode.Stage != api.StageScript || len(ec.Cuts) < 2 {
		t.Fatalf("change must rewind to script and keep cuts: %+v", ec)
	}
	for _, c := range ec.Cuts {
		if c.State != api.CutStale {
			t.Fatalf("old cut must be marked stale, got %+v", c)
		}
	}

	// In-flight shot protection: a dispatching job blocks prompt overwrite.
	job, err := env.m.EnqueueJob(ctx, owner, api.EnqueueJobRequest{WorkID: w.ID, EpisodeID: ep.ID, ShotID: shot1, Kind: api.JobVideo, InputHash: "h"})
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := env.store.ClaimJob(ctx, job.ID, time.Now()); err != nil || !ok {
		t.Fatalf("claim failed: %v %v", ok, err)
	}
	if _, err := env.m.SavePrompt(ctx, owner, api.SavePromptRequest{WorkID: w.ID, ShotID: shot1, Prompt: good + "again"}); !errors.Is(err, api.ErrShotInFlight) {
		t.Fatalf("in-flight shot must not be overwritten, got %v", err)
	}
}

func TestModule_DispatchBillingRetryAndBalance(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	w, err := env.m.CreateWork(ctx, owner, api.CreateWorkRequest{Title: "自动剧", Mode: api.ModeAuto, Concurrency: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.m.ImportChapters(ctx, owner, api.ImportChaptersRequest{WorkID: w.ID, Revision: w.Revision,
		Chapters: []api.ChapterInput{{Content: "正文一"}}}); err != nil {
		t.Fatal(err)
	}
	eps, err := env.m.AutoSplitEpisodes(ctx, owner, api.AutoSplitRequest{WorkID: w.ID})
	if err != nil {
		t.Fatal(err)
	}
	epID := eps[0].ID
	if _, err := env.m.SaveStoryboard(ctx, owner, api.SaveStoryboardRequest{WorkID: w.ID, EpisodeID: epID, Shots: []api.StoryboardShotInput{
		{Index: 1, DurationSeconds: 5, Action: "a"}, {Index: 2, DurationSeconds: 5, Action: "b"}, {Index: 3, DurationSeconds: 5, Action: "c"},
	}}); err != nil {
		t.Fatal(err)
	}
	ec, _ := env.m.EpisodeContext(ctx, owner, w.ID, epID)
	shots := ec.Shots
	if _, err := env.m.BindReferences(ctx, owner, api.BindReferencesRequest{WorkID: w.ID, ShotID: shots[0].ID, References: []api.ReferenceInput{
		{Kind: "image", Role: "hero", AssetID: "a1", AssetVersion: 2},
	}}); err != nil {
		t.Fatalf("bind references failed: %v", err)
	}
	j1, err := env.m.EnqueueJob(ctx, owner, api.EnqueueJobRequest{WorkID: w.ID, EpisodeID: epID, ShotID: shots[0].ID, Kind: api.JobVideo, Priority: 5, InputHash: "in-1", InputJSON: "prompt-1"})
	if err != nil {
		t.Fatal(err)
	}
	j2, _ := env.m.EnqueueJob(ctx, owner, api.EnqueueJobRequest{WorkID: w.ID, EpisodeID: epID, ShotID: shots[1].ID, Kind: api.JobVideo, Priority: 9, InputHash: "in-2", InputJSON: "prompt-2"})
	j3, _ := env.m.EnqueueJob(ctx, owner, api.EnqueueJobRequest{WorkID: w.ID, EpisodeID: epID, ShotID: shots[2].ID, Kind: api.JobVideo, Priority: 1, InputHash: "in-3", InputJSON: "prompt-3"})
	if _, err := env.m.StartWork(ctx, owner, w.ID); err != nil {
		t.Fatal(err)
	}
	res, err := env.m.Dispatch(ctx, owner, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 2 || len(env.tasks.submits) != 2 {
		t.Fatalf("concurrency 2 must dispatch exactly two jobs: %+v / %d", res, len(env.tasks.submits))
	}
	if res.Items[0].JobID != j2.ID {
		t.Fatalf("higher priority job must go first: %+v", res)
	}
	var sub api.TaskSubmission
	foundRef := false
	for _, candidate := range env.tasks.submits {
		if candidate.JobID == j1.ID {
			sub = candidate
			foundRef = true
		}
	}
	if !foundRef || sub.IdempotencyKey == "" || len(sub.References) == 0 {
		t.Fatalf("submission of the referenced shot must carry idempotency key and pinned references: %+v", sub)
	}
	// Re-dispatch does not double-submit the running jobs.
	if _, err := env.m.Dispatch(ctx, owner, w.ID); err != nil {
		t.Fatal(err)
	}
	if len(env.tasks.submits) != 2 {
		t.Fatalf("running jobs must not be submitted twice: %d", len(env.tasks.submits))
	}

	// Result deferred while billing is not settled.
	first := env.tasks.submits[0]
	job1, _ := env.store.Job(ctx, first.JobID)
	// A request-supplied status, order id or amount is ignored: the running
	// task snapshot and its own billing order are the only authorities.
	forged, err := env.m.ApplyJobResult(ctx, owner, api.JobResultRequest{WorkID: w.ID, JobID: job1.ID, InputHash: job1.InputHash,
		TaskStatus: "succeeded", BillingStatus: "settled", OrderID: "forged-order", AmountMicrocredits: 999999})
	if err != nil || forged.Applied || forged.Deferred {
		t.Fatalf("forged request observation must not be trusted: %+v %v", forged, err)
	}
	env.tasks.views[job1.TaskID] = api.TaskView{TaskID: job1.TaskID, OrderID: env.tasks.views[job1.TaskID].OrderID, Status: "succeeded", BillingStatus: "running"}
	out, err := env.m.ApplyJobResult(ctx, owner, api.JobResultRequest{WorkID: w.ID, JobID: job1.ID, InputHash: job1.InputHash})
	if err != nil || !out.Deferred || out.Applied {
		t.Fatalf("unsettled result must defer: %+v %v", out, err)
	}
	// Settle billing: the same result now completes once.
	orderID := env.tasks.views[job1.TaskID].OrderID
	env.billing.orders[orderID] = api.BillingOrder{OrderID: orderID, Status: "settled", AmountMicrocredits: 100, ActualMicrocredits: 100}
	out, err = env.m.ApplyJobResult(ctx, owner, api.JobResultRequest{WorkID: w.ID, JobID: job1.ID, InputHash: job1.InputHash})
	if err != nil || !out.Applied || out.Job.State != api.JobSucceeded {
		t.Fatalf("settled result must apply once: %+v %v", out, err)
	}
	out2, err := env.m.ApplyJobResult(ctx, owner, api.JobResultRequest{WorkID: w.ID, JobID: job1.ID, InputHash: job1.InputHash})
	if err != nil || out2.Applied {
		t.Fatalf("duplicate result must not apply twice: %+v %v", out2, err)
	}
	receipts, _ := env.store.Receipts(ctx, job1.ID)
	if len(receipts) != 1 {
		t.Fatalf("exactly one applied receipt expected, got %d", len(receipts))
	}
	item, _ := env.store.BillingItemByJob(ctx, job1.ID)
	if item.State != api.BillingSettled || item.AmountMicrocredits != 100 {
		t.Fatalf("billing item must observe settled amount: %+v", item)
	}

	// A third job was waiting for a slot; one is free now.
	res, err = env.m.Dispatch(ctx, owner, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].JobID != j3.ID {
		t.Fatalf("waiting job must dispatch once a slot frees: %+v", res)
	}

	// Stale receipt for an old input never overwrites the changed input.
	otherJob := env.tasks.submits[0]
	_ = j1
	stale, err := env.m.ApplyJobResult(ctx, owner, api.JobResultRequest{WorkID: w.ID, JobID: otherJob.JobID, InputHash: "old-input", TaskStatus: "succeeded", BillingStatus: "settled"})
	if err != nil || !stale.StaleReceipt || stale.Applied {
		t.Fatalf("stale input receipt must be recorded without applying: %+v %v", stale, err)
	}

	// Free the two running slots by settling the remaining jobs, so the next
	// dispatch has a candidate and hits the balance check instead of a full
	// concurrency slot.
	for _, id := range []string{j1.ID, j3.ID} {
		jb, err := env.store.Job(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		v := env.tasks.views[jb.TaskID]
		v.Status = "succeeded"
		env.tasks.views[jb.TaskID] = v
		env.billing.orders[v.OrderID] = api.BillingOrder{OrderID: v.OrderID, Status: "settled", AmountMicrocredits: 100, ActualMicrocredits: 100}
		out, err := env.m.ApplyJobResult(ctx, owner, api.JobResultRequest{WorkID: w.ID, JobID: jb.ID, InputHash: jb.InputHash})
		if err != nil || !out.Applied || out.Job.State != api.JobSucceeded {
			t.Fatalf("settling %s failed: %+v %v", id, out, err)
		}
	}

	// Insufficient balance pauses the work before any further submission.
	before := len(env.tasks.submits)
	env.wallet.available = 1
	_, err = env.m.EnqueueJob(ctx, owner, api.EnqueueJobRequest{WorkID: w.ID, EpisodeID: epID, ShotID: shots[1].ID, Kind: api.JobImage, InputHash: "in-4"})
	if err != nil {
		t.Fatal(err)
	}
	paused, err := env.m.Dispatch(ctx, owner, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(env.tasks.submits) != before {
		t.Fatal("no submission may happen when the quote exceeds available balance")
	}
	if len(paused.Items) == 0 || !paused.Items[len(paused.Items)-1].Paused {
		t.Fatalf("dispatch must report the pause: %+v", paused)
	}
	cur, _ := env.store.Work(ctx, w.ID)
	if cur.Status != api.WorkPaused {
		t.Fatalf("work must be paused on insufficient balance, got %s", cur.Status)
	}
	// Resume then pause explicitly.
	if _, err := env.m.ResumeWork(ctx, owner, w.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.m.PauseWork(ctx, owner, w.ID); err != nil {
		t.Fatal(err)
	}
}

func TestModule_RetryShotOnlyAndExportImport(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	w := env.createDraft(t, api.ModeAuto)
	ep := env.episode(t, w.ID)
	if _, err := env.m.SaveStoryboard(ctx, owner, api.SaveStoryboardRequest{WorkID: w.ID, EpisodeID: ep.ID, Shots: []api.StoryboardShotInput{
		{Index: 1, DurationSeconds: 5, Action: "a"}, {Index: 2, DurationSeconds: 5, Action: "b"},
	}}); err != nil {
		t.Fatal(err)
	}
	ec, _ := env.m.EpisodeContext(ctx, owner, w.ID, ep.ID)
	shotA, shotB := ec.Shots[0].ID, ec.Shots[1].ID
	jobA, _ := env.m.EnqueueJob(ctx, owner, api.EnqueueJobRequest{WorkID: w.ID, EpisodeID: ep.ID, ShotID: shotA, Kind: api.JobVideo, InputHash: "a"})
	jobB, _ := env.m.EnqueueJob(ctx, owner, api.EnqueueJobRequest{WorkID: w.ID, EpisodeID: ep.ID, ShotID: shotB, Kind: api.JobVideo, InputHash: "b"})
	// Mark both failed directly through the store (unit setup only).
	fail := func(id string) {
		j, err := env.store.Job(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		j.State = api.JobFailed
		if err := env.store.SaveJob(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	fail(jobA.ID)
	fail(jobB.ID)
	retried, err := env.m.RetryShot(ctx, owner, w.ID, shotA)
	if err != nil {
		t.Fatal(err)
	}
	if retried.Attempt != 2 || retried.ShotID != shotA || retried.State != api.JobQueued {
		t.Fatalf("unexpected retry job: %+v", retried)
	}
	all, _ := env.store.JobsByWork(ctx, w.ID)
	if len(all) != 3 {
		t.Fatalf("retry must add exactly one job for the shot, got %d jobs", len(all))
	}
	// Export: real packager returns sizes within limits.
	pkg, err := env.m.StartExport(ctx, owner, api.PackageManifest{WorkID: w.ID, Title: "导出", ZipBytes: 0})
	if err != nil || pkg.State != api.PackageSucceeded || pkg.ZipBytes != 1024 {
		t.Fatalf("export failed: %+v %v", pkg, err)
	}
	if len(env.packager.exports) != 1 {
		t.Fatal("export executor was not called")
	}
	env.packager.exportZip = api.MaxExportZipBytes + 1
	if _, err := env.m.StartExport(ctx, owner, api.PackageManifest{WorkID: w.ID}); !errors.Is(err, api.ErrLimitExceeded) {
		t.Fatalf("oversize archive must be rejected, got %v", err)
	}
	// Import allocates a fresh work owned by the caller.
	impPkg, impWork, err := env.m.ImportWork(ctx, owner, api.PackageManifest{Title: "导入剧", SourceResourceID: "zip-1"})
	if err != nil || impWork.OwnerUserID != owner.UserID || impWork.ID == w.ID || impPkg.State != api.PackageSucceeded {
		t.Fatalf("import failed: %+v %+v %v", impPkg, impWork, err)
	}
	if _, _, err := env.m.ImportWork(ctx, api.Caller{}, api.PackageManifest{Title: "x"}); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("import without a trusted caller must be denied, got %v", err)
	}
	// A manifest naming another owner's existing work must not be able to overwrite it.
	now := time.Now().UTC()
	if err := env.store.CreateWork(ctx, api.Work{ID: "foreign-work", OwnerUserID: "someone-else",
		Settings: api.WorkSettings{Title: "别家作品", AspectRatio: "9:16", Language: "zh-CN", Mode: api.ModeAuto, Concurrency: 4, PromptMaxChars: 2000},
		Status:   api.WorkDraft, Phase: "bible", Revision: 1, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := env.m.ImportWork(ctx, owner, api.PackageManifest{Title: "越权导入", WorkID: "foreign-work"}); !errors.Is(err, api.ErrImportConflict) {
		t.Fatalf("import targeting another owner's work must be ErrImportConflict, got %v", err)
	}
}

func TestModule_ReconcileMaterializesCutsAndComposesEpisode(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	w, err := env.m.CreateWork(ctx, owner, api.CreateWorkRequest{Title: "对账剧", Mode: api.ModeAuto, Concurrency: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.m.ImportChapters(ctx, owner, api.ImportChaptersRequest{WorkID: w.ID, Revision: w.Revision,
		Chapters: []api.ChapterInput{{Title: "一", Content: "正文"}}}); err != nil {
		t.Fatal(err)
	}
	eps, err := env.m.AutoSplitEpisodes(ctx, owner, api.AutoSplitRequest{WorkID: w.ID})
	if err != nil || len(eps) != 1 {
		t.Fatalf("auto split: %v %v", eps, err)
	}
	epID := eps[0].ID
	if _, err := env.m.SaveStoryboard(ctx, owner, api.SaveStoryboardRequest{WorkID: w.ID, EpisodeID: epID, Shots: []api.StoryboardShotInput{
		{Index: 1, DurationSeconds: 5, Action: "a"}, {Index: 2, DurationSeconds: 6, Action: "b"},
	}}); err != nil {
		t.Fatal(err)
	}
	for _, to := range []string{api.StagePrompt, api.StageConfirm, api.StageVideo} {
		if _, err := env.m.AdvanceEpisode(ctx, owner, api.AdvanceEpisodeRequest{WorkID: w.ID, EpisodeID: epID, ToStage: to}); err != nil {
			t.Fatalf("advance to %s: %v", to, err)
		}
	}
	ec, err := env.m.EpisodeContext(ctx, owner, w.ID, epID)
	if err != nil || len(ec.Shots) != 2 {
		t.Fatalf("episode context: %v %v", ec, err)
	}
	if _, err := env.m.ComposeEpisode(ctx, owner, w.ID, epID); !errors.Is(err, api.ErrInvalidTransition) {
		t.Fatalf("composition before the render stage must be refused, got %v", err)
	}
	shots := ec.Shots
	j1, err := env.m.EnqueueJob(ctx, owner, api.EnqueueJobRequest{WorkID: w.ID, EpisodeID: epID, ShotID: shots[0].ID, Kind: api.JobVideo, InputHash: "h1"})
	if err != nil {
		t.Fatal(err)
	}
	j2, err := env.m.EnqueueJob(ctx, owner, api.EnqueueJobRequest{WorkID: w.ID, EpisodeID: epID, ShotID: shots[1].ID, Kind: api.JobVideo, InputHash: "h2"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.m.StartWork(ctx, owner, w.ID); err != nil {
		t.Fatal(err)
	}
	dispatched, err := env.m.Dispatch(ctx, owner, w.ID)
	if err != nil || len(dispatched.Items) != 2 {
		t.Fatalf("dispatch: %+v %v", dispatched, err)
	}
	settle := func(jobID string) api.JobResultOutcome {
		j, err := env.store.Job(ctx, jobID)
		if err != nil {
			t.Fatal(err)
		}
		v := env.tasks.views[j.TaskID]
		v.Status = "succeeded"
		v.Resources = []api.TaskResource{{
			ID: "res-" + j.ShotID, Kind: "video", ResourceID: "res-" + j.ShotID,
			AssetID: "asset-" + j.ShotID, AssetVersion: 1,
		}}
		env.tasks.views[j.TaskID] = v
		env.billing.orders[v.OrderID] = api.BillingOrder{OrderID: v.OrderID, Status: "settled", AmountMicrocredits: 100, ActualMicrocredits: 100}
		out, err := env.m.ApplyJobResult(ctx, owner, api.JobResultRequest{WorkID: w.ID, JobID: j.ID, InputHash: j.InputHash})
		if err != nil {
			t.Fatalf("apply %s: %v", jobID, err)
		}
		return out
	}

	// A produced resource that is not readable yet defers the result: the job
	// stays running and no cut is recorded.
	env.media.readable = false
	blocked := settle(j1.ID)
	if !blocked.Deferred || blocked.Applied || len(blocked.Cuts) != 0 || blocked.Job.State != api.JobRunning {
		t.Fatalf("unreadable output must defer the result: %+v", blocked)
	}
	env.media.readable = true

	// First readable video output becomes a current clip cut; the episode stays
	// at video because the second shot has no current clip yet.
	out1 := settle(j1.ID)
	if !out1.Applied || out1.Job.State != api.JobSucceeded || len(out1.Cuts) != 1 || out1.Cuts[0].Kind != api.CutClip {
		t.Fatalf("first reconciliation must materialize one clip: %+v", out1)
	}
	epsNow, _ := env.m.ListEpisodes(ctx, owner, w.ID)
	if epsNow[0].Stage != api.StageVideo {
		t.Fatalf("episode must stay at video while a shot has no clip, got %s", epsNow[0].Stage)
	}

	// Second output completes the shot coverage and advances the episode to render.
	out2 := settle(j2.ID)
	if !out2.Applied || len(out2.Cuts) != 1 || out2.Cuts[0].Kind != api.CutClip {
		t.Fatalf("second reconciliation must materialize the second clip: %+v", out2)
	}
	epsNow, _ = env.m.ListEpisodes(ctx, owner, w.ID)
	if epsNow[0].Stage != api.StageRender {
		t.Fatalf("all current clips must advance the episode to render, got %s", epsNow[0].Stage)
	}

	// Compose the final cut through the injected renderer.
	finalCut, err := env.m.ComposeEpisode(ctx, owner, w.ID, epID)
	if err != nil || finalCut.Kind != api.CutFinal || finalCut.State != api.CutCurrent {
		t.Fatalf("compose episode: %+v %v", finalCut, err)
	}
	if len(env.renderer.requests) != 1 {
		t.Fatalf("renderer must be called once, got %d", len(env.renderer.requests))
	}
	rreq := env.renderer.requests[0]
	if len(rreq.Clips) != 2 || rreq.Clips[0].Index != 1 || rreq.Clips[1].Index != 2 || rreq.TargetDurationMillis != 11000 {
		t.Fatalf("renderer must receive the current clips in storyboard order: %+v", rreq)
	}
	epsNow, _ = env.m.ListEpisodes(ctx, owner, w.ID)
	if epsNow[0].Stage != api.StageDone || epsNow[0].Status != api.EpisodeDone {
		t.Fatalf("composed final cut must complete the episode: %+v", epsNow[0])
	}
	ecAfter, _ := env.m.EpisodeContext(ctx, owner, w.ID, epID)
	clips, finals := 0, 0
	for _, c := range ecAfter.Cuts {
		if c.Kind == api.CutClip && c.State == api.CutCurrent {
			clips++
		}
		if c.Kind == api.CutFinal && c.State == api.CutCurrent {
			finals++
		}
	}
	if clips != 2 || finals != 1 {
		t.Fatalf("expected 2 current clips and 1 current final, got clips=%d finals=%d", clips, finals)
	}
	detail, err := env.m.GetWork(ctx, owner, w.ID)
	if err != nil || detail.Work.Status != api.WorkCompleted || detail.Work.Phase != "done" {
		t.Fatalf("finishing every episode must complete a running work: %+v %v", detail.Work, err)
	}
	adv, err := env.m.AdvanceWork(ctx, owner, w.ID)
	if err != nil || len(adv.Outcomes) != 0 || len(adv.Dispatch.Items) != 0 {
		t.Fatalf("advance after completion must be a quiet no-op: %+v %v", adv, err)
	}
	// Editing a completed work reopens it so the changed episode can be produced again.
	if _, err := env.m.SaveScript(ctx, owner, api.SaveScriptRequest{WorkID: w.ID, EpisodeID: epID, Content: "重制剧本"}); err != nil {
		t.Fatalf("editing a completed work must reopen it: %v", err)
	}
	reopened, err := env.m.GetWork(ctx, owner, w.ID)
	if err != nil || reopened.Work.Status != api.WorkRunning {
		t.Fatalf("completed work must be running again after edit: %+v %v", reopened.Work, err)
	}
	epsReopened, _ := env.m.ListEpisodes(ctx, owner, w.ID)
	if epsReopened[0].Stage != api.StageScript {
		t.Fatalf("edited episode must rewind to script: %s", epsReopened[0].Stage)
	}
}

func TestModule_SampleConfirmModeGatesLaterEpisodes(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	w, err := env.m.CreateWork(ctx, owner, api.CreateWorkRequest{Title: "样片剧", Mode: api.ModeSampleConfirm, Concurrency: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.m.ImportChapters(ctx, owner, api.ImportChaptersRequest{WorkID: w.ID, Revision: w.Revision,
		Chapters: []api.ChapterInput{{Title: "一", Content: "第一章"}, {Title: "二", Content: "第二章"}}}); err != nil {
		t.Fatal(err)
	}
	eps, err := env.m.AutoSplitEpisodes(ctx, owner, api.AutoSplitRequest{WorkID: w.ID, PerEpisode: 1})
	if err != nil || len(eps) != 2 {
		t.Fatalf("per-episode split must create two episodes: %v %v", eps, err)
	}
	shotIDs := make([]string, 2)
	for i := range eps {
		if _, err := env.m.SaveStoryboard(ctx, owner, api.SaveStoryboardRequest{WorkID: w.ID, EpisodeID: eps[i].ID,
			Shots: []api.StoryboardShotInput{{Index: 1, DurationSeconds: 5, Action: "a"}}}); err != nil {
			t.Fatal(err)
		}
		if _, err := env.m.SaveScript(ctx, owner, api.SaveScriptRequest{WorkID: w.ID, EpisodeID: eps[i].ID, Content: "剧本正文"}); err != nil {
			t.Fatal(err)
		}
		for _, to := range []string{api.StagePrompt, api.StageConfirm} {
			if _, err := env.m.AdvanceEpisode(ctx, owner, api.AdvanceEpisodeRequest{WorkID: w.ID, EpisodeID: eps[i].ID, ToStage: to}); err != nil {
				t.Fatalf("episode %d advance to %s: %v", i+1, to, err)
			}
		}
		ec, err := env.m.EpisodeContext(ctx, owner, w.ID, eps[i].ID)
		if err != nil || len(ec.Shots) != 1 {
			t.Fatalf("episode context: %v %v", ec, err)
		}
		shotIDs[i] = ec.Shots[0].ID
	}
	// First episode in sample mode requires the sample scope; the wrong scope is refused.
	if _, _, err := env.m.ConfirmEpisode(ctx, owner, api.ConfirmRequest{WorkID: w.ID, EpisodeID: eps[0].ID, Scope: api.ScopeEpisode}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("sample mode must require the sample scope for episode 1, got %v", err)
	}
	for i := range eps {
		if _, err := env.m.EnqueueJob(ctx, owner, api.EnqueueJobRequest{WorkID: w.ID, EpisodeID: eps[i].ID, ShotID: shotIDs[i],
			Kind: api.JobVideo, InputHash: fmt.Sprintf("sample-h%d", i+1)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := env.m.StartWork(ctx, owner, w.ID); err != nil {
		t.Fatal(err)
	}
	// Without the sample confirmation neither episode dispatches a video job.
	res, err := env.m.Dispatch(ctx, owner, w.ID)
	if err != nil || len(res.Items) != 0 || len(env.tasks.submits) != 0 {
		t.Fatalf("unconfirmed sample must block all video dispatch: %+v %v submits=%d", res, err, len(env.tasks.submits))
	}
	if _, _, err := env.m.ConfirmEpisode(ctx, owner, api.ConfirmRequest{WorkID: w.ID, EpisodeID: eps[0].ID, Scope: api.ScopeSample}); err != nil {
		t.Fatalf("sample confirmation failed: %v", err)
	}
	for i := range eps {
		if _, err := env.m.AdvanceEpisode(ctx, owner, api.AdvanceEpisodeRequest{WorkID: w.ID, EpisodeID: eps[i].ID, ToStage: api.StageVideo}); err != nil {
			t.Fatalf("episode %d advance to video: %v", i+1, err)
		}
	}
	// Changing the sample prompt before dispatch makes the sample stale and
	// blocks both episodes' queued video jobs.
	if _, err := env.m.SavePrompt(ctx, owner, api.SavePromptRequest{WorkID: w.ID, ShotID: shotIDs[0], Prompt: strings.Repeat("字", 300)}); err != nil {
		t.Fatalf("changing the sample prompt failed: %v", err)
	}
	staleRes, err := env.m.Dispatch(ctx, owner, w.ID)
	if err != nil || len(staleRes.Items) != 0 || len(env.tasks.submits) != 0 {
		t.Fatalf("a stale sample must block video dispatch: %+v %v submits=%d", staleRes, err, len(env.tasks.submits))
	}
	// The changed sample prompt must be confirmed again: the old sample
	// confirmation cannot release the new prompt.
	if _, err := env.m.AdvanceEpisode(ctx, owner, api.AdvanceEpisodeRequest{WorkID: w.ID, EpisodeID: eps[0].ID, ToStage: api.StageConfirm}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.m.AdvanceEpisode(ctx, owner, api.AdvanceEpisodeRequest{WorkID: w.ID, EpisodeID: eps[0].ID, ToStage: api.StageVideo}); !errors.Is(err, api.ErrConfirmationStale) {
		t.Fatalf("old sample confirmation must not release the changed prompt, got %v", err)
	}
	if _, _, err := env.m.ConfirmEpisode(ctx, owner, api.ConfirmRequest{WorkID: w.ID, EpisodeID: eps[0].ID, Scope: api.ScopeSample}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.m.AdvanceEpisode(ctx, owner, api.AdvanceEpisodeRequest{WorkID: w.ID, EpisodeID: eps[0].ID, ToStage: api.StageVideo}); err != nil {
		t.Fatalf("re-confirmed sample must enter video: %v", err)
	}
	res, err = env.m.Dispatch(ctx, owner, w.ID)
	if err != nil || len(res.Items) != 2 || len(env.tasks.submits) != 2 {
		t.Fatalf("a re-confirmed sample must release both video jobs: %+v %v submits=%d", res, err, len(env.tasks.submits))
	}
}
