package mediaflow

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
)

type batchPrepared struct {
	plan Plan
	item cloudAgentMediaBatchItem
	name string
}
type BatchApproval struct {
	Batch              json.RawMessage
	AmountMicrocredits int64
	VideoSeconds       int
	ModelName          string
}

func (r *Runtime) PrepareBatch(run Run, call Call) (BatchApproval, error) {
	s, err := decodeState(run.Checkpoint)
	if err != nil {
		return BatchApproval{}, err
	}
	a, err := decodeCloudAgentMediaBatchArgs(call.Function.Arguments)
	if err != nil {
		return BatchApproval{}, err
	}
	a.ChannelModelID = ""
	if cloudAgentModelSelectionProvided(call.Function.Arguments) {
		selection := Args{SelectionID: a.SelectionID, LogicalModelID: a.LogicalModelID, ChannelID: a.ChannelID, ChannelModelKey: a.ChannelModelKey}
		if err := r.validateCloudAgentModelSelection(run.UserID, call.Function.Arguments, &selection); err != nil {
			return BatchApproval{}, err
		}
		a.ChannelModelID, a.LogicalModelID, a.ChannelID, a.ChannelModelKey = selection.ChannelModelID, selection.LogicalModelID, selection.ChannelID, selection.ChannelModelKey
	}
	document, err := r.deps.Documents.ReadDocument(run.UserID, s.Request.CanvasID)
	if err != nil {
		return BatchApproval{}, err
	}
	doc, err := object(document.Raw)
	if err != nil {
		return BatchApproval{}, err
	}
	probe := *s
	probe.Approval = nil
	probe.AutoPreparedMedia = nil
	probe.AutoPreparedCallHash = ""
	prepared, total, seconds, err := r.prepareBatchItems(run, &probe, call, a, doc)
	if err != nil {
		return BatchApproval{}, err
	}
	policy, err := r.deps.Policy.Policy()
	if err != nil {
		return BatchApproval{}, err
	}
	_, concurrency, retries := batchConcurrency(policy, a)
	b := cloudAgentMediaBatch{ID: call.ID, CallID: call.ID, Mode: a.Mode, Phase: cloudAgentMediaBatchPhaseApproval, Concurrency: concurrency, Canary: a.Canary, MaxRetries: retries, CapMicrocredits: total, Items: []cloudAgentMediaBatchItem{}}
	name := ""
	for _, entry := range prepared {
		b.Items = append(b.Items, entry.item)
		if name == "" {
			name = entry.name
		}
	}
	b.ModelName = name
	raw, err := json.Marshal(b)
	return BatchApproval{Batch: raw, AmountMicrocredits: total, VideoSeconds: seconds, ModelName: name}, err
}
func (r *Runtime) prepareBatchItems(run Run, probe *mediaState, call Call, args canvasruntime.RunBatchArgs, doc map[string]any) ([]batchPrepared, int64, int, error) {
	prepared := make([]batchPrepared, 0, len(args.Items))
	var total int64
	seconds := 0
	for index := range args.Items {
		a, err := cloudAgentMediaBatchItemArgs(doc, args, index)
		if err != nil {
			return nil, 0, 0, err
		}
		entry, err := r.prepareGenerateItem(run, probe, call, index, a)
		if err != nil {
			return nil, 0, 0, err
		}
		total += entry.item.Amount
		seconds += entry.plan.Args.Duration
		prepared = append(prepared, entry)
	}
	return prepared, total, seconds, nil
}
func (r *Runtime) prepareGenerateItem(run Run, probe *mediaState, call Call, index int, args Args) (batchPrepared, error) {
	itemCall, err := cloudAgentMediaBatchItemCall(call.ID, index, args)
	if err != nil {
		return batchPrepared{}, err
	}
	req, plan, err := r.prepareInternal(run, probe, itemCall, args)
	if err != nil {
		return batchPrepared{}, cloudAgentMediaBatchItemAdmissionError(index, err)
	}
	prepared, err := r.deps.Admission.Prepare(run.UserID, req)
	if err != nil {
		return batchPrepared{}, cloudAgentMediaBatchItemAdmissionError(index, err)
	}
	if prepared.Task == nil {
		return batchPrepared{}, ErrUnavailable
	}
	if err := resolvedDefaults(&req, &plan, prepared.Task); err != nil {
		return batchPrepared{}, cloudAgentMediaBatchItemAdmissionError(index, err)
	}
	resolved, err := cloudAgentResolvedMediaHash(prepared.Task)
	if err != nil {
		return batchPrepared{}, err
	}
	spec, err := specHash(prepared.Task)
	if err != nil {
		return batchPrepared{}, err
	}
	name, err := r.modelName(plan.Args)
	if err != nil {
		return batchPrepared{}, cloudAgentMediaBatchItemAdmissionError(index, err)
	}
	stored := plan.Args
	stored.Prompt, stored.SnapshotHash = args.Prompt, ""
	raw, err := json.Marshal(stored)
	if err != nil {
		return batchPrepared{}, err
	}
	amount := int64(0)
	if prepared.Order != nil {
		amount = prepared.Order.AmountMicrocredits
	}
	input, err := object(req.Input)
	if err != nil {
		return batchPrepared{}, err
	}
	return batchPrepared{plan: plan, name: name, item: cloudAgentMediaBatchItem{NodeID: plan.Args.NodeID, Title: plan.Args.Title, Arguments: string(raw), ResolvedHash: resolved, SpecHash: spec, Amount: amount, Duration: plan.Args.Duration, PinnedRoute: logicalmodel.PinnedRouteFromPreparedTask(prepared.Task, prepared.Order), ResourceIDs: cloudAgentMediaBatchResourceIDs(input), Status: cloudAgentMediaBatchItemPending}}, nil
}
func batchConcurrency(policy platform.RuntimePolicySetting, a canvasruntime.RunBatchArgs) (int, int, int) {
	limit := policy.Task.ActiveTaskLimit
	if limit <= 0 {
		limit = 1
	}
	concurrency := a.Concurrency
	if concurrency == 0 {
		concurrency = cloudAgentMediaBatchDefaultSlots
	}
	if concurrency > limit {
		concurrency = limit
	}
	retries := 1
	if a.MaxRetries != nil {
		retries = *a.MaxRetries
	}
	return limit, concurrency, retries
}
func resolvedDefaults(req *TaskRequest, plan *Plan, task *model.Task) error {
	if req == nil || plan == nil || task == nil {
		return ErrUnavailable
	}
	input, err := object(json.RawMessage(task.InputJSON))
	if err != nil {
		return err
	}
	config, ok := input["config"].(map[string]any)
	if !ok {
		return ErrUnavailable
	}
	a := &plan.Args
	a.Size = text(config["size"])
	if a.Mode == "image" {
		a.Quality, a.ImageResolution = text(config["quality"]), text(config["imageResolution"])
	}
	if a.Mode == "video" {
		if err := resolvedVideoDefaults(a, config); err != nil {
			return err
		}
	}
	a.Prepared = nil
	req.Input = json.RawMessage(task.InputJSON)
	req.Prompt = text(input["prompt"])
	return nil
}

// PreparedItem carries the owned plan and opaque durable batch item across legacy glue.
type PreparedItem struct {
	Plan      Plan
	Item      json.RawMessage
	ModelName string
}

func exportPreparedItem(entry batchPrepared) (PreparedItem, error) {
	raw, err := json.Marshal(entry.item)
	return PreparedItem{Plan: entry.plan, Item: raw, ModelName: entry.name}, err
}
func (r *Runtime) PrepareItem(run Run, call Call, index int, args Args) (PreparedItem, error) {
	if r == nil {
		return PreparedItem{}, ErrUnavailable
	}
	state, err := decodeState(run.Checkpoint)
	if err != nil {
		return PreparedItem{}, err
	}
	state.Approval = nil
	state.AutoPreparedMedia = nil
	state.AutoPreparedCallHash = ""
	entry, err := r.prepareGenerateItem(run, state, call, index, args)
	if err != nil {
		return PreparedItem{}, err
	}
	return exportPreparedItem(entry)
}
func (r *Runtime) PrepareItems(run Run, call Call, args canvasruntime.RunBatchArgs, document json.RawMessage) ([]PreparedItem, int64, int, error) {
	if r == nil {
		return nil, 0, 0, ErrUnavailable
	}
	state, err := decodeState(run.Checkpoint)
	if err != nil {
		return nil, 0, 0, err
	}
	doc, err := object(document)
	if err != nil {
		return nil, 0, 0, err
	}
	state.Approval = nil
	state.AutoPreparedMedia = nil
	state.AutoPreparedCallHash = ""
	items, total, seconds, err := r.prepareBatchItems(run, state, call, args, doc)
	if err != nil {
		return nil, 0, 0, err
	}
	result := make([]PreparedItem, 0, len(items))
	for _, entry := range items {
		item, err := exportPreparedItem(entry)
		if err != nil {
			return nil, 0, 0, err
		}
		result = append(result, item)
	}
	return result, total, seconds, nil
}
func BatchConcurrency(policy platform.RuntimePolicySetting, args canvasruntime.RunBatchArgs) (int, int, int) {
	return batchConcurrency(policy, args)
}
