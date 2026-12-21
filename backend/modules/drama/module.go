package drama

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/modules/drama/api"
	"bashart/backend/modules/drama/catalog"
	"bashart/backend/modules/drama/progress"
	"bashart/backend/modules/drama/prompt"
	"bashart/backend/modules/drama/versions"
)

// dramaModule is the Drama aggregate. Its state is the frozen dependency set
// only; every mutable fact lives in api.Store or an injected capability port.
type dramaModule struct {
	store    api.Store
	access   api.Access
	features api.FeatureGate
	projects api.ProjectWriteGate
	tasks    api.Tasks
	billing  api.BillingReader
	wallet   api.WalletReader
	assets   api.AssetCatalog
	media    api.MediaReader
	renderer api.Renderer
	packager api.Packager
	now      func() time.Time
	newID    func() (string, error)
}

// New is the only constructor of modules/drama.
func New(deps api.Deps) (*dramaModule, error) {
	if deps.Store == nil || deps.Access == nil || deps.Features == nil || deps.Projects == nil ||
		deps.Tasks == nil || deps.Billing == nil || deps.Wallet == nil || deps.Assets == nil ||
		deps.Media == nil || deps.Packager == nil {
		return nil, fmt.Errorf("%w: drama Store, Access, Features, Projects, Tasks, Billing, Wallet, Assets, Media and Packager are required", api.ErrInvalid)
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, fmt.Errorf("%w: drama Now and NewID are required", api.ErrInvalid)
	}
	return &dramaModule{
		store: deps.Store, access: deps.Access, features: deps.Features, projects: deps.Projects,
		tasks: deps.Tasks, billing: deps.Billing, wallet: deps.Wallet, assets: deps.Assets,
		media: deps.Media, renderer: deps.Renderer, packager: deps.Packager, now: deps.Now, newID: deps.NewID,
	}, nil
}

// ResourceReferenced answers the composition root's delete-arbitration check:
// whether any durable Drama row (reference binding, cut, job pin, export
// artifact or package manifest) still names a stored resource. It is not a
// caller-authorized read and returns no content; the assets deletion arbiter
// has already verified ownership and only asks whether physical deletion is
// safe. A store error is returned as-is so the arbiter fails closed.
func (m *dramaModule) ResourceReferenced(ctx context.Context, resourceID string) (bool, error) {
	return m.store.ResourceReferenced(ctx, resourceID)
}

var _ api.ResourceReferenceCheck = (*dramaModule)(nil)

func isNotFound(err error) bool { return errors.Is(err, api.ErrNotFound) }

func (m *dramaModule) requireFeature(ctx context.Context) error {
	enabled, err := m.features.Enabled(ctx, api.FeatureDramaEnabled)
	if err != nil {
		return fmt.Errorf("%w: feature switch %s: %w", api.ErrUnavailable, api.FeatureDramaEnabled, err)
	}
	if !enabled {
		return fmt.Errorf("%w: %s", api.ErrFeatureDisabled, api.FeatureDramaEnabled)
	}
	return nil
}

func (m *dramaModule) requireCaller(caller api.Caller) error {
	if strings.TrimSpace(caller.UserID) == "" {
		return fmt.Errorf("%w: a trusted caller is required", api.ErrDenied)
	}
	return nil
}

// loadWork is the single authorization entry: feature switch, trusted caller,
// resolved work target and (only when explicitly bound) the project write gate.
func (m *dramaModule) loadWork(ctx context.Context, caller api.Caller, workID, action, episodeID string, write bool) (api.Work, error) {
	if err := m.requireFeature(ctx); err != nil {
		return api.Work{}, err
	}
	if err := m.requireCaller(caller); err != nil {
		return api.Work{}, err
	}
	if strings.TrimSpace(workID) == "" {
		return api.Work{}, fmt.Errorf("%w: work id is required", api.ErrInvalid)
	}
	w, err := m.store.Work(ctx, workID)
	if err != nil {
		return api.Work{}, err
	}
	if err := m.access.Authorize(ctx, caller, action, api.AuthTarget{
		WorkID: w.ID, OwnerUserID: w.OwnerUserID, ProjectID: w.ProjectID, EpisodeID: episodeID,
	}); err != nil {
		if errors.Is(err, api.ErrDenied) || errors.Is(err, api.ErrNotFound) || errors.Is(err, api.ErrUnavailable) {
			return api.Work{}, err
		}
		return api.Work{}, fmt.Errorf("%w: access: %w", api.ErrDenied, err)
	}
	_ = write // the project write lease is acquired by beginWorkWrite around the mutation
	return w, nil
}

// beginWorkWrite acquires the Project write lease for an explicitly bound work.
// The returned finish must be called with the operation's error: it aborts the
// lease on failure and commits it on success. An independent work returns a
// pass-through finish and never calls the project port.
func (m *dramaModule) beginWorkWrite(ctx context.Context, caller api.Caller, w api.Work, action string) (func(error) error, error) {
	if w.ProjectID == "" {
		return func(err error) error { return err }, nil
	}
	lease, err := m.projects.BeginWrite(ctx, caller, w.ProjectID, w.ID, action)
	if err != nil {
		if errors.Is(err, api.ErrDenied) || errors.Is(err, api.ErrConflict) || errors.Is(err, api.ErrNotFound) || errors.Is(err, api.ErrUnavailable) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: project write gate: %w", api.ErrDenied, err)
	}
	done := false
	return func(opErr error) error {
		if done {
			return opErr
		}
		done = true
		if opErr != nil {
			_ = m.projects.AbortWrite(ctx, caller, lease.ID)
			return opErr
		}
		if cerr := m.projects.CommitWrite(ctx, caller, lease.ID); cerr != nil {
			return fmt.Errorf("%w: project write gate commit: %w", api.ErrDenied, cerr)
		}
		return nil
	}, nil
}

func (m *dramaModule) episodeOf(ctx context.Context, w api.Work, episodeID string) (api.Episode, error) {
	if strings.TrimSpace(episodeID) == "" {
		return api.Episode{}, fmt.Errorf("%w: episode id is required", api.ErrInvalid)
	}
	ep, err := m.store.Episode(ctx, episodeID)
	if err != nil {
		return api.Episode{}, err
	}
	if ep.WorkID != w.ID {
		return api.Episode{}, fmt.Errorf("%w: episode %s is not part of work %s", api.ErrCrossWork, episodeID, w.ID)
	}
	return ep, nil
}

// shotOf loads a shot through its episode to prove the work -> episode -> shot
// chain; a shot from another work or episode is rejected.
func (m *dramaModule) shotOf(ctx context.Context, w api.Work, episodeID, shotID string) (api.Shot, api.Episode, error) {
	ep, err := m.episodeOf(ctx, w, episodeID)
	if err != nil {
		return api.Shot{}, api.Episode{}, err
	}
	sh, err := m.store.Shot(ctx, shotID)
	if err != nil {
		return api.Shot{}, api.Episode{}, err
	}
	if sh.WorkID != w.ID || sh.EpisodeID != ep.ID {
		return api.Shot{}, api.Episode{}, fmt.Errorf("%w: shot %s is not part of episode %s", api.ErrCrossWork, shotID, episodeID)
	}
	return sh, ep, nil
}

// ---- D01/D02: work, settings, chapters, episodes ----

// CreateWork creates a draft work. A non-empty ProjectID is an explicit
// binding and requires the Project write gate before the row is written.
func (m *dramaModule) CreateWork(ctx context.Context, caller api.Caller, req api.CreateWorkRequest) (api.Work, error) {
	if err := m.requireFeature(ctx); err != nil {
		return api.Work{}, err
	}
	if err := m.requireCaller(caller); err != nil {
		return api.Work{}, err
	}
	settings, err := catalog.ValidateSettings(api.WorkSettings{
		Title: req.Title, AspectRatio: req.AspectRatio, Language: req.Language, Mode: req.Mode,
		Concurrency: req.Concurrency, PromptMaxChars: req.PromptMaxChars,
	})
	if err != nil {
		return api.Work{}, err
	}
	id, err := m.newID()
	if err != nil {
		return api.Work{}, err
	}
	now := m.now().UTC()
	w := api.Work{
		ID: id, OwnerUserID: caller.UserID, ProjectID: req.ProjectID, Settings: settings,
		Status: api.WorkDraft, Phase: "bible", Revision: 1, CreatedAt: now, UpdatedAt: now,
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionWrite)
	if err != nil {
		return api.Work{}, err
	}
	if err := m.store.CreateWork(ctx, w); err != nil {
		_ = finishWrite(err)
		return api.Work{}, err
	}
	if err := finishWrite(nil); err != nil {
		return api.Work{}, err
	}
	return w, nil
}

// BindProject explicitly binds or unbinds a work to a project. Binding always
// asks the Project write gate; an empty projectID unbinds.
func (m *dramaModule) BindProject(ctx context.Context, caller api.Caller, workID, projectID string) (api.Work, error) {
	w, err := m.loadWork(ctx, caller, workID, api.ActionWrite, "", false)
	if err != nil {
		return api.Work{}, err
	}
	if w.ProjectID == projectID {
		return w, nil
	}
	guardWork := w
	guardWork.ProjectID = projectID
	finishWrite, err := m.beginWorkWrite(ctx, caller, guardWork, api.ActionWrite)
	if err != nil {
		return api.Work{}, err
	}
	expected := w.Revision
	w.ProjectID = projectID
	w.Revision++
	w.UpdatedAt = m.now().UTC()
	if err := m.store.SaveWork(ctx, w, expected); err != nil {
		_ = finishWrite(err)
		return api.Work{}, err
	}
	if err := finishWrite(nil); err != nil {
		return api.Work{}, err
	}
	return w, nil
}

// UpdateSettings changes the work settings under a revision CAS.
func (m *dramaModule) UpdateSettings(ctx context.Context, caller api.Caller, req api.UpdateSettingsRequest) (out api.Work, err error) {
	w, err := m.loadWork(ctx, caller, req.WorkID, api.ActionWrite, "", true)
	if err != nil {
		return api.Work{}, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionWrite)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	if req.Revision != w.Revision {
		return api.Work{}, fmt.Errorf("%w: expected revision %d, current %d", api.ErrConflict, req.Revision, w.Revision)
	}
	settings, err := catalog.ValidateSettings(req.Settings)
	if err != nil {
		return api.Work{}, err
	}
	expected := w.Revision
	w.Settings = settings
	w.Revision++
	w.UpdatedAt = m.now().UTC()
	if err := m.store.SaveWork(ctx, w, expected); err != nil {
		return api.Work{}, err
	}
	return w, nil
}

// ImportChapters replaces the work's chapters while no episode exists. The
// bounds and error locations come from catalog.ValidateChapterInputs.
func (m *dramaModule) ImportChapters(ctx context.Context, caller api.Caller, req api.ImportChaptersRequest) (out api.ImportResult, err error) {
	w, err := m.loadWork(ctx, caller, req.WorkID, api.ActionWrite, "", true)
	if err != nil {
		return api.ImportResult{}, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionWrite)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	if req.Revision != w.Revision {
		return api.ImportResult{}, fmt.Errorf("%w: expected revision %d, current %d", api.ErrConflict, req.Revision, w.Revision)
	}
	episodes, err := m.store.Episodes(ctx, w.ID)
	if err != nil {
		return api.ImportResult{}, err
	}
	if len(episodes) > 0 {
		return api.ImportResult{}, fmt.Errorf("%w: chapters cannot be replaced after episodes exist", api.ErrEpisodesLocked)
	}
	total, err := catalog.ValidateChapterInputs(req.Chapters)
	if err != nil {
		return api.ImportResult{}, err
	}
	now := m.now().UTC()
	chapters := make([]api.Chapter, 0, len(req.Chapters))
	for i, in := range req.Chapters {
		id, err := m.newID()
		if err != nil {
			return api.ImportResult{}, err
		}
		chapters = append(chapters, api.Chapter{
			ID: id, WorkID: w.ID, Index: i + 1, Title: in.Title, Content: in.Content,
			CharCount: catalog.RuneCount(in.Content), CreatedAt: now,
		})
	}
	if err := m.store.ReplaceChapters(ctx, w.ID, chapters); err != nil {
		return api.ImportResult{}, err
	}
	expected := w.Revision
	w.Revision++
	w.UpdatedAt = now
	if err := m.store.SaveWork(ctx, w, expected); err != nil {
		return api.ImportResult{}, err
	}
	summaries := make([]api.ChapterSummary, 0, len(chapters))
	for _, ch := range chapters {
		summaries = append(summaries, api.ChapterSummary{ID: ch.ID, Index: ch.Index, Title: ch.Title, CharCount: ch.CharCount})
	}
	return api.ImportResult{Work: w, Chapters: summaries, TotalChars: total}, nil
}

// AutoSplitEpisodes splits the stored chapters by the automatic rule and
// creates one episode per group. Existing episodes are never silently replaced.
func (m *dramaModule) AutoSplitEpisodes(ctx context.Context, caller api.Caller, req api.AutoSplitRequest) (out []api.Episode, err error) {
	w, err := m.loadWork(ctx, caller, req.WorkID, api.ActionWrite, "", true)
	if err != nil {
		return nil, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionWrite)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	existing, err := m.store.Episodes(ctx, w.ID)
	if err != nil {
		return nil, err
	}
	if len(existing) > 0 {
		return nil, fmt.Errorf("%w: episodes already exist", api.ErrConflict)
	}
	chapters, err := m.store.Chapters(ctx, w.ID)
	if err != nil {
		return nil, err
	}
	if len(chapters) == 0 {
		return nil, fmt.Errorf("%w: import chapters before splitting", api.ErrInvalid)
	}
	groups, err := catalog.AutoSplit(chapters, req.PerEpisode)
	if err != nil {
		return nil, err
	}
	byIndex := map[int]api.Chapter{}
	for _, ch := range chapters {
		byIndex[ch.Index] = ch
	}
	now := m.now().UTC()
	episodes := make([]api.Episode, 0, len(groups))
	for i, group := range groups {
		id, err := m.newID()
		if err != nil {
			return nil, err
		}
		chars := 0
		for _, idx := range group {
			chars += catalog.RuneCount(byIndex[idx].Content)
		}
		episodes = append(episodes, api.Episode{
			ID: id, WorkID: w.ID, Index: i + 1, Title: fmt.Sprintf("第%d集", i+1), ChapterIndexes: group,
			CharCount: chars, Stage: api.StageScript, Status: api.EpisodePending, Revision: 1,
			CreatedAt: now, UpdatedAt: now,
		})
	}
	if err := m.store.CreateEpisodes(ctx, w.ID, episodes); err != nil {
		return nil, err
	}
	return episodes, nil
}

// CreateEpisodes creates manually selected episodes (by chapter indexes).
func (m *dramaModule) CreateEpisodes(ctx context.Context, caller api.Caller, req api.CreateEpisodesRequest) (out []api.Episode, err error) {
	w, err := m.loadWork(ctx, caller, req.WorkID, api.ActionWrite, "", true)
	if err != nil {
		return nil, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionWrite)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	if len(req.Episodes) == 0 {
		return nil, fmt.Errorf("%w: at least one episode selection is required", api.ErrInvalid)
	}
	chapters, err := m.store.Chapters(ctx, w.ID)
	if err != nil {
		return nil, err
	}
	if len(chapters) == 0 {
		return nil, fmt.Errorf("%w: import chapters first", api.ErrInvalid)
	}
	existing, err := m.store.Episodes(ctx, w.ID)
	if err != nil {
		return nil, err
	}
	used := map[int]bool{}
	for _, ep := range existing {
		used[ep.Index] = true
	}
	now := m.now().UTC()
	episodes := make([]api.Episode, 0, len(req.Episodes))
	for _, sel := range req.Episodes {
		if sel.Index < 1 {
			return nil, fmt.Errorf("%w: episode index must be >= 1", api.ErrInvalid)
		}
		if used[sel.Index] {
			return nil, fmt.Errorf("%w: episode index %d already exists", api.ErrConflict, sel.Index)
		}
		used[sel.Index] = true
		if err := catalog.ValidateEpisodeTitle(sel.Title); err != nil {
			return nil, err
		}
		chars, err := catalog.ValidateEpisodeSelection(chapters, sel.ChapterIndexes)
		if err != nil {
			return nil, err
		}
		id, err := m.newID()
		if err != nil {
			return nil, err
		}
		title := sel.Title
		if strings.TrimSpace(title) == "" {
			title = fmt.Sprintf("第%d集", sel.Index)
		}
		episodes = append(episodes, api.Episode{
			ID: id, WorkID: w.ID, Index: sel.Index, Title: title, ChapterIndexes: sel.ChapterIndexes,
			CharCount: chars, Stage: api.StageScript, Status: api.EpisodePending, Revision: 1,
			CreatedAt: now, UpdatedAt: now,
		})
	}
	if err := m.store.CreateEpisodes(ctx, w.ID, episodes); err != nil {
		return nil, err
	}
	return episodes, nil
}

// GetWork returns the work with chapter summaries and episodes.
func (m *dramaModule) GetWork(ctx context.Context, caller api.Caller, workID string) (api.WorkDetail, error) {
	w, err := m.loadWork(ctx, caller, workID, api.ActionRead, "", false)
	if err != nil {
		return api.WorkDetail{}, err
	}
	chapters, err := m.store.Chapters(ctx, w.ID)
	if err != nil {
		return api.WorkDetail{}, err
	}
	episodes, err := m.store.Episodes(ctx, w.ID)
	if err != nil {
		return api.WorkDetail{}, err
	}
	summaries := make([]api.ChapterSummary, 0, len(chapters))
	for _, ch := range chapters {
		summaries = append(summaries, api.ChapterSummary{ID: ch.ID, Index: ch.Index, Title: ch.Title, CharCount: ch.CharCount})
	}
	return api.WorkDetail{Work: w, Chapters: summaries, Episodes: episodes}, nil
}

// ListWorks lists works owned by the caller.
func (m *dramaModule) ListWorks(ctx context.Context, caller api.Caller) ([]api.Work, error) {
	if err := m.requireFeature(ctx); err != nil {
		return nil, err
	}
	if err := m.requireCaller(caller); err != nil {
		return nil, err
	}
	return m.store.ListWorks(ctx, caller.UserID)
}

// ListEpisodes lists episodes of an authorized work.
func (m *dramaModule) ListEpisodes(ctx context.Context, caller api.Caller, workID string) ([]api.Episode, error) {
	w, err := m.loadWork(ctx, caller, workID, api.ActionRead, "", false)
	if err != nil {
		return nil, err
	}
	return m.store.Episodes(ctx, w.ID)
}

// ---- version helpers ----

// currentFingerprint builds the confirmation fingerprint of the current version
// set (script, paragraph scripts, storyboard, prompt) for an episode.
func (m *dramaModule) currentFingerprint(ctx context.Context, ep api.Episode) (string, error) {
	scriptHash := ""
	if v, err := m.store.LatestVersion(ctx, api.VersionScript, ep.ID); err == nil {
		scriptHash = v.ContentHash
	} else if !errors.Is(err, api.ErrNotFound) {
		return "", err
	}
	paragraphs, err := m.store.Paragraphs(ctx, ep.ID)
	if err != nil {
		return "", err
	}
	paragraphHashes := map[string]string{}
	for _, p := range paragraphs {
		if v, err := m.store.LatestVersion(ctx, api.VersionParagraphScript, p.ID); err == nil {
			paragraphHashes[p.ID] = v.ContentHash
		} else if !errors.Is(err, api.ErrNotFound) {
			return "", err
		}
	}
	storyboardHash := ""
	if v, err := m.store.LatestVersion(ctx, api.VersionStoryboard, ep.ID); err == nil {
		storyboardHash = v.ContentHash
	} else if !errors.Is(err, api.ErrNotFound) {
		return "", err
	}
	shots, err := m.store.Shots(ctx, ep.ID)
	if err != nil {
		return "", err
	}
	promptHashes := map[string]string{}
	for _, sh := range shots {
		if v, err := m.store.LatestVersion(ctx, api.VersionPrompt, sh.ID); err == nil {
			promptHashes[sh.ID] = v.ContentHash
		} else if !errors.Is(err, api.ErrNotFound) {
			return "", err
		}
	}
	return versions.Fingerprint(scriptHash, paragraphHashes, storyboardHash, promptHashes), nil
}

func rollbackStatus(stage string) string {
	switch stage {
	case api.StageScript, api.StagePrompt:
		return api.EpisodeInProgress
	}
	return api.EpisodeInProgress
}

// invalidateEpisode rolls the episode back to the earliest affected stage,
// refreshes its prompt fingerprint, persists with CAS and marks cuts stale.
// Cuts are retained.
func (m *dramaModule) invalidateEpisode(ctx context.Context, ep *api.Episode, stage, shotID string, now time.Time) error {
	expected := ep.Revision
	if progress.Rank(ep.Stage) > progress.Rank(stage) {
		ep.Stage = stage
		if ep.Status != api.EpisodePending {
			ep.Status = rollbackStatus(stage)
		}
	}
	fp, err := m.currentFingerprint(ctx, *ep)
	if err != nil {
		return err
	}
	ep.PromptFingerprint = fp
	ep.Revision++
	ep.UpdatedAt = now
	if err := m.store.SaveEpisode(ctx, *ep, expected); err != nil {
		return err
	}
	if err := m.store.MarkCutsStale(ctx, ep.ID, shotID, now); err != nil {
		return err
	}
	return m.reopenCompletedWork(ctx, ep.WorkID, now)
}

// reopenCompletedWork moves a completed work back to running when a later
// edit or restart invalidates an episode, so the new version can be produced
// and confirmed again without a manual status reset.
func (m *dramaModule) reopenCompletedWork(ctx context.Context, workID string, now time.Time) error {
	w, err := m.store.Work(ctx, workID)
	if err != nil {
		return err
	}
	if w.Status != api.WorkCompleted {
		return nil
	}
	expected := w.Revision
	w.Status = api.WorkRunning
	w.Phase = "produce"
	w.Revision++
	w.UpdatedAt = now
	return m.store.SaveWork(ctx, w, expected)
}

func (m *dramaModule) invalidateWork(ctx context.Context, w api.Work, change string, now time.Time) error {
	impact, err := versions.ImpactOf(change)
	if err != nil {
		return err
	}
	episodes, err := m.store.Episodes(ctx, w.ID)
	if err != nil {
		return err
	}
	for i := range episodes {
		if err := m.invalidateEpisode(ctx, &episodes[i], impact.EarliestStage, "", now); err != nil {
			return err
		}
	}
	return nil
}

// ensureNoInFlight rejects a write while any job of the episode holds a slot.
func (m *dramaModule) ensureNoInFlight(ctx context.Context, episodeID string) error {
	jobs, err := m.store.JobsByEpisode(ctx, episodeID)
	if err != nil {
		return err
	}
	for _, j := range jobs {
		if versions.AnyInFlight([]api.Job{j}, j.ShotID) || j.State == api.JobDispatching || j.State == api.JobRunning {
			return fmt.Errorf("%w: episode %s", api.ErrShotInFlight, episodeID)
		}
	}
	return nil
}

func (m *dramaModule) ensureShotNotInFlight(ctx context.Context, shotID string) error {
	jobs, err := m.store.JobsByShot(ctx, shotID)
	if err != nil {
		return err
	}
	if versions.AnyInFlight(jobs, shotID) {
		return fmt.Errorf("%w: shot %s", api.ErrShotInFlight, shotID)
	}
	return nil
}

// PutCharacter appends a character version (creating the character on first
// use) and rewinds every episode to the script stage because character
// settings feed script generation.
func (m *dramaModule) PutCharacter(ctx context.Context, caller api.Caller, req api.PutCharacterRequest) (outCharacter api.Character, outVersion api.Version, err error) {
	w, err := m.loadWork(ctx, caller, req.WorkID, api.ActionWrite, "", true)
	if err != nil {
		return api.Character{}, api.Version{}, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionWrite)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return api.Character{}, api.Version{}, fmt.Errorf("%w: character name is required", api.ErrInvalid)
	}
	if n := catalog.RuneCount(name); n > api.MaxNameChars {
		return api.Character{}, api.Version{}, &api.LimitError{Field: "character_name", Limit: api.MaxNameChars, Actual: n}
	}
	now := m.now().UTC()
	ch, found, err := m.store.CharacterByName(ctx, w.ID, name)
	if err != nil {
		return api.Character{}, api.Version{}, err
	}
	if !found {
		id, err := m.newID()
		if err != nil {
			return api.Character{}, api.Version{}, err
		}
		ch = api.Character{ID: id, WorkID: w.ID, Name: name, CreatedAt: now, UpdatedAt: now}
		if err := m.store.InsertCharacter(ctx, ch); err != nil {
			return api.Character{}, api.Version{}, err
		}
	} else {
		ch.UpdatedAt = now
	}
	payload, err := json.Marshal(api.CharacterPayload{Description: req.Description, Prompt: req.Prompt})
	if err != nil {
		return api.Character{}, api.Version{}, err
	}
	v, err := m.store.AppendVersion(ctx, api.Version{
		WorkID: w.ID, SubjectKind: api.VersionCharacter, SubjectID: ch.ID,
		PayloadJSON: string(payload), ContentHash: versions.Hash(req.Description + "\x00" + req.Prompt), CreatedAt: now,
	})
	if err != nil {
		return api.Character{}, api.Version{}, err
	}
	if err := m.invalidateWork(ctx, w, versions.ChangeCharacter, now); err != nil {
		return api.Character{}, api.Version{}, err
	}
	return ch, v, nil
}

// PutStyling appends a styling version for a character and rewinds episodes to
// the prompt stage (styling is consumed as a reference by prompts).
func (m *dramaModule) PutStyling(ctx context.Context, caller api.Caller, req api.PutStylingRequest) (out api.Version, err error) {
	w, err := m.loadWork(ctx, caller, req.WorkID, api.ActionWrite, "", true)
	if err != nil {
		return api.Version{}, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionWrite)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	chars, err := m.store.Characters(ctx, w.ID)
	if err != nil {
		return api.Version{}, err
	}
	found := false
	for _, c := range chars {
		if c.ID == req.CharacterID {
			found = true
			break
		}
	}
	if !found {
		return api.Version{}, fmt.Errorf("%w: character %s is not part of work %s", api.ErrCrossWork, req.CharacterID, w.ID)
	}
	if strings.TrimSpace(req.Styling) == "" {
		return api.Version{}, fmt.Errorf("%w: styling is required", api.ErrInvalid)
	}
	payload, err := json.Marshal(api.StylingPayload{Styling: req.Styling, ReferenceAssetID: req.ReferenceAssetID, ReferenceVersion: req.ReferenceVersion})
	if err != nil {
		return api.Version{}, err
	}
	now := m.now().UTC()
	v, err := m.store.AppendVersion(ctx, api.Version{
		WorkID: w.ID, SubjectKind: api.VersionStyling, SubjectID: req.CharacterID,
		PayloadJSON: string(payload), ContentHash: versions.Hash(req.Styling), CreatedAt: now,
	})
	if err != nil {
		return api.Version{}, err
	}
	if err := m.invalidateWork(ctx, w, versions.ChangeStyling, now); err != nil {
		return api.Version{}, err
	}
	return v, nil
}

// SaveScript appends an episode script version and rewinds the episode to the
// script stage. An in-flight episode is never overwritten.
func (m *dramaModule) SaveScript(ctx context.Context, caller api.Caller, req api.SaveScriptRequest) (out api.Version, err error) {
	w, err := m.loadWork(ctx, caller, req.WorkID, api.ActionWrite, req.EpisodeID, true)
	if err != nil {
		return api.Version{}, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionWrite)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	ep, err := m.episodeOf(ctx, w, req.EpisodeID)
	if err != nil {
		return api.Version{}, err
	}
	if err := m.ensureNoInFlight(ctx, ep.ID); err != nil {
		return api.Version{}, err
	}
	if strings.TrimSpace(req.Content) == "" {
		return api.Version{}, fmt.Errorf("%w: script content is required", api.ErrInvalid)
	}
	now := m.now().UTC()
	payload, _ := json.Marshal(api.ScriptPayload{Content: req.Content})
	v, err := m.store.AppendVersion(ctx, api.Version{
		WorkID: w.ID, EpisodeID: ep.ID, SubjectKind: api.VersionScript, SubjectID: ep.ID,
		PayloadJSON: string(payload), ContentHash: versions.Hash(req.Content), CreatedAt: now,
	})
	if err != nil {
		return api.Version{}, err
	}
	if err := m.invalidateEpisode(ctx, &ep, api.StageScript, "", now); err != nil {
		return api.Version{}, err
	}
	return v, nil
}

// SaveParagraphs replaces the paragraph list of an episode. IDs of existing
// indexes are kept when titles are unchanged; otherwise the list is rewritten
// only if no paragraph script version exists yet.
func (m *dramaModule) SaveParagraphs(ctx context.Context, caller api.Caller, req api.SaveParagraphsRequest) (out []api.Paragraph, err error) {
	w, err := m.loadWork(ctx, caller, req.WorkID, api.ActionWrite, req.EpisodeID, true)
	if err != nil {
		return nil, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionWrite)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	ep, err := m.episodeOf(ctx, w, req.EpisodeID)
	if err != nil {
		return nil, err
	}
	if err := m.ensureNoInFlight(ctx, ep.ID); err != nil {
		return nil, err
	}
	if len(req.Titles) == 0 {
		return nil, fmt.Errorf("%w: at least one paragraph title is required", api.ErrInvalid)
	}
	existing, err := m.store.Paragraphs(ctx, ep.ID)
	if err != nil {
		return nil, err
	}
	same := len(existing) == len(req.Titles)
	if same {
		for i := range existing {
			if existing[i].Title != req.Titles[i] {
				same = false
				break
			}
		}
	}
	if same {
		return existing, nil
	}
	for _, p := range existing {
		if _, err := m.store.LatestVersion(ctx, api.VersionParagraphScript, p.ID); err == nil {
			return nil, fmt.Errorf("%w: paragraph scripts already exist; edit the script instead", api.ErrConflict)
		} else if !errors.Is(err, api.ErrNotFound) {
			return nil, err
		}
	}
	now := m.now().UTC()
	paragraphs := make([]api.Paragraph, 0, len(req.Titles))
	for i, title := range req.Titles {
		if n := catalog.RuneCount(title); n > api.MaxNameChars {
			return nil, &api.LimitError{Field: "paragraph_name", Index: i + 1, Limit: api.MaxNameChars, Actual: n}
		}
		id, err := m.newID()
		if err != nil {
			return nil, err
		}
		paragraphs = append(paragraphs, api.Paragraph{ID: id, WorkID: w.ID, EpisodeID: ep.ID, Index: i + 1, Title: title, CreatedAt: now})
	}
	if err := m.store.ReplaceParagraphs(ctx, w.ID, ep.ID, paragraphs); err != nil {
		return nil, err
	}
	if err := m.invalidateEpisode(ctx, &ep, api.StageScript, "", now); err != nil {
		return nil, err
	}
	return paragraphs, nil
}

// SaveParagraphScript appends a paragraph script version and rewinds the
// episode to the script stage.
func (m *dramaModule) SaveParagraphScript(ctx context.Context, caller api.Caller, req api.SaveParagraphScriptRequest) (out api.Version, err error) {
	w, err := m.loadWork(ctx, caller, req.WorkID, api.ActionWrite, req.EpisodeID, true)
	if err != nil {
		return api.Version{}, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionWrite)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	ep, err := m.episodeOf(ctx, w, req.EpisodeID)
	if err != nil {
		return api.Version{}, err
	}
	if err := m.ensureNoInFlight(ctx, ep.ID); err != nil {
		return api.Version{}, err
	}
	paragraphs, err := m.store.Paragraphs(ctx, ep.ID)
	if err != nil {
		return api.Version{}, err
	}
	found := false
	for _, p := range paragraphs {
		if p.ID == req.ParagraphID {
			found = true
			break
		}
	}
	if !found {
		return api.Version{}, fmt.Errorf("%w: paragraph %s is not part of episode %s", api.ErrCrossWork, req.ParagraphID, ep.ID)
	}
	if strings.TrimSpace(req.Content) == "" {
		return api.Version{}, fmt.Errorf("%w: paragraph script content is required", api.ErrInvalid)
	}
	now := m.now().UTC()
	payload, _ := json.Marshal(api.ParagraphScriptPayload{Content: req.Content})
	v, err := m.store.AppendVersion(ctx, api.Version{
		WorkID: w.ID, EpisodeID: ep.ID, SubjectKind: api.VersionParagraphScript, SubjectID: req.ParagraphID,
		PayloadJSON: string(payload), ContentHash: versions.Hash(req.Content), CreatedAt: now,
	})
	if err != nil {
		return api.Version{}, err
	}
	if err := m.invalidateEpisode(ctx, &ep, api.StageScript, "", now); err != nil {
		return api.Version{}, err
	}
	return v, nil
}

// SaveStoryboard validates and appends a storyboard version, preserves shot IDs
// by index and rewinds the episode to prompt. Old shots are replaced only when
// no job of the episode is in flight.
func (m *dramaModule) SaveStoryboard(ctx context.Context, caller api.Caller, req api.SaveStoryboardRequest) (out api.Version, err error) {
	w, err := m.loadWork(ctx, caller, req.WorkID, api.ActionWrite, req.EpisodeID, true)
	if err != nil {
		return api.Version{}, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionWrite)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	ep, err := m.episodeOf(ctx, w, req.EpisodeID)
	if err != nil {
		return api.Version{}, err
	}
	if err := m.ensureNoInFlight(ctx, ep.ID); err != nil {
		return api.Version{}, err
	}
	if len(req.Shots) == 0 {
		return api.Version{}, fmt.Errorf("%w: at least one shot is required", api.ErrInvalid)
	}
	now := m.now().UTC()
	existingShots, err := m.store.Shots(ctx, ep.ID)
	if err != nil {
		return api.Version{}, err
	}
	existingByIndex := map[int]api.Shot{}
	for _, sh := range existingShots {
		existingByIndex[sh.Index] = sh
	}
	paragraphs, err := m.store.Paragraphs(ctx, ep.ID)
	if err != nil {
		return api.Version{}, err
	}
	paragraphByIndex := map[int]api.Paragraph{}
	for _, p := range paragraphs {
		paragraphByIndex[p.Index] = p
	}
	shots := make([]api.Shot, 0, len(req.Shots))
	payloadShots := make([]api.StoryboardShotInput, 0, len(req.Shots))
	seen := map[int]bool{}
	for i, in := range req.Shots {
		index := i + 1
		if in.Index != 0 && in.Index != index {
			return api.Version{}, fmt.Errorf("%w: shot indexes must be contiguous from 1 (position %d got %d)", api.ErrInvalid, i+1, in.Index)
		}
		if seen[index] {
			return api.Version{}, fmt.Errorf("%w: duplicate shot index %d", api.ErrInvalid, index)
		}
		seen[index] = true
		if err := prompt.ValidateShotDuration(in.DurationSeconds); err != nil {
			return api.Version{}, fmt.Errorf("shot %d: %w", index, err)
		}
		if strings.TrimSpace(in.Action) == "" {
			return api.Version{}, fmt.Errorf("%w: shot %d action is required", api.ErrInvalid, index)
		}
		paragraphID := ""
		if in.ParagraphIndex > 0 {
			p, ok := paragraphByIndex[in.ParagraphIndex]
			if !ok {
				return api.Version{}, fmt.Errorf("%w: shot %d references unknown paragraph %d", api.ErrInvalid, index, in.ParagraphIndex)
			}
			paragraphID = p.ID
		}
		prev, ok := existingByIndex[index]
		id := ""
		created := now
		status := "pending"
		if ok {
			id = prev.ID
			created = prev.CreatedAt
			status = prev.Status
		} else {
			id, err = m.newID()
			if err != nil {
				return api.Version{}, err
			}
		}
		in.ShotID = id
		payloadShots = append(payloadShots, in)
		shots = append(shots, api.Shot{
			ID: id, WorkID: w.ID, EpisodeID: ep.ID, ParagraphID: paragraphID, Index: index,
			DurationSeconds: in.DurationSeconds, Status: status, CreatedAt: created, UpdatedAt: now,
		})
	}
	payload, err := json.Marshal(api.StoryboardPayload{Shots: payloadShots})
	if err != nil {
		return api.Version{}, err
	}
	v, err := m.store.SaveStoryboard(ctx, api.Version{
		WorkID: w.ID, EpisodeID: ep.ID, SubjectKind: api.VersionStoryboard, SubjectID: ep.ID,
		PayloadJSON: string(payload), ContentHash: versions.Hash(string(payload)), CreatedAt: now,
	}, shots)
	if err != nil {
		return api.Version{}, err
	}
	if err := m.invalidateEpisode(ctx, &ep, api.StagePrompt, "", now); err != nil {
		return api.Version{}, err
	}
	return v, nil
}

// SavePrompt validates the prompt against the work's max and the reference
// header, then appends a prompt version for the shot. On an over-long prompt it
// returns ErrCondenseRequired until the second condense attempt fails closed
// with ErrPromptTooLong.
func (m *dramaModule) SavePrompt(ctx context.Context, caller api.Caller, req api.SavePromptRequest) (out api.Version, err error) {
	w, err := m.loadWork(ctx, caller, req.WorkID, api.ActionWrite, "", true)
	if err != nil {
		return api.Version{}, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionWrite)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	sh, err := m.store.Shot(ctx, req.ShotID)
	if err != nil {
		return api.Version{}, err
	}
	if sh.WorkID != w.ID {
		return api.Version{}, fmt.Errorf("%w: shot %s is not part of work %s", api.ErrCrossWork, req.ShotID, w.ID)
	}
	ep, err := m.episodeOf(ctx, w, sh.EpisodeID)
	if err != nil {
		return api.Version{}, err
	}
	if err := m.ensureShotNotInFlight(ctx, sh.ID); err != nil {
		return api.Version{}, err
	}
	if _, err := prompt.Check(req.Prompt, req.RefHeader, w.Settings.PromptMaxChars, req.CondenseAttempts); err != nil {
		return api.Version{}, err
	}
	now := m.now().UTC()
	payload, _ := json.Marshal(api.PromptPayload{Prompt: req.Prompt, RefHeader: req.RefHeader, CondenseAttempts: req.CondenseAttempts})
	v, err := m.store.AppendVersion(ctx, api.Version{
		WorkID: w.ID, EpisodeID: ep.ID, SubjectKind: api.VersionPrompt, SubjectID: sh.ID,
		PayloadJSON: string(payload), ContentHash: versions.Hash(req.Prompt), CreatedAt: now,
	})
	if err != nil {
		return api.Version{}, err
	}
	if err := m.invalidateEpisode(ctx, &ep, api.StagePrompt, sh.ID, now); err != nil {
		return api.Version{}, err
	}
	return v, nil
}

// BindReferences pins concrete asset versions (through the Assets port) to a
// shot and rewinds that shot to prompt.
func (m *dramaModule) BindReferences(ctx context.Context, caller api.Caller, req api.BindReferencesRequest) (out []api.ReferenceBinding, err error) {
	w, err := m.loadWork(ctx, caller, req.WorkID, api.ActionWrite, "", true)
	if err != nil {
		return nil, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionWrite)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	sh, err := m.store.Shot(ctx, req.ShotID)
	if err != nil {
		return nil, err
	}
	if sh.WorkID != w.ID {
		return nil, fmt.Errorf("%w: shot %s is not part of work %s", api.ErrCrossWork, req.ShotID, w.ID)
	}
	ep, err := m.episodeOf(ctx, w, sh.EpisodeID)
	if err != nil {
		return nil, err
	}
	if err := m.ensureShotNotInFlight(ctx, sh.ID); err != nil {
		return nil, err
	}
	images := 0
	seen := map[string]bool{}
	for i, ref := range req.References {
		if ref.Kind == "image" {
			images++
		}
		if strings.TrimSpace(ref.AssetID) == "" || ref.AssetVersion <= 0 {
			return nil, fmt.Errorf("%w: reference %d needs asset_id and a positive asset_version", api.ErrInvalid, i+1)
		}
		ordinal := ref.Ordinal
		if ordinal == 0 {
			ordinal = i + 1
		}
		key := fmt.Sprintf("%s|%s|%d", ref.Kind, ref.Role, ordinal)
		if seen[key] {
			return nil, fmt.Errorf("%w: duplicate reference slot %s", api.ErrInvalid, key)
		}
		seen[key] = true
	}
	if err := prompt.ValidateReferenceCount(images); err != nil {
		return nil, err
	}
	now := m.now().UTC()
	bindings := make([]api.ReferenceBinding, 0, len(req.References))
	for i, ref := range req.References {
		ordinal := ref.Ordinal
		if ordinal == 0 {
			ordinal = i + 1
		}
		av, err := m.assets.Pin(ctx, w.OwnerUserID, ref.AssetID, ref.AssetVersion)
		if err != nil {
			return nil, fmt.Errorf("%w: pin asset %s v%d: %w", api.ErrUnavailable, ref.AssetID, ref.AssetVersion, err)
		}
		if av.AssetID != ref.AssetID || av.Version != ref.AssetVersion {
			return nil, fmt.Errorf("%w: asset pin returned a different version", api.ErrUnavailable)
		}
		id, err := m.newID()
		if err != nil {
			return nil, err
		}
		bindings = append(bindings, api.ReferenceBinding{
			ID: id, WorkID: w.ID, EpisodeID: ep.ID, ShotID: sh.ID, Kind: ref.Kind, Role: ref.Role,
			Ordinal: ordinal, AssetID: ref.AssetID, AssetVersion: ref.AssetVersion,
			AssetVersionID: av.AssetVersionID, ResourceID: av.ResourceID, CreatedAt: now,
		})
	}
	if err := m.store.ReplaceReferenceBindings(ctx, w.ID, ep.ID, sh.ID, bindings); err != nil {
		return nil, err
	}
	if err := m.invalidateEpisode(ctx, &ep, api.StagePrompt, sh.ID, now); err != nil {
		return nil, err
	}
	return bindings, nil
}

// RecordCut records a rendered clip or final cut only after the MediaReader
// confirms the stored resource is really readable. A final cut is only accepted
// at the render stage and completes the episode (stage done) when it lands.
func (m *dramaModule) RecordCut(ctx context.Context, caller api.Caller, req api.RecordCutRequest) (out api.Cut, err error) {
	w, err := m.loadWork(ctx, caller, req.WorkID, api.ActionWrite, req.EpisodeID, true)
	if err != nil {
		return api.Cut{}, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionWrite)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	ep, err := m.episodeOf(ctx, w, req.EpisodeID)
	if err != nil {
		return api.Cut{}, err
	}
	if req.Kind != api.CutClip && req.Kind != api.CutFinal {
		return api.Cut{}, fmt.Errorf("%w: unknown cut kind %q", api.ErrInvalid, req.Kind)
	}
	now := m.now().UTC()
	if req.Kind == api.CutFinal {
		return m.recordFinalCutLocked(ctx, w, &ep, req.AssetID, req.AssetVersion, req.ResourceID,
			req.DurationMillis, req.PromptVersionID, req.SourceHash, now)
	}
	if ep.Stage != api.StageVideo && ep.Stage != api.StageRender {
		return api.Cut{}, fmt.Errorf("%w: a clip is recorded at video/render, current %s", api.ErrInvalidTransition, ep.Stage)
	}
	if strings.TrimSpace(req.ShotID) == "" {
		return api.Cut{}, fmt.Errorf("%w: a clip cut needs shot_id", api.ErrInvalid)
	}
	sh, err := m.store.Shot(ctx, req.ShotID)
	if err != nil {
		return api.Cut{}, err
	}
	if sh.WorkID != w.ID || sh.EpisodeID != ep.ID {
		return api.Cut{}, fmt.Errorf("%w: shot %s is not part of episode %s", api.ErrCrossWork, req.ShotID, ep.ID)
	}
	cut, err := m.recordClipCutLocked(ctx, w, ep, sh, req.AssetID, req.AssetVersion, req.ResourceID,
		req.DurationMillis, req.PromptVersionID, req.SourceHash, now)
	if err != nil {
		return api.Cut{}, err
	}
	if err := m.advanceFromVideoIfComplete(ctx, &ep, now); err != nil {
		return api.Cut{}, err
	}
	return cut, nil
}

// ---- D04: persistent state machine, confirmation, pause/resume/restart ----

// AdvanceEpisode moves the episode exactly one stage forward (a no-op on the
// same stage). Entering video runs the version-bound confirmation gate; a
// final cut is required before done.
func (m *dramaModule) AdvanceEpisode(ctx context.Context, caller api.Caller, req api.AdvanceEpisodeRequest) (out api.Episode, err error) {
	w, err := m.loadWork(ctx, caller, req.WorkID, api.ActionWrite, req.EpisodeID, true)
	if err != nil {
		return api.Episode{}, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionWrite)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	ep, err := m.episodeOf(ctx, w, req.EpisodeID)
	if err != nil {
		return api.Episode{}, err
	}
	to := strings.TrimSpace(req.ToStage)
	if err := progress.ValidateTransition(ep.Stage, to); err != nil {
		return api.Episode{}, err
	}
	if to == ep.Stage {
		return ep, nil
	}
	now := m.now().UTC()
	if to == api.StageVideo {
		if err := m.checkVideoGate(ctx, w, ep); err != nil {
			return api.Episode{}, err
		}
	}
	if to == api.StageDone {
		cuts, err := m.store.Cuts(ctx, ep.ID)
		if err != nil {
			return api.Episode{}, err
		}
		readable := false
		for _, c := range cuts {
			if c.Kind == api.CutFinal && c.State == api.CutCurrent {
				readable = true
				break
			}
		}
		if !readable {
			return api.Episode{}, fmt.Errorf("%w: a readable current final cut is required before done", api.ErrInvalidTransition)
		}
	}
	expected := ep.Revision
	ep.Stage = to
	switch to {
	case api.StageConfirm:
		ep.Status = api.EpisodeWaitingConfirm
	case api.StageDone:
		ep.Status = api.EpisodeDone
	default:
		ep.Status = api.EpisodeInProgress
	}
	ep.Revision++
	ep.UpdatedAt = now
	if err := m.store.SaveEpisode(ctx, ep, expected); err != nil {
		return api.Episode{}, err
	}
	return ep, nil
}

// checkVideoGate evaluates the production-mode confirmation gate for an
// episode against the current version fingerprint.
func (m *dramaModule) checkVideoGate(ctx context.Context, w api.Work, ep api.Episode) error {
	fp, err := m.currentFingerprint(ctx, ep)
	if err != nil {
		return err
	}
	confirms, err := m.store.Confirmations(ctx, ep.ID)
	if err != nil {
		return err
	}
	check := progress.ConfirmCheck{Mode: w.Settings.Mode, EpisodeIndex: ep.Index, CurrentFingerprint: fp}
	if len(confirms) > 0 {
		check.HasConfirmation = true
		check.ConfirmedFingerprint = confirms[0].Fingerprint
	}
	if w.Settings.Mode == api.ModeSampleConfirm && ep.Index > 1 {
		episodes, err := m.store.Episodes(ctx, w.ID)
		if err != nil {
			return err
		}
		for _, sample := range episodes {
			if sample.Index != 1 {
				continue
			}
			sampleFP, err := m.currentFingerprint(ctx, sample)
			if err != nil {
				return err
			}
			sampleConfirms, err := m.store.Confirmations(ctx, sample.ID)
			if err != nil {
				return err
			}
			for _, c := range sampleConfirms {
				if c.Scope != api.ScopeSample {
					continue
				}
				if c.Fingerprint == sampleFP {
					check.SampleConfirmed = true
				} else if !check.SampleConfirmed {
					check.SampleStale = true
				}
			}
		}
	}
	return progress.VideoGate(check)
}

// ConfirmEpisode records a version-bound confirmation (sample or episode) at
// the confirm stage. A repeated identical confirmation is idempotent.
func (m *dramaModule) ConfirmEpisode(ctx context.Context, caller api.Caller, req api.ConfirmRequest) (outConfirmation api.Confirmation, outEpisode api.Episode, err error) {
	w, err := m.loadWork(ctx, caller, req.WorkID, api.ActionConfirm, req.EpisodeID, true)
	if err != nil {
		return api.Confirmation{}, api.Episode{}, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionConfirm)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	ep, err := m.episodeOf(ctx, w, req.EpisodeID)
	if err != nil {
		return api.Confirmation{}, api.Episode{}, err
	}
	if ep.Stage != api.StageConfirm {
		return api.Confirmation{}, api.Episode{}, fmt.Errorf("%w: confirmation happens at the confirm stage, current %s", api.ErrInvalidTransition, ep.Stage)
	}
	required, isRequired, err := progress.ConfirmationScope(w.Settings.Mode, ep.Index)
	if err != nil {
		return api.Confirmation{}, api.Episode{}, err
	}
	if !isRequired {
		return api.Confirmation{}, api.Episode{}, fmt.Errorf("%w: the %s mode does not take a confirmation for episode %d", api.ErrInvalid, w.Settings.Mode, ep.Index)
	}
	if strings.TrimSpace(req.Scope) != required {
		return api.Confirmation{}, api.Episode{}, fmt.Errorf("%w: mode %s requires scope %s", api.ErrInvalid, w.Settings.Mode, required)
	}
	fp, err := m.currentFingerprint(ctx, ep)
	if err != nil {
		return api.Confirmation{}, api.Episode{}, err
	}
	if _, err := m.store.LatestVersion(ctx, api.VersionScript, ep.ID); err != nil {
		if errors.Is(err, api.ErrNotFound) {
			return api.Confirmation{}, api.Episode{}, fmt.Errorf("%w: no script version to confirm", api.ErrInvalid)
		}
		return api.Confirmation{}, api.Episode{}, err
	}
	now := m.now().UTC()
	confirms, err := m.store.Confirmations(ctx, ep.ID)
	if err != nil {
		return api.Confirmation{}, api.Episode{}, err
	}
	var conf api.Confirmation
	found := false
	for _, c := range confirms {
		if c.Scope == required && c.Fingerprint == fp {
			conf = c
			found = true
			break
		}
	}
	if !found {
		id, err := m.newID()
		if err != nil {
			return api.Confirmation{}, api.Episode{}, err
		}
		conf = api.Confirmation{
			ID: id, WorkID: w.ID, EpisodeID: ep.ID, Mode: w.Settings.Mode, Scope: required,
			Fingerprint: fp, ConfirmedBy: caller.UserID, CreatedAt: now,
		}
		if err := m.store.AddConfirmation(ctx, conf); err != nil {
			return api.Confirmation{}, api.Episode{}, err
		}
	}
	expected := ep.Revision
	ep.ConfirmedFingerprint = fp
	ep.ConfirmedAt = now
	ep.PromptFingerprint = fp
	ep.Revision++
	ep.UpdatedAt = now
	if err := m.store.SaveEpisode(ctx, ep, expected); err != nil {
		return api.Confirmation{}, api.Episode{}, err
	}
	return conf, ep, nil
}

// StartWork moves a draft work to running.
func (m *dramaModule) StartWork(ctx context.Context, caller api.Caller, workID string) (out api.Work, err error) {
	w, err := m.loadWork(ctx, caller, workID, api.ActionProduce, "", true)
	if err != nil {
		return api.Work{}, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionProduce)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	switch w.Status {
	case api.WorkRunning:
		return w, nil
	case api.WorkDraft, api.WorkPaused:
	case api.WorkCompleted:
		episodes, listErr := m.store.Episodes(ctx, w.ID)
		if listErr != nil {
			return api.Work{}, listErr
		}
		allDone := len(episodes) > 0
		for _, ep := range episodes {
			if ep.Status != api.EpisodeDone {
				allDone = false
				break
			}
		}
		if allDone {
			return api.Work{}, fmt.Errorf("%w: a completed work has no open episode to start", api.ErrInvalidTransition)
		}
	default:
		return api.Work{}, fmt.Errorf("%w: a %s work cannot start", api.ErrInvalidTransition, w.Status)
	}
	expected := w.Revision
	w.Status = api.WorkRunning
	w.Phase = "produce"
	w.Revision++
	w.UpdatedAt = m.now().UTC()
	if err := m.store.SaveWork(ctx, w, expected); err != nil {
		return api.Work{}, err
	}
	return w, nil
}

// PauseWork persists the paused state; no further job is dispatched while
// paused. Pausing an already paused work is idempotent.
func (m *dramaModule) PauseWork(ctx context.Context, caller api.Caller, workID string) (out api.Work, err error) {
	w, err := m.loadWork(ctx, caller, workID, api.ActionProduce, "", true)
	if err != nil {
		return api.Work{}, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionProduce)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	if w.Status == api.WorkPaused {
		return w, nil
	}
	if w.Status != api.WorkRunning {
		return api.Work{}, fmt.Errorf("%w: only a running work can be paused", api.ErrInvalidTransition)
	}
	expected := w.Revision
	w.Status = api.WorkPaused
	w.Revision++
	w.UpdatedAt = m.now().UTC()
	if err := m.store.SaveWork(ctx, w, expected); err != nil {
		return api.Work{}, err
	}
	return w, nil
}

// ResumeWork continues a paused work.
func (m *dramaModule) ResumeWork(ctx context.Context, caller api.Caller, workID string) (out api.Work, err error) {
	w, err := m.loadWork(ctx, caller, workID, api.ActionProduce, "", true)
	if err != nil {
		return api.Work{}, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionProduce)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	if w.Status == api.WorkRunning {
		return w, nil
	}
	if w.Status != api.WorkPaused {
		return api.Work{}, fmt.Errorf("%w: only a paused work can resume", api.ErrInvalidTransition)
	}
	expected := w.Revision
	w.Status = api.WorkRunning
	w.Revision++
	w.UpdatedAt = m.now().UTC()
	if err := m.store.SaveWork(ctx, w, expected); err != nil {
		return api.Work{}, err
	}
	return w, nil
}

// RestartEpisode resumes a failed/done episode from the restart stage. It is
// refused while any job of the episode is in flight; cuts are kept and marked
// stale.
func (m *dramaModule) RestartEpisode(ctx context.Context, caller api.Caller, workID, episodeID string) (out api.Episode, err error) {
	w, err := m.loadWork(ctx, caller, workID, api.ActionProduce, episodeID, true)
	if err != nil {
		return api.Episode{}, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionProduce)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	ep, err := m.episodeOf(ctx, w, episodeID)
	if err != nil {
		return api.Episode{}, err
	}
	if err := m.ensureNoInFlight(ctx, ep.ID); err != nil {
		return api.Episode{}, err
	}
	stage, err := progress.RestartStage(ep.Stage)
	if err != nil {
		return api.Episode{}, err
	}
	now := m.now().UTC()
	expected := ep.Revision
	ep.Stage = stage
	ep.Status = api.EpisodeInProgress
	ep.Revision++
	ep.UpdatedAt = now
	if err := m.store.SaveEpisode(ctx, ep, expected); err != nil {
		return api.Episode{}, err
	}
	if err := m.store.MarkCutsStale(ctx, ep.ID, "", now); err != nil {
		return api.Episode{}, err
	}
	if err := m.reopenCompletedWork(ctx, ep.WorkID, now); err != nil {
		return api.Episode{}, err
	}
	return ep, nil
}

// EpisodeContext assembles the read-only D10 view (episode, shots, prompts,
// cuts and script hash) for one authorized work episode.
func (m *dramaModule) EpisodeContext(ctx context.Context, caller api.Caller, workID, episodeID string) (api.EpisodeContext, error) {
	w, err := m.loadWork(ctx, caller, workID, api.ActionAnalyze, episodeID, false)
	if err != nil {
		return api.EpisodeContext{}, err
	}
	ep, err := m.episodeOf(ctx, w, episodeID)
	if err != nil {
		return api.EpisodeContext{}, err
	}
	shots, err := m.store.Shots(ctx, ep.ID)
	if err != nil {
		return api.EpisodeContext{}, err
	}
	out := api.EpisodeContext{WorkID: w.ID, Episode: ep, Shots: shots}
	for _, sh := range shots {
		v, err := m.store.LatestVersion(ctx, api.VersionPrompt, sh.ID)
		if err == nil {
			out.Prompts = append(out.Prompts, v)
		} else if !errors.Is(err, api.ErrNotFound) {
			return api.EpisodeContext{}, err
		}
	}
	if cuts, err := m.store.Cuts(ctx, ep.ID); err == nil {
		out.Cuts = cuts
	} else {
		return api.EpisodeContext{}, err
	}
	if v, err := m.store.LatestVersion(ctx, api.VersionScript, ep.ID); err == nil {
		out.ScriptHash = v.ContentHash
	} else if !errors.Is(err, api.ErrNotFound) {
		return api.EpisodeContext{}, err
	}
	return out, nil
}
