// axis: drama.cuts | root: none

package drama

import (
	"context"
	"fmt"
	"time"

	"bashart/backend/modules/drama/api"
	"bashart/backend/modules/drama/prompt"
)

// recordClipCutLocked persists one current shot clip after the MediaReader
// confirms the produced resource is readable. The caller holds the project
// write lease and has already validated episode stage and shot ownership.
func (m *dramaModule) recordClipCutLocked(ctx context.Context, w api.Work, ep api.Episode, shot api.Shot, assetID string, assetVersion int, resourceID string, durationMillis int64, promptVersionID, sourceHash string, now time.Time) (api.Cut, error) {
	if assetID == "" || resourceID == "" {
		return api.Cut{}, fmt.Errorf("%w: a clip cut needs asset_id and resource_id", api.ErrInvalid)
	}
	if durationMillis <= 0 {
		durationMillis = int64(shot.DurationSeconds) * 1000
	}
	if err := prompt.ValidateShotDuration(int((durationMillis + 999) / 1000)); err != nil {
		return api.Cut{}, err
	}
	probe, err := m.media.Readable(ctx, w.OwnerUserID, resourceID)
	if err != nil {
		return api.Cut{}, fmt.Errorf("%w: check readable media: %w", api.ErrUnavailable, err)
	}
	if !probe.Readable {
		return api.Cut{}, fmt.Errorf("%w: cut resource is not readable: %s", api.ErrInvalid, probe.Reason)
	}
	if err := m.store.MarkCutsStale(ctx, ep.ID, shot.ID, now); err != nil {
		return api.Cut{}, err
	}
	id, err := m.newID()
	if err != nil {
		return api.Cut{}, err
	}
	cut := api.Cut{
		ID: id, WorkID: w.ID, EpisodeID: ep.ID, ShotID: shot.ID, Kind: api.CutClip, AssetID: assetID,
		AssetVersion: assetVersion, ResourceID: resourceID, DurationMillis: durationMillis,
		State: api.CutCurrent, PromptVersionID: promptVersionID, SourceHash: sourceHash,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := m.store.UpsertCut(ctx, cut); err != nil {
		return api.Cut{}, err
	}
	return cut, nil
}

// markPreviousFinalStale supersedes only the previous final cut; the clips it
// was assembled from stay current.
func (m *dramaModule) markPreviousFinalStale(ctx context.Context, episodeID string, now time.Time) error {
	cuts, err := m.store.Cuts(ctx, episodeID)
	if err != nil {
		return err
	}
	for i := range cuts {
		if cuts[i].Kind != api.CutFinal || cuts[i].State != api.CutCurrent {
			continue
		}
		cuts[i].State = api.CutStale
		cuts[i].UpdatedAt = now
		if err := m.store.UpsertCut(ctx, cuts[i]); err != nil {
			return err
		}
	}
	return nil
}

// recordFinalCutLocked records a readable final cut at the render stage and
// completes the episode. The caller holds the project write lease.
func (m *dramaModule) recordFinalCutLocked(ctx context.Context, w api.Work, ep *api.Episode, assetID string, assetVersion int, resourceID string, durationMillis int64, promptVersionID, sourceHash string, now time.Time) (api.Cut, error) {
	if ep.Stage != api.StageRender {
		return api.Cut{}, fmt.Errorf("%w: a final cut is recorded at the render stage, current %s", api.ErrInvalidTransition, ep.Stage)
	}
	if assetID == "" || resourceID == "" {
		return api.Cut{}, fmt.Errorf("%w: a final cut needs asset_id and resource_id", api.ErrInvalid)
	}
	if durationMillis < 0 {
		return api.Cut{}, fmt.Errorf("%w: negative final duration", api.ErrInvalid)
	}
	probe, err := m.media.Readable(ctx, w.OwnerUserID, resourceID)
	if err != nil {
		return api.Cut{}, fmt.Errorf("%w: check readable media: %w", api.ErrUnavailable, err)
	}
	if !probe.Readable {
		return api.Cut{}, fmt.Errorf("%w: cut resource is not readable: %s", api.ErrInvalid, probe.Reason)
	}
	if err := m.markPreviousFinalStale(ctx, ep.ID, now); err != nil {
		return api.Cut{}, err
	}
	id, err := m.newID()
	if err != nil {
		return api.Cut{}, err
	}
	cut := api.Cut{
		ID: id, WorkID: w.ID, EpisodeID: ep.ID, Kind: api.CutFinal, AssetID: assetID,
		AssetVersion: assetVersion, ResourceID: resourceID, DurationMillis: durationMillis,
		State: api.CutCurrent, PromptVersionID: promptVersionID, SourceHash: sourceHash,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := m.store.UpsertCut(ctx, cut); err != nil {
		return api.Cut{}, err
	}
	expected := ep.Revision
	ep.Stage = api.StageDone
	ep.Status = api.EpisodeDone
	ep.Revision++
	ep.UpdatedAt = now
	if err := m.store.SaveEpisode(ctx, *ep, expected); err != nil {
		return api.Cut{}, err
	}
	if err := m.completeWorkIfDone(ctx, w.ID, now); err != nil {
		return api.Cut{}, err
	}
	return cut, nil
}

// completeWorkIfDone marks a running work completed once every episode is done.
// A paused work keeps its status until the caller resumes it.
func (m *dramaModule) completeWorkIfDone(ctx context.Context, workID string, now time.Time) error {
	episodes, err := m.store.Episodes(ctx, workID)
	if err != nil {
		return err
	}
	if len(episodes) == 0 {
		return nil
	}
	for _, ep := range episodes {
		if ep.Status != api.EpisodeDone {
			return nil
		}
	}
	w, err := m.store.Work(ctx, workID)
	if err != nil {
		return err
	}
	if w.Status != api.WorkRunning {
		return nil
	}
	expected := w.Revision
	w.Status = api.WorkCompleted
	w.Phase = "done"
	w.Revision++
	w.UpdatedAt = now
	return m.store.SaveWork(ctx, w, expected)
}

// advanceFromVideoIfComplete moves a video-stage episode to render once every
// storyboard shot has a current clip cut. It is a no-op when a clip is missing
// or the episode is in any other stage. The caller holds the project lease.
func (m *dramaModule) advanceFromVideoIfComplete(ctx context.Context, ep *api.Episode, now time.Time) error {
	if ep.Stage != api.StageVideo {
		return nil
	}
	shots, err := m.store.Shots(ctx, ep.ID)
	if err != nil {
		return err
	}
	if len(shots) == 0 {
		return nil
	}
	cuts, err := m.store.Cuts(ctx, ep.ID)
	if err != nil {
		return err
	}
	current := map[string]bool{}
	for _, c := range cuts {
		if c.Kind == api.CutClip && c.State == api.CutCurrent {
			current[c.ShotID] = true
		}
	}
	for _, sh := range shots {
		if !current[sh.ID] {
			return nil
		}
	}
	expected := ep.Revision
	ep.Stage = api.StageRender
	ep.Status = api.EpisodeInProgress
	ep.Revision++
	ep.UpdatedAt = now
	return m.store.SaveEpisode(ctx, *ep, expected)
}

// materializeJobOutputs turns the produced media of a succeeded job into
// domain cuts. A video job writes its current shot clip; a render job writes
// the final cut and completes the episode. Unreadable resources or missing
// asset linkage are reported in the returned note and never recorded as cuts.
// The caller holds the project write lease.
func (m *dramaModule) materializeJobOutputs(ctx context.Context, w api.Work, j api.Job, view api.TaskView, now time.Time) ([]api.Cut, string, error) {
	if j.EpisodeID == "" {
		return nil, "", nil
	}
	if j.Kind != api.JobVideo && j.Kind != api.JobRender {
		return nil, "", nil
	}
	ep, err := m.store.Episode(ctx, j.EpisodeID)
	if err != nil {
		return nil, "", err
	}
	if ep.WorkID != w.ID {
		return nil, "", fmt.Errorf("%w: episode %s is not part of work %s", api.ErrCrossWork, ep.ID, w.ID)
	}
	var cuts []api.Cut
	note := ""
	switch j.Kind {
	case api.JobVideo:
		if j.ShotID == "" {
			return nil, "video job has no shot_id", nil
		}
		if ep.Stage != api.StageVideo && ep.Stage != api.StageRender {
			return nil, fmt.Sprintf("episode stage %s cannot take a clip", ep.Stage), nil
		}
		shot, err := m.store.Shot(ctx, j.ShotID)
		if err != nil {
			return nil, "", err
		}
		if shot.WorkID != w.ID || shot.EpisodeID != ep.ID {
			return nil, "", fmt.Errorf("%w: shot %s is not part of episode %s", api.ErrCrossWork, shot.ID, ep.ID)
		}
		for _, res := range view.Resources {
			if res.Kind != "" && res.Kind != "video" {
				continue
			}
			resourceID := res.ResourceID
			if resourceID == "" {
				resourceID = res.ID
			}
			if res.AssetID == "" || resourceID == "" {
				note = "video output lacks asset linkage"
				continue
			}
			cut, err := m.recordClipCutLocked(ctx, w, ep, shot, res.AssetID, res.AssetVersion, resourceID, res.DurationMillis, "", "", now)
			if err != nil {
				note = err.Error()
				continue
			}
			cuts = append(cuts, cut)
		}
		if len(cuts) > 0 {
			if err := m.advanceFromVideoIfComplete(ctx, &ep, now); err != nil {
				return cuts, note, err
			}
		}
	case api.JobRender:
		for _, res := range view.Resources {
			if res.Kind != "" && res.Kind != "video" {
				continue
			}
			resourceID := res.ResourceID
			if resourceID == "" {
				resourceID = res.ID
			}
			if res.AssetID == "" || resourceID == "" {
				note = "render output lacks asset linkage"
				continue
			}
			cut, err := m.recordFinalCutLocked(ctx, w, &ep, res.AssetID, res.AssetVersion, resourceID, res.DurationMillis, "", "", now)
			if err != nil {
				note = err.Error()
				continue
			}
			cuts = append(cuts, cut)
		}
	}
	return cuts, note, nil
}

// checkOutputsReady verifies that every video output of a succeeded job is
// already readable. When it is not, ApplyJobResult defers the whole result
// instead of marking the job succeeded without its cut.
func (m *dramaModule) checkOutputsReady(ctx context.Context, w api.Work, j api.Job, view api.TaskView) error {
	if j.Kind != api.JobVideo && j.Kind != api.JobRender {
		return nil
	}
	for _, res := range view.Resources {
		if res.Kind != "" && res.Kind != "video" {
			continue
		}
		resourceID := res.ResourceID
		if resourceID == "" {
			resourceID = res.ID
		}
		if resourceID == "" {
			continue
		}
		if res.AssetID == "" {
			// The Task adapter has not attached the produced asset identity yet.
			// Do not block the job: the result still completes, and the
			// materializer records no orphan cut for an unlinked resource.
			continue
		}
		probe, err := m.media.Readable(ctx, w.OwnerUserID, resourceID)
		if err != nil {
			return fmt.Errorf("%w: check readable media: %w", api.ErrUnavailable, err)
		}
		if !probe.Readable {
			return fmt.Errorf("%w: output resource is not readable yet: %s", api.ErrDeferred, probe.Reason)
		}
	}
	return nil
}

// ComposeEpisode asks the injected render executor to compose the episode's
// current shot clips into a final cut, in storyboard order, then verifies the
// produced media is readable before completing the episode. Every shot must
// have a current clip and the episode must be at the render stage.
func (m *dramaModule) ComposeEpisode(ctx context.Context, caller api.Caller, workID, episodeID string) (out api.Cut, err error) {
	w, err := m.loadWork(ctx, caller, workID, api.ActionProduce, episodeID, true)
	if err != nil {
		return api.Cut{}, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionProduce)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	if m.renderer == nil {
		return api.Cut{}, fmt.Errorf("%w: the real render executor is not wired", api.ErrUnavailable)
	}
	ep, err := m.episodeOf(ctx, w, episodeID)
	if err != nil {
		return api.Cut{}, err
	}
	if ep.Stage != api.StageRender {
		return api.Cut{}, fmt.Errorf("%w: composition requires the render stage, current %s", api.ErrInvalidTransition, ep.Stage)
	}
	shots, err := m.store.Shots(ctx, ep.ID)
	if err != nil {
		return api.Cut{}, err
	}
	if len(shots) == 0 {
		return api.Cut{}, fmt.Errorf("%w: the episode has no shots to compose", api.ErrInvalid)
	}
	cuts, err := m.store.Cuts(ctx, ep.ID)
	if err != nil {
		return api.Cut{}, err
	}
	clipByShot := map[string]api.Cut{}
	for _, c := range cuts {
		if c.Kind == api.CutClip && c.State == api.CutCurrent {
			clipByShot[c.ShotID] = c
		}
	}
	req := api.RenderRequest{
		Caller: caller, OwnerUserID: w.OwnerUserID, WorkID: w.ID, EpisodeID: ep.ID,
		AspectRatio: w.Settings.AspectRatio, OutputName: fmt.Sprintf("%s-ep%d-final", w.ID, ep.Index),
	}
	for _, sh := range shots {
		c, ok := clipByShot[sh.ID]
		if !ok {
			return api.Cut{}, fmt.Errorf("%w: shot %d has no current clip cut", api.ErrInvalid, sh.Index)
		}
		req.Clips = append(req.Clips, api.RenderClip{
			ShotID: sh.ID, Index: sh.Index, AssetID: c.AssetID, AssetVersion: c.AssetVersion,
			ResourceID: c.ResourceID, DurationMillis: c.DurationMillis,
		})
		req.TargetDurationMillis += c.DurationMillis
	}
	res, err := m.renderer.Render(ctx, req)
	if err != nil {
		return api.Cut{}, fmt.Errorf("%w: renderer: %w", api.ErrUnavailable, err)
	}
	if res.ResourceID == "" || res.AssetID == "" {
		return api.Cut{}, fmt.Errorf("%w: renderer returned no final media", api.ErrUnavailable)
	}
	duration := res.DurationMillis
	if duration <= 0 {
		duration = req.TargetDurationMillis
	}
	now := m.now().UTC()
	return m.recordFinalCutLocked(ctx, w, &ep, res.AssetID, res.AssetVersion, res.ResourceID, duration, "", "", now)
}
