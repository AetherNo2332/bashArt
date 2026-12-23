// axis: drama.jobs | root: none

package drama

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"bashart/backend/modules/drama/api"
	"bashart/backend/modules/drama/billing"
	"bashart/backend/modules/drama/schedule"
	"bashart/backend/modules/drama/versions"
)

// EnqueueJob adds one queued unit of production work. Dependencies, priority
// and the frozen input hash are persisted; no generation happens here.
func (m *dramaModule) EnqueueJob(ctx context.Context, caller api.Caller, req api.EnqueueJobRequest) (out api.Job, err error) {
	w, err := m.loadWork(ctx, caller, req.WorkID, api.ActionProduce, req.EpisodeID, true)
	if err != nil {
		return api.Job{}, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionProduce)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	if err := schedule.ValidateKind(req.Kind); err != nil {
		return api.Job{}, err
	}
	if req.EpisodeID != "" {
		if _, err := m.episodeOf(ctx, w, req.EpisodeID); err != nil {
			return api.Job{}, err
		}
	}
	if req.ShotID != "" {
		sh, err := m.store.Shot(ctx, req.ShotID)
		if err != nil {
			return api.Job{}, err
		}
		if sh.WorkID != w.ID {
			return api.Job{}, fmt.Errorf("%w: shot %s is not part of work %s", api.ErrCrossWork, req.ShotID, w.ID)
		}
		if req.EpisodeID != "" && sh.EpisodeID != req.EpisodeID {
			return api.Job{}, fmt.Errorf("%w: shot %s is not part of episode %s", api.ErrCrossWork, req.ShotID, req.EpisodeID)
		}
	}
	inputHash := req.InputHash
	if inputHash == "" {
		inputHash = versions.Hash(req.Kind + "\x00" + req.ShotID + "\x00" + req.InputJSON)
	}
	attempt := req.Attempt
	if attempt <= 0 {
		attempt = 1
	}
	idempotencyKey := ""
	if strings.TrimSpace(req.IdempotencyKey) != "" {
		key := "drama:" + caller.UserID + ":req:" + req.IdempotencyKey
		if existing, findErr := m.store.JobByIdempotencyKey(ctx, key); findErr == nil {
			if existing.WorkID != w.ID || existing.EpisodeID != req.EpisodeID || existing.ShotID != req.ShotID ||
				existing.Kind != req.Kind || existing.Priority != req.Priority || existing.InputHash != inputHash ||
				existing.InputJSON != req.InputJSON || existing.Attempt != attempt ||
				existing.CondenseAttempts != req.CondenseAttempts || !slices.Equal(existing.DependsOn, req.DependsOn) {
				return api.Job{}, fmt.Errorf("%w: idempotency key %q was already used for a different job request", api.ErrConflict, req.IdempotencyKey)
			}
			return existing, nil
		} else if !errors.Is(findErr, api.ErrNotFound) {
			return api.Job{}, findErr
		}
		idempotencyKey = key
	}
	id, err := m.newID()
	if err != nil {
		return api.Job{}, err
	}
	now := m.now().UTC()
	if idempotencyKey == "" {
		idempotencyKey = "drama:" + id
	}
	j := api.Job{
		ID: id, WorkID: w.ID, EpisodeID: req.EpisodeID, ShotID: req.ShotID, Kind: req.Kind,
		Priority: req.Priority, State: api.JobQueued, DependsOn: req.DependsOn, InputJSON: req.InputJSON,
		InputHash: inputHash, Attempt: attempt, CondenseAttempts: req.CondenseAttempts,
		IdempotencyKey: idempotencyKey, CreatedAt: now, UpdatedAt: now,
	}
	if err := m.store.InsertJob(ctx, j); err != nil {
		return api.Job{}, err
	}
	return j, nil
}

func (m *dramaModule) buildSubmission(w api.Work, j api.Job, bindings []api.ReferenceBinding) api.TaskSubmission {
	sub := api.TaskSubmission{
		JobID: j.ID, WorkID: w.ID, EpisodeID: j.EpisodeID, ShotID: j.ShotID, Kind: j.Kind,
		IdempotencyKey: j.IdempotencyKey, Capability: j.Kind, Prompt: j.InputJSON,
		// Resolution stays empty so capability/generation uses the selected
		// model capability's own default preset; the work's display aspect ratio
		// ("9:16") is not a provider resolution preset name.
		Options: map[string]any{"drama_job_id": j.ID, "mode": w.Settings.Mode},
	}
	for _, b := range bindings {
		if b.ResourceID == "" {
			continue
		}
		sub.References = append(sub.References, api.TaskReference{ResourceID: b.ResourceID, Kind: b.Kind, Role: b.Role})
	}
	sub.Operation = operationFor(j.Kind, bindings)
	return sub
}

// operationFor names the generation operation a job requests from the frozen
// inputs: text→text; image→image_to_image when an image reference is present,
// else text_to_image; video→reference_to_video with a video or non-frame
// image reference, image_to_video for first/last frame images, audio_to_video
// with only audio, else text_to_video. This mirrors capability/generation's
// deriveOperation role semantics so the Task intent always carries an explicit
// declared operation instead of the bare capability name.
func operationFor(kind string, bindings []api.ReferenceBinding) string {
	switch kind {
	case api.JobText:
		return "text"
	case api.JobImage:
		for _, b := range bindings {
			if b.ResourceID != "" && strings.EqualFold(strings.TrimSpace(b.Kind), "image") {
				return "image_to_image"
			}
		}
		return "text_to_image"
	case api.JobVideo:
		hasFrame, hasAudio := false, false
		for _, b := range bindings {
			if b.ResourceID == "" {
				continue
			}
			switch strings.ToLower(strings.TrimSpace(b.Kind)) {
			case "video":
				return "reference_to_video"
			case "image":
				role := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(b.Role)), "-", "_")
				if role != "first_frame" && role != "last_frame" {
					return "reference_to_video"
				}
				hasFrame = true
			case "audio":
				hasAudio = true
			}
		}
		if hasFrame {
			return "image_to_video"
		}
		if hasAudio {
			return "audio_to_video"
		}
		return "text_to_video"
	}
	return ""
}

// sampleGateState reads the sample episode's confirmation state once per
// dispatch round.
func (m *dramaModule) sampleGateState(ctx context.Context, w api.Work, episodes []api.Episode) (confirmed, stale bool, err error) {
	for _, sample := range episodes {
		if sample.Index != 1 {
			continue
		}
		fp, err := m.currentFingerprint(ctx, sample)
		if err != nil {
			return false, false, err
		}
		confirms, err := m.store.Confirmations(ctx, sample.ID)
		if err != nil {
			return false, false, err
		}
		for _, c := range confirms {
			if c.Scope != api.ScopeSample {
				continue
			}
			if c.Fingerprint == fp {
				confirmed = true
			} else if !confirmed {
				stale = true
			}
		}
		return confirmed, stale, nil
	}
	return false, false, nil
}

// Dispatch advances one work: it selects queued jobs inside the 6-episode
// window in priority/arrival order, respects dependency completion and the
// 1..16 concurrency budget, claims each job atomically, pins concrete asset
// versions through Assets, asks Task for a quote, checks balance through
// Wallet, and only then submits the task with a stable idempotency key.
// Insufficient balance pauses the work before any further job is submitted.
func (m *dramaModule) Dispatch(ctx context.Context, caller api.Caller, workID string) (out api.DispatchResult, err error) {
	w, err := m.loadWork(ctx, caller, workID, api.ActionProduce, "", true)
	if err != nil {
		return api.DispatchResult{}, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionProduce)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	res := api.DispatchResult{WorkID: w.ID, Planned: []string{}, Items: []api.DispatchItem{}}
	if w.Status != api.WorkRunning {
		return res, nil
	}
	episodes, err := m.store.Episodes(ctx, w.ID)
	if err != nil {
		return res, err
	}
	jobs, err := m.store.JobsByWork(ctx, w.ID)
	if err != nil {
		return res, err
	}
	concurrency, err := schedule.Concurrency(w.Settings.Concurrency)
	if err != nil {
		return res, err
	}
	window := schedule.Window(episodes, api.ProductionWindow)
	epByID := map[string]api.Episode{}
	for _, ep := range episodes {
		epByID[ep.ID] = ep
	}
	sampleConfirmed, sampleStale := false, false
	if w.Settings.Mode == api.ModeSampleConfirm {
		sampleConfirmed, sampleStale, err = m.sampleGateState(ctx, w, episodes)
		if err != nil {
			return res, err
		}
	}
	filtered := make([]api.Job, 0, len(jobs))
	for _, j := range jobs {
		if j.State != api.JobQueued {
			filtered = append(filtered, j)
			continue
		}
		ep, ok := epByID[j.EpisodeID]
		if !ok {
			continue
		}
		if w.Settings.Mode == api.ModeSampleConfirm && ep.Index > 1 && (!sampleConfirmed || sampleStale) {
			continue
		}
		if j.Kind == api.JobVideo {
			if gateErr := m.checkVideoGate(ctx, w, ep); gateErr != nil {
				continue
			}
		}
		filtered = append(filtered, j)
	}
	picked := schedule.Pick(filtered, window, concurrency)
	for _, p := range picked {
		res.Planned = append(res.Planned, p.ID)
	}
	for _, candidate := range picked {
		j, err := m.store.Job(ctx, candidate.ID)
		if err != nil {
			return res, err
		}
		bindings, err := m.store.ReferenceBindings(ctx, j.ShotID)
		if err != nil {
			return res, err
		}
		sub := m.buildSubmission(w, j, bindings)
		quote, err := m.tasks.Quote(ctx, caller, sub)
		if err != nil {
			res.Items = append(res.Items, api.DispatchItem{JobID: j.ID, Error: "quote: " + err.Error()})
			continue
		}
		available, err := m.wallet.Available(ctx, w.OwnerUserID)
		if err != nil {
			return res, fmt.Errorf("%w: wallet balance: %w", api.ErrUnavailable, err)
		}
		if err := billing.CheckBalance(available, quote); err != nil {
			expected := w.Revision
			w.Status = api.WorkPaused
			w.Revision++
			w.UpdatedAt = m.now().UTC()
			if saveErr := m.store.SaveWork(ctx, w, expected); saveErr != nil {
				return res, saveErr
			}
			res.Items = append(res.Items, api.DispatchItem{JobID: j.ID, Paused: true, Error: "insufficient_balance"})
			return res, nil
		}
		now := m.now().UTC()
		claimed, err := m.store.ClaimJob(ctx, j.ID, now)
		if err != nil {
			return res, err
		}
		if !claimed {
			continue
		}
		j.State = api.JobDispatching
		j.DispatchedAt = now
		j.UpdatedAt = now
		// Pin the exact asset versions again right before submitting.
		pinned := make([]api.ReferenceBinding, 0, len(bindings))
		pinFailed := ""
		for _, b := range bindings {
			av, pinErr := m.assets.Pin(ctx, w.OwnerUserID, b.AssetID, b.AssetVersion)
			if pinErr != nil {
				pinFailed = fmt.Sprintf("pin asset %s v%d: %v", b.AssetID, b.AssetVersion, pinErr)
				break
			}
			if av.AssetID != b.AssetID || av.Version != b.AssetVersion {
				pinFailed = fmt.Sprintf("pin asset %s v%d returned a different version", b.AssetID, b.AssetVersion)
				break
			}
			pinned = append(pinned, b)
		}
		if pinFailed != "" {
			j.State = api.JobFailed
			j.FailReason = pinFailed
			j.FinishedAt = now
			j.UpdatedAt = now
			if err := m.store.SaveJob(ctx, j); err != nil {
				return res, err
			}
			res.Items = append(res.Items, api.DispatchItem{JobID: j.ID, Error: pinFailed})
			continue
		}
		j.PinnedRefs = pinned
		if err := m.store.SaveJob(ctx, j); err != nil {
			return res, err
		}
		sub = m.buildSubmission(w, j, pinned)
		handle, err := m.tasks.Submit(ctx, caller, sub)
		if err != nil {
			j.State = api.JobQueued
			j.FailReason = "submit: " + err.Error()
			j.UpdatedAt = m.now().UTC()
			if saveErr := m.store.SaveJob(ctx, j); saveErr != nil {
				return res, saveErr
			}
			res.Items = append(res.Items, api.DispatchItem{JobID: j.ID, Error: err.Error()})
			continue
		}
		j.TaskID = handle.TaskID
		j.State = api.JobRunning
		j.UpdatedAt = m.now().UTC()
		if err := m.store.SaveJob(ctx, j); err != nil {
			return res, err
		}
		itemID, err := m.newID()
		if err != nil {
			return res, err
		}
		item := api.BillingItem{
			ID: itemID, WorkID: w.ID, EpisodeID: j.EpisodeID, ShotID: j.ShotID, JobID: j.ID,
			Kind: j.Kind, TaskID: handle.TaskID, OrderID: handle.OrderID, State: api.BillingSubmitted,
			AmountMicrocredits: quote, InputHash: j.InputHash, Attempt: j.Attempt,
			CreatedAt: m.now().UTC(), UpdatedAt: m.now().UTC(),
		}
		if err := m.store.InsertBillingItem(ctx, item); err != nil {
			return res, err
		}
		res.Items = append(res.Items, api.DispatchItem{JobID: j.ID, TaskID: handle.TaskID})
	}
	return res, nil
}

// ApplyJobResult reconciles one worker/HTTP result against the task snapshot
// and billing order. It refuses stale input receipts, deduplicates identical
// terminal receipts, defers until billing is settled and the tail frame is
// ready, and only then advances the job to succeeded/failed.
func (m *dramaModule) ApplyJobResult(ctx context.Context, caller api.Caller, req api.JobResultRequest) (out api.JobResultOutcome, err error) {
	w, err := m.loadWork(ctx, caller, req.WorkID, api.ActionProduce, "", true)
	if err != nil {
		return api.JobResultOutcome{}, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionProduce)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	j, err := m.store.Job(ctx, req.JobID)
	if err != nil {
		return api.JobResultOutcome{}, err
	}
	if j.WorkID != w.ID {
		return api.JobResultOutcome{}, fmt.Errorf("%w: job %s is not part of work %s", api.ErrCrossWork, req.JobID, w.ID)
	}
	outcome := api.JobResultOutcome{Job: j}
	now := m.now().UTC()
	if !billing.ReceiptApplies(j.InputHash, req.InputHash) {
		rid, err := m.newID()
		if err != nil {
			return api.JobResultOutcome{}, err
		}
		if _, err := m.store.InsertReceipt(ctx, api.Receipt{
			ID: rid, WorkID: w.ID, JobID: j.ID, InputHash: req.InputHash, ObservedStatus: "stale_input",
			AmountMicrocredits: req.AmountMicrocredits, Applied: false, CreatedAt: now,
		}); err != nil {
			return api.JobResultOutcome{}, err
		}
		outcome.StaleReceipt = true
		outcome.Reason = "stale_input"
		return outcome, nil
	}
	if j.State != api.JobRunning && j.State != api.JobDispatching {
		outcome.Reason = "job_not_running"
		return outcome, nil
	}
	if j.TaskID == "" {
		return api.JobResultOutcome{}, fmt.Errorf("%w: job %s has no task id", api.ErrInvalid, j.ID)
	}
	view, err := m.tasks.Snapshot(ctx, caller, j.TaskID)
	if err != nil {
		return api.JobResultOutcome{}, fmt.Errorf("%w: task snapshot: %w", api.ErrUnavailable, err)
	}
	obs := billing.Observation{TaskStatus: view.Status, BillingStatus: view.BillingStatus, TailFramePending: view.TailFramePending}
	// The task snapshot and the order id bound to that task are the only
	// authorities: a request-supplied status, order id or amount is ignored so a
	// caller cannot point billing at another order or inflate the recorded cost.
	observedAmount := int64(0)
	orderID := view.OrderID
	if orderID != "" {
		order, orderErr := m.billing.Order(ctx, orderID)
		switch {
		case orderErr == nil:
			if order.Status != "" {
				obs.BillingStatus = order.Status
			}
			if order.ActualMicrocredits > 0 {
				observedAmount = order.ActualMicrocredits
			} else if order.AmountMicrocredits > 0 {
				observedAmount = order.AmountMicrocredits
			}
		case errors.Is(orderErr, api.ErrNotFound):
			// The order is not readable yet: keep the task snapshot's billing
			// state, which makes Decide defer instead of failing the job.
		default:
			return api.JobResultOutcome{}, fmt.Errorf("%w: billing order %s: %w", api.ErrUnavailable, orderID, orderErr)
		}
	}
	decision, err := billing.Decide(obs)
	if err != nil {
		return api.JobResultOutcome{}, err
	}
	item, itemErr := m.store.BillingItemByJob(ctx, j.ID)
	hasItem := itemErr == nil
	if itemErr != nil && !errors.Is(itemErr, api.ErrNotFound) {
		return api.JobResultOutcome{}, itemErr
	}
	outcome.Deferred = decision.Action == billing.ActionDefer
	outcome.Reason = decision.Reason
	if decision.Action == billing.ActionContinue || decision.Action == billing.ActionDefer {
		if hasItem {
			item.State = billing.NextState(item.State, obs)
			item.AmountMicrocredits = observedAmount
			item.UpdatedAt = now
			if err := m.store.SaveBillingItem(ctx, item); err != nil {
				return api.JobResultOutcome{}, err
			}
		}
		return outcome, nil
	}
	if decision.Action == billing.ActionComplete {
		if readyErr := m.checkOutputsReady(ctx, w, j, view); readyErr != nil {
			outcome.Deferred = true
			outcome.Reason = readyErr.Error()
			if hasItem {
				item.State = billing.NextState(item.State, obs)
				item.AmountMicrocredits = observedAmount
				item.UpdatedAt = now
				if err := m.store.SaveBillingItem(ctx, item); err != nil {
					return api.JobResultOutcome{}, err
				}
			}
			return outcome, nil
		}
	}
	rid, err := m.newID()
	if err != nil {
		return api.JobResultOutcome{}, err
	}
	receipt := api.Receipt{
		ID: rid, WorkID: w.ID, JobID: j.ID, InputHash: req.InputHash, ObservedStatus: obs.BillingStatus,
		OrderID: orderID, AmountMicrocredits: observedAmount, Applied: true, CreatedAt: now,
	}
	if hasItem {
		receipt.BillingItemID = item.ID
	}
	inserted, err := m.store.InsertReceipt(ctx, receipt)
	if err != nil {
		return api.JobResultOutcome{}, err
	}
	if !inserted {
		outcome.Reason = "duplicate_receipt"
		return outcome, nil
	}
	if decision.Action == billing.ActionComplete {
		j.State = api.JobSucceeded
		j.FailReason = ""
	} else {
		j.State = api.JobFailed
		j.FailReason = decision.Reason
	}
	j.FinishedAt = now
	j.UpdatedAt = now
	if err := m.store.SaveJob(ctx, j); err != nil {
		return api.JobResultOutcome{}, err
	}
	if hasItem {
		item.State = billing.NextState(item.State, obs)
		item.AmountMicrocredits = observedAmount
		item.UpdatedAt = now
		if err := m.store.SaveBillingItem(ctx, item); err != nil {
			return api.JobResultOutcome{}, err
		}
	}
	outcome.Applied = true
	outcome.Job = j
	if j.State == api.JobSucceeded {
		cuts, note, materializeErr := m.materializeJobOutputs(ctx, w, j, view, now)
		if materializeErr != nil {
			outcome.Reason = "materialize: " + materializeErr.Error()
		} else {
			outcome.Cuts = cuts
			if note != "" {
				outcome.Reason = note
			}
		}
	}
	return outcome, nil
}

func laterJob(a, b api.Job) bool {
	if !a.CreatedAt.Equal(b.CreatedAt) {
		return a.CreatedAt.After(b.CreatedAt)
	}
	return a.ID > b.ID
}

func (m *dramaModule) enqueueRetry(ctx context.Context, w api.Work, old api.Job, now time.Time) (api.Job, error) {
	id, err := m.newID()
	if err != nil {
		return api.Job{}, err
	}
	j := api.Job{
		ID: id, WorkID: old.WorkID, EpisodeID: old.EpisodeID, ShotID: old.ShotID, Kind: old.Kind,
		Priority: old.Priority, State: api.JobQueued, DependsOn: old.DependsOn, InputJSON: old.InputJSON,
		InputHash: old.InputHash, Attempt: old.Attempt + 1, CondenseAttempts: old.CondenseAttempts,
		IdempotencyKey: "drama:" + id, CreatedAt: now, UpdatedAt: now,
	}
	if err := m.store.InsertJob(ctx, j); err != nil {
		return api.Job{}, err
	}
	return j, nil
}

// RetryShot retries only the failed/canceled job of one shot; other shots of
// the episode are not touched.
func (m *dramaModule) RetryShot(ctx context.Context, caller api.Caller, workID, shotID string) (out api.Job, err error) {
	w, err := m.loadWork(ctx, caller, workID, api.ActionProduce, "", true)
	if err != nil {
		return api.Job{}, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionProduce)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	sh, err := m.store.Shot(ctx, shotID)
	if err != nil {
		return api.Job{}, err
	}
	if sh.WorkID != w.ID {
		return api.Job{}, fmt.Errorf("%w: shot %s is not part of work %s", api.ErrCrossWork, shotID, w.ID)
	}
	jobs, err := m.store.JobsByShot(ctx, shotID)
	if err != nil {
		return api.Job{}, err
	}
	if versions.AnyInFlight(jobs, shotID) {
		return api.Job{}, fmt.Errorf("%w: shot %s", api.ErrShotInFlight, shotID)
	}
	var failed *api.Job
	for i := range jobs {
		if billing.RetryAllowed(jobs[i].State) {
			if failed == nil || laterJob(jobs[i], *failed) {
				failed = &jobs[i]
			}
		}
	}
	if failed == nil {
		return api.Job{}, fmt.Errorf("%w: shot %s has no failed job to retry", api.ErrInvalid, shotID)
	}
	return m.enqueueRetry(ctx, w, *failed, m.now().UTC())
}

// RetryJob retries one failed/canceled job as a new attempt with a new
// idempotency key.
func (m *dramaModule) RetryJob(ctx context.Context, caller api.Caller, workID, jobID string) (out api.Job, err error) {
	w, err := m.loadWork(ctx, caller, workID, api.ActionProduce, "", true)
	if err != nil {
		return api.Job{}, err
	}
	finishWrite, err := m.beginWorkWrite(ctx, caller, w, api.ActionProduce)
	if err != nil {
		return
	}
	defer func() { err = finishWrite(err) }()
	old, err := m.store.Job(ctx, jobID)
	if err != nil {
		return api.Job{}, err
	}
	if old.WorkID != w.ID {
		return api.Job{}, fmt.Errorf("%w: job %s is not part of work %s", api.ErrCrossWork, jobID, w.ID)
	}
	if !billing.RetryAllowed(old.State) {
		return api.Job{}, fmt.Errorf("%w: only failed/canceled jobs can retry (job is %s)", api.ErrInvalid, old.State)
	}
	jobs, err := m.store.JobsByShot(ctx, old.ShotID)
	if err != nil && old.ShotID != "" {
		return api.Job{}, err
	}
	if old.ShotID != "" && versions.AnyInFlight(jobs, old.ShotID) {
		return api.Job{}, fmt.Errorf("%w: shot %s", api.ErrShotInFlight, old.ShotID)
	}
	return m.enqueueRetry(ctx, w, old, m.now().UTC())
}

// ReconcileWork re-reads the task/billing snapshot of every running job and
// applies terminal results. Deferred jobs stay running.
func (m *dramaModule) ReconcileWork(ctx context.Context, caller api.Caller, workID string) ([]api.JobResultOutcome, error) {
	w, err := m.loadWork(ctx, caller, workID, api.ActionProduce, "", false)
	if err != nil {
		return nil, err
	}
	jobs, err := m.store.JobsByWork(ctx, w.ID)
	if err != nil {
		return nil, err
	}
	out := []api.JobResultOutcome{}
	var firstErr error
	for _, j := range jobs {
		if j.TaskID == "" || (j.State != api.JobRunning && j.State != api.JobDispatching) {
			continue
		}
		r, err := m.ApplyJobResult(ctx, caller, api.JobResultRequest{WorkID: w.ID, JobID: j.ID, InputHash: j.InputHash})
		if err != nil {
			// Keep reconciling the other running jobs of the work; the first
			// error is returned so the caller/outbox retries this pass later.
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		out = append(out, r)
	}
	return out, firstErr
}

// AdvanceWork runs one whole-work progression step: reconcile running jobs
// from their task snapshots, then dispatch newly eligible queued jobs inside
// the production window. A paused work reconciles but dispatches nothing.
func (m *dramaModule) AdvanceWork(ctx context.Context, caller api.Caller, workID string) (api.WorkAdvance, error) {
	outcomes, err := m.ReconcileWork(ctx, caller, workID)
	if err != nil {
		return api.WorkAdvance{WorkID: workID, Outcomes: outcomes}, err
	}
	dispatched, err := m.Dispatch(ctx, caller, workID)
	res := api.WorkAdvance{WorkID: workID, Outcomes: outcomes, Dispatch: dispatched}
	if err != nil {
		return res, err
	}
	return res, nil
}
