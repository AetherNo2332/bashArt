package mediaflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/canvascommand"
	"yingce/backend/internal/kernel"
)

// FacadeGeneration binds the existing media runtime to a command's owned effect
// view. All node writes and leases use its exact bound transaction.
type FacadeGeneration struct {
	Runtime        *Runtime
	Scope          runops.FacadeScope
	State          *runops.FacadeState
	ResolveBatch   func(Call) (canvasruntime.RunBatchArgs, json.RawMessage, error)
	SimulatedNode  func(Call) (string, error)
	RecordMutation func(Mutation) error
}

func (g *FacadeGeneration) prepare(call canvascommand.Call, ref *canvascommand.Call, submit bool) (canvasruntime.CanvasRunArgs, canvasruntime.RunBatchArgs, []batchPrepared, int64, int, error) {
	var empty canvasruntime.RunBatchArgs
	if g == nil || g.Runtime == nil || g.State == nil {
		return canvasruntime.CanvasRunArgs{}, empty, nil, 0, 0, ErrUnavailable
	}
	appCall := runops.FromFacadeCall(call)
	a, err := canvasruntime.CanvasRunArgsForCall(appCall)
	if err != nil {
		return a, empty, nil, 0, 0, err
	}
	state, err := decodeState(g.Scope.Checkpoint)
	if err != nil {
		return a, empty, nil, 0, 0, err
	}
	state.Approval = nil
	state.AutoPreparedMedia = nil
	state.AutoPreparedCallHash = ""
	run := Run{Identity: Identity{UserID: g.Scope.UserID, RunID: g.Scope.RunID}, CanvasID: g.Scope.CanvasID, Checkpoint: g.Scope.Checkpoint}
	if ref != nil {
		decl, err := canvasruntime.CanvasNewRunDeclaration(ref.Command)
		if err != nil {
			return a, empty, nil, 0, 0, err
		}
		var nodeID string
		if submit {
			nodeID, err = canvasruntime.CanvasGenerateTargetNodeID(call.Command)
		} else if g.SimulatedNode != nil {
			nodeID, err = g.SimulatedNode(runops.FromFacadeCall(*ref))
		} else {
			err = ErrUnavailable
		}
		if err != nil {
			return a, empty, nil, 0, 0, err
		}
		if submit {
			if _, err = g.Runtime.deps.Documents.ReadDocument(g.Scope.UserID, g.Scope.CanvasID); err != nil {
				return a, empty, nil, 0, 0, err
			}
		}
		entry, err := g.Runtime.prepareGenerateItem(run, state, appCall, 0, Args{Mode: decl.Mode, Prompt: decl.Prompt, Title: decl.Title, NodeID: nodeID})
		if err != nil {
			return a, empty, nil, 0, 0, err
		}
		args := canvasruntime.RunBatchArgs{Mode: decl.Mode, Concurrency: a.Concurrency, Canary: a.Canary, MaxRetries: a.MaxRetries}
		return a, args, []batchPrepared{entry}, entry.item.Amount, entry.plan.Args.Duration, nil
	}
	if g.ResolveBatch == nil {
		return a, empty, nil, 0, 0, ErrUnavailable
	}
	args, raw, err := g.ResolveBatch(appCall)
	if err != nil {
		return a, empty, nil, 0, 0, err
	}
	doc, err := object(raw)
	if err != nil {
		return a, empty, nil, 0, 0, err
	}
	items, total, seconds, err := g.Runtime.prepareBatchItems(run, state, appCall, args, doc)
	return a, args, items, total, seconds, err
}
func (g *FacadeGeneration) gate(args canvasruntime.RunBatchArgs, items []batchPrepared, total int64, seconds int, submit bool) error {
	if len(items) == 0 {
		return errors.New("run 没有可提交的节点")
	}
	limit, _, _ := batchConcurrency(g.Scope.Policy, args)
	if active, err := g.Runtime.deps.Billing.ActiveTasks(g.Scope.UserID); err == nil && active >= int64(limit) {
		action := "申请"
		if submit {
			action = "提交"
		}
		return kernel.BadAuthRequest(fmt.Sprintf("当前已有 %d 个任务在排队或运行，达到同时任务上限；请等它们完成后再%s批次", active, action))
	}
	state, err := decodeState(g.Scope.Checkpoint)
	if err != nil {
		return err
	}
	budget := state.Request.Budget
	// Validate cheap limits before billing IO, preserving the refusal and error order.
	facts := runops.GenerateBudget{Mode: args.Mode, Generations: state.Generations, MaxTasks: budget.MaxGenerationTasks, Items: len(items), VideoSeconds: state.VideoSeconds, MaxVideoSeconds: budget.MaxVideoSeconds, AddedSeconds: seconds}
	if err = runops.ValidateGenerateBudget(facts); err != nil {
		return err
	}
	orders, err := g.Runtime.deps.Billing.Orders(g.Scope.UserID, state.TaskIDs)
	if err != nil {
		return err
	}
	facts.Remaining = int64(math.Floor(budget.MaxCredits * float64(billing.CreditScale)))
	facts.Amount = total
	for _, order := range orders {
		facts.Remaining -= order.Amount
	}
	return runops.ValidateGenerateBudget(facts)
}
func (g *FacadeGeneration) batchID() string {
	return fmt.Sprintf("%s-%d-%d", g.Scope.RunID, g.Scope.Step, g.Scope.CallIndex)
}
func (g *FacadeGeneration) newBatch(a canvasruntime.CanvasRunArgs, items []batchPrepared, total int64) *batch {
	_, slots, retries := batchConcurrency(g.Scope.Policy, canvasruntime.RunBatchArgs{Concurrency: a.Concurrency, MaxRetries: a.MaxRetries, Canary: a.Canary})
	return &batch{ID: g.batchID(), CallID: g.Scope.Call.ID, Mode: items[0].plan.Args.Mode, ModelName: items[0].name, Phase: cloudAgentMediaBatchPhaseApproval, Concurrency: slots, Canary: a.Canary && len(items) > 1, MaxRetries: retries, CapMicrocredits: total * int64(1+retries)}
}
func (g *FacadeGeneration) PrepareGenerate(_ context.Context, _ canvascommand.Context, call canvascommand.Call, ref *canvascommand.Call) (canvascommand.GeneratePreview, error) {
	a, _, items, total, seconds, err := g.prepare(call, ref, false)
	if err != nil {
		return canvascommand.GeneratePreview{}, err
	}
	args := canvasruntime.RunBatchArgs{Mode: itemsMode(items), Concurrency: a.Concurrency, Canary: a.Canary, MaxRetries: a.MaxRetries}
	if err = g.gate(args, items, total, seconds, false); err != nil {
		return canvascommand.GeneratePreview{}, err
	}
	b := g.newBatch(a, items, total)
	facts := runops.GeneratePreviewFacts{Count: len(items), ModelName: b.ModelName, Concurrency: b.Concurrency, MaxRetries: b.MaxRetries, Canary: b.Canary, Amount: total}
	if len(items) > 0 {
		v := items[0].plan.Args
		facts.Size, facts.Quality, facts.ImageResolution, facts.Duration = v.Size, v.Quality, v.ImageResolution, v.Duration
	}
	return canvascommand.GeneratePreview{Details: runops.GeneratePreviewDetails(facts)}, nil
}
func itemsMode(items []batchPrepared) string {
	if len(items) > 0 {
		return items[0].plan.Args.Mode
	}
	return ""
}
func (g *FacadeGeneration) SubmitGenerate(_ context.Context, _ canvascommand.Context, call canvascommand.Call, ref *canvascommand.Call) (any, error) {
	a, args, items, total, seconds, err := g.prepare(call, ref, true)
	if err != nil {
		return nil, err
	}
	if err = g.gate(args, items, total, seconds, true); err != nil {
		return nil, err
	}
	b := g.newBatch(a, items, total)
	b.Phase = cloudAgentMediaBatchPhaseRunning
	if b.Canary {
		b.Phase = cloudAgentMediaBatchPhaseCanary
	}
	b.Items = make([]cloudAgentMediaBatchItem, 0, len(items))
	for _, entry := range items {
		b.Items = append(b.Items, entry.item)
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return nil, err
	}
	if len(raw) > cloudAgentMediaBatchStateLimit {
		return nil, canvasruntime.CanvasCommandError("command", "too_long", "本批条目的提示词合计过长，请拆成两批")
	}
	latest, err := g.createDrafts(items)
	if err != nil {
		return nil, err
	}
	g.State.MediaBatch = raw
	g.State.SnapshotHashes()["mediasnapshothash"] = mediaContentHash(latest)
	summary := runops.GenerateReceipt(b.Mode, b.ID, len(items), b.Canary)
	view, err := BatchSummary(raw, false)
	if err != nil {
		return nil, err
	}
	var value any
	if err = json.Unmarshal(view, &value); err != nil {
		return nil, err
	}
	return map[string]any{"output": summary, "summary": summary, "batchId": b.ID, "batch": value}, nil
}

// Override only mutation recording; every other operation keeps the original tx.
type facadeDraftTransaction struct {
	Transaction
	record func(Mutation) error
}

func (tx facadeDraftTransaction) RecordMutation(m Mutation) error {
	if tx.record == nil {
		return ErrUnavailable
	}
	return tx.record(m)
}
func (g *FacadeGeneration) createDrafts(items []batchPrepared) (map[string]any, error) {
	tx := g.Runtime.deps.BoundTransaction
	if missing(tx) || g.RecordMutation == nil {
		return nil, ErrUnavailable
	}
	bound := facadeDraftTransaction{tx, g.RecordMutation}
	ids := []string{}
	seen := map[string]bool{}
	for _, entry := range items {
		document, err := bound.Documents().ReadDocument(g.Scope.UserID, g.Scope.CanvasID)
		if err != nil {
			return nil, err
		}
		doc, err := object(document.Raw)
		if err != nil {
			return nil, err
		}
		entry.plan.Args.SnapshotHash = mediaContentHash(doc)
		if err = g.Runtime.CreateNode(bound, document, entry.plan, nil); err != nil {
			return nil, err
		}
		for _, id := range entry.item.ResourceIDs {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	if len(ids) > 0 {
		if err := bound.LeaseResources(g.Scope.UserID, g.Scope.RunID, g.batchID(), ids, time.Now().UTC().Add(cloudAgentMediaBatchLeaseLifetime)); err != nil {
			return nil, err
		}
	}
	// Publish the post-write snapshot only after all drafts and leases succeed.
	document, err := bound.Documents().ReadDocument(g.Scope.UserID, g.Scope.CanvasID)
	if err != nil {
		return nil, err
	}
	return object(document.Raw)
}

var _ canvascommand.GeneratePort = (*FacadeGeneration)(nil)
