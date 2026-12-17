package workerhttp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	agentapi "bashart/backend/capability/agent/api"
	"bashart/backend/capability/agent/snapshot"
	"bashart/backend/capability/agent/store"
)

const (
	// maxRecoveryPriorRuns is the documented cap on earlier terminal Runs a
	// continuation may replay. It is enforced without silent truncation: the
	// store is asked for two rows beyond the cap (current run plus one extra)
	// so a longer history is detected and fails closed.
	maxRecoveryPriorRuns  = 200
	recoveryRunFetchLimit = maxRecoveryPriorRuns + 2
	recoveryEventPageSize = 500
	// deniedNotExecutedText mirrors the worker's notExecutedText("denied")
	// placeholder for calls after a denied call in the same ordered batch.
	deniedNotExecutedText = "Tool call was not executed because an earlier tool call was denied."
)

// priorToolBatch mirrors the tool_batch event payload persisted by the tool
// runner, keeping only the fields needed to rebuild recovery entries. Result
// is kept as raw JSON so every content part (text, json, asset references and
// any future metadata) is preserved exactly as it was persisted.
type priorToolBatch struct {
	BatchID string          `json:"batch_id"`
	StepID  string          `json:"step_id"`
	Calls   []priorToolCall `json:"calls"`
}

type priorToolCall struct {
	CallID   string          `json:"call_id"`
	Name     string          `json:"name"`
	Args     json.RawMessage `json:"args"`
	Decision string          `json:"decision"`
	Done     bool            `json:"done"`
	Result   json.RawMessage `json:"result"`
}

// terminalFact is the durable terminal event payload used when rebuilding the
// final assistant text of a prior terminal run.
type terminalFact struct {
	Status    string `json:"status"`
	FinalText string `json:"final_text"`
}

type scannedCall struct {
	CallID string
	Name   string
}

// scannedStep is one model-step output reconstructed from confirmed worker
// events in event order: the step's text_delta events followed by its
// tool_call events.
type scannedStep struct {
	text    string
	hasText bool
	calls   []scannedCall
}

// runScan is the durable evidence of one Run: confirmed worker events, durable
// tool batch states, and the terminal event (if any).
type runScan struct {
	steps      []*scannedStep
	batches    map[string]*priorToolBatch
	batchOrder []string
	terminal   *terminalFact
	sawWorker  bool
	sawBatch   bool
}

// buildRecovery reconstructs the confirmed prior branch of a continuation
// from durable store state. Every prior run must already be terminal: a
// non-terminal prior run means the queue/active-run invariant is broken and
// continuation must fail closed instead of guessing a branch. The new Run's
// own confirmation watermark starts at 0; per-Run sequences are never mixed.
func (d *Dispatcher) buildRecovery(ctx context.Context, run store.Run) (*snapshot.RecoveryInput, error) {
	return buildContinuationRecovery(ctx, d.deps.Store, run)
}

func buildContinuationRecovery(ctx context.Context, st *store.S, run store.Run) (*snapshot.RecoveryInput, error) {
	if run.ID == "" {
		return nil, fmt.Errorf("%w: continuation run id is required", agentapi.ErrRecoveryUnavailable)
	}
	// Fetch one row past the cap so a longer history is detected, never
	// silently truncated by the store's LIMIT.
	prior, err := st.ListSessionRunsForRecovery(ctx, run.UserID, run.SessionID, recoveryRunFetchLimit)
	if err != nil {
		return nil, fmt.Errorf("%w: list session runs: %v", agentapi.ErrRecoveryUnavailable, err)
	}
	// Newest first -> rebuild chronologically, excluding the run being built
	// (a queued continuation may already be persisted while it is verified).
	ordered := make([]store.Run, 0, len(prior))
	for i := len(prior) - 1; i >= 0; i-- {
		if prior[i].ID == run.ID {
			continue
		}
		ordered = append(ordered, prior[i])
	}
	if len(ordered) == 0 {
		return nil, nil
	}
	priorCount := len(ordered)
	if priorCount > maxRecoveryPriorRuns {
		return nil, fmt.Errorf("%w: session has %d prior runs, exceeding the recovery rebuild limit of %d; history cannot be truncated",
			agentapi.ErrRecoveryUnavailable, priorCount, maxRecoveryPriorRuns)
	}

	entries := make([]snapshot.RecoveryEntry, 0, 64)
	injected := make([]string, 0, priorCount)
	var checkpoint *snapshot.RecoveryCheckpoint
	assistantCount := 0
	// assignIDs gives the appended entries the ledger ids the snapshot
	// projector will emit (e_1..e_n in order) and chains their parents, so a
	// checkpoint index can be resolved to a real entry id and Build receives
	// ids that are final.
	assignIDs := func(from int) {
		for i := from; i < len(entries); i++ {
			entries[i].ID = fmt.Sprintf("e_%d", i+1)
			if i == 0 {
				entries[i].ParentID = nil
				continue
			}
			parent := entries[i-1].ID
			entries[i].ParentID = &parent
		}
	}

	for _, pr := range ordered {
		if pr.Status != "succeeded" && pr.Status != "failed" && pr.Status != "canceled" {
			return nil, fmt.Errorf("%w: prior run %s is not terminal (%s)", agentapi.ErrRecoveryUnavailable, pr.ID, pr.Status)
		}
		msg, err := st.GetMessage(ctx, pr.UserID, pr.MessageID)
		if err != nil {
			return nil, fmt.Errorf("%w: prior run %s message: %v", agentapi.ErrRecoveryUnavailable, pr.ID, err)
		}
		if strings.TrimSpace(msg.Text) == "" {
			return nil, fmt.Errorf("%w: prior run %s has an empty user message", agentapi.ErrRecoveryUnavailable, pr.ID)
		}
		userEntry := snapshot.RecoveryEntry{
			RunID: pr.ID, Role: "user", MessageID: msg.ID,
			Content: []snapshot.RecoveryPart{{Type: "text", Text: msg.Text}},
		}
		from := len(entries)
		entries = append(entries, userEntry)
		injected = append(injected, msg.ID)

		progress, nextAssistant, err := buildRunProgress(ctx, st, pr, assistantCount, progressPrior)
		if err != nil {
			return nil, err
		}
		entries = append(entries, progress...)
		assignIDs(from)
		assistantCount = nextAssistant

		cp, ok, err := st.GetRunCheckpoint(ctx, pr.UserID, pr.ID)
		if err != nil {
			return nil, fmt.Errorf("%w: prior run %s checkpoint: %v", agentapi.ErrRecoveryUnavailable, pr.ID, err)
		}
		if ok {
			through, err := resolvePriorCheckpoint(cp, pr, entries)
			if err != nil {
				return nil, err
			}
			// Cross-run rebase: the carried checkpoint is confirmed as of the
			// new snapshot's watermark (0), because the continuation Run's own
			// event sequence starts at 0 and is independent of prior Runs.
			checkpoint = &snapshot.RecoveryCheckpoint{
				ID: cp.CheckpointID, Summary: cp.Summary, ThroughEntryID: through, ConfirmedSeq: 0,
			}
		}
	}
	return &snapshot.RecoveryInput{
		Entries: entries, InjectedMessageIDs: injected, Checkpoint: checkpoint, ConfirmedSeq: 0,
	}, nil
}

// resolvePriorCheckpoint validates one prior Run's durable checkpoint and maps
// its index-based through token to a real entry id of the rebuilt ledger. A
// checkpoint that cannot be matched (bad id/summary, out-of-range index,
// dangling through entry, or a confirmed sequence not bound to that Run) is a
// corrupt recovery source and fails closed: it is never silently skipped.
func resolvePriorCheckpoint(cp store.RunCheckpoint, pr store.Run, entries []snapshot.RecoveryEntry) (string, error) {
	if strings.TrimSpace(cp.CheckpointID) == "" || strings.TrimSpace(cp.Summary) == "" {
		return "", fmt.Errorf("%w: prior run %s checkpoint has no id or summary", agentapi.ErrRecoveryUnavailable, pr.ID)
	}
	if cp.ConfirmedSeq < 0 || cp.ConfirmedSeq > pr.ConfirmedSeq {
		return "", fmt.Errorf("%w: prior run %s checkpoint confirmed seq %d is not bound to the run's confirmed position %d",
			agentapi.ErrRecoveryUnavailable, pr.ID, cp.ConfirmedSeq, pr.ConfirmedSeq)
	}
	through := strings.TrimSpace(cp.ThroughEntry)
	if through == "" {
		return "", fmt.Errorf("%w: prior run %s checkpoint has no through entry", agentapi.ErrRecoveryUnavailable, pr.ID)
	}
	if strings.HasPrefix(through, "index:") {
		n, err := strconv.Atoi(strings.TrimPrefix(through, "index:"))
		if err != nil || n < 0 || n >= len(entries) {
			return "", fmt.Errorf("%w: prior run %s checkpoint through %q is outside the rebuilt recovery ledger", agentapi.ErrRecoveryUnavailable, pr.ID, through)
		}
		through = entries[n].ID
	}
	if !recoveryEntryExists(entries, through) {
		return "", fmt.Errorf("%w: prior run %s checkpoint through entry %q is not on the active branch", agentapi.ErrRecoveryUnavailable, pr.ID, through)
	}
	return through, nil
}

// buildTakeoverSnapshot projects the same-Run takeover view over the stored
// frozen initial snapshot. The stored snapshot itself is never mutated: the
// view is a pure projection of the frozen definition/tools/model/scope/owner
// plus this Run's current durable position (confirmed worker events, tool
// batch states, receipt journal, checkpoint). With no confirmed progress the
// stored initial snapshot is returned unchanged so a fresh worker injects the
// input exactly as before.
func buildTakeoverSnapshot(ctx context.Context, st *store.S, run store.Run, stored []byte) ([]byte, error) {
	if strings.TrimSpace(run.ID) == "" {
		return nil, fmt.Errorf("%w: takeover run id and message id are required", agentapi.ErrRecoveryUnavailable)
	}
	scan, err := scanRunState(ctx, st, run)
	if err != nil {
		return nil, err
	}
	if scan.terminal != nil {
		return nil, fmt.Errorf("%w: non-terminal run %s has a durable terminal event", agentapi.ErrRecoveryUnavailable, run.ID)
	}
	cp, cpOK, err := st.GetRunCheckpoint(ctx, run.UserID, run.ID)
	if err != nil {
		return nil, fmt.Errorf("%w: run %s checkpoint: %v", agentapi.ErrRecoveryUnavailable, run.ID, err)
	}
	evidence := scan.sawWorker || scan.sawBatch || len(scan.batches) > 0 || cpOK
	if !evidence {
		// No durably confirmed progress yet: the stored initial snapshot is the
		// view a fresh worker must read, even for legacy minimal snapshots.
		return stored, nil
	}
	if strings.TrimSpace(run.MessageID) == "" {
		return nil, fmt.Errorf("%w: takeover run id and message id are required", agentapi.ErrRecoveryUnavailable)
	}
	baseAssistants, err := storedRecoveryAssistantCount(stored)
	if err != nil {
		return nil, err
	}
	progress, nextAssistants, err := buildRunProgress(ctx, st, run, baseAssistants, progressTakeover)
	if err != nil {
		return nil, err
	}
	_ = nextAssistants
	watermark := run.ConfirmedSeq
	var checkpoint *snapshot.RecoveryCheckpoint
	if cpOK {
		if strings.TrimSpace(cp.CheckpointID) == "" || strings.TrimSpace(cp.Summary) == "" || strings.TrimSpace(cp.ThroughEntry) == "" {
			return nil, fmt.Errorf("%w: run %s checkpoint is incomplete", agentapi.ErrRecoveryUnavailable, run.ID)
		}
		if cp.ConfirmedSeq < 0 {
			return nil, fmt.Errorf("%w: run %s checkpoint confirmed seq %d is invalid", agentapi.ErrRecoveryUnavailable, run.ID, cp.ConfirmedSeq)
		}
		// Same-Run checkpoint: its confirmed sequence must be bound to this
		// Run's confirmed position. A checkpoint ahead of it is corrupt (or a
		// concurrent takeover advanced the run); fail closed rather than
		// silently using an incoherent watermark.
		if cp.ConfirmedSeq > watermark {
			return nil, fmt.Errorf("%w: run %s checkpoint confirmed seq %d is ahead of the run's confirmed position %d",
				agentapi.ErrRecoveryUnavailable, run.ID, cp.ConfirmedSeq, watermark)
		}
		checkpoint = &snapshot.RecoveryCheckpoint{
			ID: cp.CheckpointID, Summary: cp.Summary, ThroughEntryID: cp.ThroughEntry, ConfirmedSeq: cp.ConfirmedSeq,
		}
	}
	projector, err := snapshot.New(snapshot.Deps{})
	if err != nil {
		return nil, err
	}
	view, err := projector.Takeover(snapshot.TakeoverInput{
		Stored: stored, RunID: run.ID, SessionID: run.SessionID, OwnerUserID: run.UserID,
		MessageID: run.MessageID, Progress: progress, Injected: true,
		Checkpoint: checkpoint, ConfirmedSeq: watermark,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: same-run takeover projection: %v", agentapi.ErrRecoveryUnavailable, err)
	}
	return view, nil
}

// storedRecoveryAssistantCount counts the assistant entries of the frozen
// stored snapshot. It is the worker's first model-step index (assistant turns
// already on the active branch) and therefore the base for deterministic step
// and batch ids in this Run.
func storedRecoveryAssistantCount(stored []byte) (int, error) {
	var doc struct {
		Recovery *struct {
			Entries []struct {
				Role string `json:"role"`
			} `json:"entries"`
		} `json:"recovery"`
	}
	if err := json.Unmarshal(stored, &doc); err != nil || doc.Recovery == nil {
		return 0, fmt.Errorf("%w: stored snapshot has no readable recovery ledger", agentapi.ErrRecoveryUnavailable)
	}
	n := 0
	for _, e := range doc.Recovery.Entries {
		if e.Role == "assistant" {
			n++
		}
	}
	return n, nil
}

// progressMode selects the meaning of uncompleted tool calls.
type progressMode int

const (
	// progressTakeover is a same-Run takeover of a non-terminal Run: an
	// uncompleted call stays pending in the ledger so the same Run resumes its
	// durable batch (completed calls and receipts are never replayed).
	progressTakeover progressMode = iota
	// progressPrior is a terminal prior Run inside a continuation: a new Run
	// must never resume that Run's unfinished tool calls. Uncompleted calls are
	// closed with honest error results derived from the receipt state.
	progressPrior
)

// buildRunProgress rebuilds the assistant/tool entries of one Run from its
// durable state. baseAssistant is the number of assistant entries already on
// the active branch before this Run's progress (used to derive the stable
// step/batch ids of the current Run). It returns the rebuilt entries and the
// assistant count after them.
func buildRunProgress(ctx context.Context, st *store.S, run store.Run, baseAssistant int, mode progressMode) ([]snapshot.RecoveryEntry, int, error) {
	scan, err := scanRunState(ctx, st, run)
	if err != nil {
		return nil, baseAssistant, err
	}
	receipts, err := loadRunReceipts(ctx, st, run)
	if err != nil {
		return nil, baseAssistant, err
	}

	descs, err := bindProgressSteps(run, scan, baseAssistant, mode)
	if err != nil {
		return nil, baseAssistant, err
	}

	entries := make([]snapshot.RecoveryEntry, 0, len(descs)*2+2)
	for _, d := range descs {
		assistant := snapshot.RecoveryEntry{RunID: run.ID, Role: "assistant"}
		if d.text != "" {
			assistant.Content = []snapshot.RecoveryPart{{Type: "text", Text: d.text}}
		}
		calls := d.calls
		if d.batch != nil {
			calls = make([]scannedCall, 0, len(d.batch.Calls))
			for _, c := range d.batch.Calls {
				calls = append(calls, scannedCall{CallID: c.CallID, Name: c.Name})
			}
		}
		for _, c := range calls {
			receiptID := ""
			if rc, ok := receipts[c.CallID]; ok {
				receiptID = rc.OperationKey
			}
			args := json.RawMessage(`{}`)
			if d.batch != nil {
				raw := bytes.TrimSpace(batchCallArgs(d.batch, c.CallID))
				if len(raw) > 0 {
					var probe map[string]any
					if err := json.Unmarshal(raw, &probe); err != nil || probe == nil {
						return nil, baseAssistant, fmt.Errorf("%w: run %s tool call %s has invalid persisted args", agentapi.ErrRecoveryUnavailable, run.ID, c.CallID)
					}
					args = raw
				}
			}
			assistant.ToolCalls = append(assistant.ToolCalls, snapshot.RecoveryToolCall{
				CallID: c.CallID, Name: c.Name, Args: args, ReceiptID: receiptID,
			})
		}
		entries = append(entries, assistant)

		if d.batch == nil {
			continue
		}
		// unresolvedSeen tracks the ordered-prefix invariant: a completed result
		// can only follow completed results.
		unresolvedSeen := false
		// deniedStop is set once a completed call reports status "denied". Go's
		// ToolAdvance stops a batch at a denied call (never executing later
		// calls). The worker already showed those later calls as "not executed
		// because an earlier tool call was denied"; projecting the same honest
		// error entries keeps a takeover from resuming and executing them.
		deniedStop := false
		for _, c := range d.batch.Calls {
			receipt, hasReceipt := receipts[c.CallID]
			resultRaw, completed, err := reconciledCallResult(run, c, receipt, hasReceipt)
			if err != nil {
				return nil, baseAssistant, err
			}
			if !completed {
				unresolvedSeen = true
				switch {
				case deniedStop:
					// Never executed because an earlier call in the batch was
					// denied; the batch is terminally stopped there.
					entries = append(entries, snapshot.RecoveryEntry{
						RunID: run.ID, Role: "tool", ToolCallID: c.CallID, Name: c.Name, IsError: true,
						Content:   []snapshot.RecoveryPart{{Type: "text", Text: deniedNotExecutedText}},
						ReceiptID: receiptIDOf(receipt, hasReceipt),
					})
				case mode == progressPrior:
					// Terminal prior Run: close the call with an honest error
					// entry so a continuation can never treat it as pending.
					message := "tool call was not executed before the prior run ended"
					if hasReceipt && receipt.Status == "intent" {
						message = "tool call outcome is unknown; the prior run ended before its result was confirmed"
					}
					entries = append(entries, snapshot.RecoveryEntry{
						RunID: run.ID, Role: "tool", ToolCallID: c.CallID, Name: c.Name, IsError: true,
						Content:   []snapshot.RecoveryPart{{Type: "text", Text: message}},
						ReceiptID: receiptIDOf(receipt, hasReceipt),
					})
				}
				// Takeover mode without a denied stop leaves the call pending so
				// the same Run resumes its durable batch (and an intent receipt
				// is never treated as a result or re-dispatched).
				continue
			}
			if unresolvedSeen {
				// Results are durable only as an ordered prefix of the batch;
				// a completed call after an unresolved one means the batch
				// state cannot be reconstructed faithfully.
				return nil, baseAssistant, fmt.Errorf("%w: run %s has a completed tool result after an uncompleted call in batch %s", agentapi.ErrRecoveryUnavailable, run.ID, d.batch.BatchID)
			}
			parts, isError, status, err := recoveryPartsOfResult(run, c, resultRaw)
			if err != nil {
				return nil, baseAssistant, err
			}
			entries = append(entries, snapshot.RecoveryEntry{
				RunID: run.ID, Role: "tool", ToolCallID: c.CallID, Name: c.Name, IsError: isError,
				Content: parts, ReceiptID: receiptIDOf(receipt, hasReceipt),
			})
			if status == "denied" {
				deniedStop = true
			}
		}
	}
	// A terminal Run's final assistant text is the terminal event's final_text.
	// If the final model step already confirmed the same text_delta, the
	// progress entry above is the authoritative one and no duplicate is added.
	if mode == progressPrior && scan.terminal != nil && run.Status == "succeeded" {
		finalText := scan.terminal.FinalText
		if strings.TrimSpace(finalText) != "" {
			duplicate := false
			if len(entries) > 0 {
				last := entries[len(entries)-1]
				if last.Role == "assistant" && len(last.ToolCalls) == 0 && recoveryTextOf(last.Content) == finalText {
					duplicate = true
				}
			}
			if !duplicate {
				entries = append(entries, snapshot.RecoveryEntry{
					RunID: run.ID, Role: "assistant",
					Content: []snapshot.RecoveryPart{{Type: "text", Text: finalText}},
				})
			}
		}
	}
	return entries, baseAssistant + len(descs), nil
}

// progressDesc is one reconstructed assistant turn (a model step), optionally
// bound to its durable tool batch state.
type progressDesc struct {
	stepIndex int
	text      string
	calls     []scannedCall
	batch     *priorToolBatch
}

// bindProgressSteps associates scanned model steps with durable tool batches.
// For a same-Run takeover the batch is bound by the deterministic step/batch
// id the worker uses (derived from the assistant index) and every confirmed
// tool_call must have its durable batch state; missing args fail closed rather
// than guessing. For a prior terminal Run batches are matched by their call
// list and never contribute pending calls.
func bindProgressSteps(run store.Run, scan *runScan, baseAssistant int, mode progressMode) ([]*progressDesc, error) {
	descs := make([]*progressDesc, 0, len(scan.steps))
	for i, s := range scan.steps {
		descs = append(descs, &progressDesc{stepIndex: baseAssistant + i, text: s.text, calls: s.calls})
	}
	used := map[string]bool{}
	if mode == progressTakeover {
		for i, d := range descs {
			stepID := recoveryStepID(run.ID, d.stepIndex)
			batchID := recoveryBatchID(run.ID, stepID)
			b, ok := scan.batches[batchID]
			if !ok {
				if len(d.calls) > 0 {
					return nil, fmt.Errorf("%w: run %s model step %d has confirmed tool calls but no durable tool batch state; its arguments are not recoverable and it must not be replayed",
						agentapi.ErrRecoveryUnavailable, run.ID, d.stepIndex)
				}
				continue
			}
			if b.StepID != stepID || len(b.Calls) != len(d.calls) {
				return nil, fmt.Errorf("%w: run %s tool batch %s does not match model step %d", agentapi.ErrRecoveryUnavailable, run.ID, b.BatchID, d.stepIndex)
			}
			for j := range d.calls {
				if b.Calls[j].CallID != d.calls[j].CallID || b.Calls[j].Name != d.calls[j].Name {
					return nil, fmt.Errorf("%w: run %s tool batch %s call %d does not match the confirmed model step events", agentapi.ErrRecoveryUnavailable, run.ID, b.BatchID, j)
				}
			}
			descs[i].batch = b
			used[b.BatchID] = true
		}
		// Any remaining durable batch must also map to a model-step index. A
		// batch that does not line up with the confirmed event order means the
		// ledger cannot be reconstructed faithfully.
		for _, batchID := range scan.batchOrder {
			if used[batchID] {
				continue
			}
			b := scan.batches[batchID]
			found := -1
			for k := baseAssistant; k < baseAssistant+len(descs)+len(scan.batchOrder)+1; k++ {
				if recoveryBatchID(run.ID, recoveryStepID(run.ID, k)) == b.BatchID {
					found = k
					break
				}
			}
			if found < 0 {
				return nil, fmt.Errorf("%w: run %s tool batch %s does not belong to any reconstructed model step", agentapi.ErrRecoveryUnavailable, run.ID, batchID)
			}
			if found-baseAssistant < len(descs) {
				return nil, fmt.Errorf("%w: run %s tool batch %s is out of order with the confirmed model-step events", agentapi.ErrRecoveryUnavailable, run.ID, batchID)
			}
			calls := make([]scannedCall, 0, len(b.Calls))
			for _, c := range b.Calls {
				calls = append(calls, scannedCall{CallID: c.CallID, Name: c.Name})
			}
			descs = append(descs, &progressDesc{stepIndex: found, text: "", calls: calls, batch: b})
			used[batchID] = true
		}
		sort.SliceStable(descs, func(i, j int) bool { return descs[i].stepIndex < descs[j].stepIndex })
		for i, d := range descs {
			if d.stepIndex != baseAssistant+i {
				return nil, fmt.Errorf("%w: run %s model-step index %d is not contiguous from %d", agentapi.ErrRecoveryUnavailable, run.ID, d.stepIndex, baseAssistant)
			}
		}
		return descs, nil
	}

	// Prior terminal Run: bind by the deterministic step/batch id the worker
	// derives from the assistant index first, then by call list; unmatched
	// confirmed tool_call events were never dispatched (no durable batch means
	// no toolBatch call and no side effect) and are dropped without fabricated
	// call args.
	kept := descs[:0]
	for _, d := range descs {
		if len(d.calls) > 0 {
			wantBatch := recoveryBatchID(run.ID, recoveryStepID(run.ID, d.stepIndex))
			if b, ok := scan.batches[wantBatch]; ok && !used[wantBatch] && sameCalls(d.calls, b.Calls) {
				d.batch = b
				used[wantBatch] = true
			}
			for _, batchID := range scan.batchOrder {
				if used[batchID] || d.batch != nil {
					continue
				}
				b := scan.batches[batchID]
				if !sameCalls(d.calls, b.Calls) {
					continue
				}
				d.batch = b
				used[batchID] = true
				break
			}
			if d.batch == nil {
				if d.text == "" {
					continue
				}
				d.calls = nil
			}
		}
		kept = append(kept, d)
	}
	for _, batchID := range scan.batchOrder {
		if used[batchID] {
			continue
		}
		b := scan.batches[batchID]
		calls := make([]scannedCall, 0, len(b.Calls))
		for _, c := range b.Calls {
			calls = append(calls, scannedCall{CallID: c.CallID, Name: c.Name})
		}
		kept = append(kept, &progressDesc{text: "", calls: calls, batch: b})
	}
	for i, d := range kept {
		d.stepIndex = baseAssistant + i
	}
	return kept, nil
}

func sameCalls(scanned []scannedCall, persisted []priorToolCall) bool {
	if len(scanned) != len(persisted) {
		return false
	}
	for i := range scanned {
		if scanned[i].CallID != persisted[i].CallID || scanned[i].Name != persisted[i].Name {
			return false
		}
	}
	return true
}

func batchCallArgs(b *priorToolBatch, callID string) json.RawMessage {
	for _, c := range b.Calls {
		if c.CallID == callID {
			return c.Args
		}
	}
	return nil
}

// scanRunState reads one Run's durable events in sequence order and validates
// their shape. Only rows of this Run are read (the store filters by run_id and
// owner). It rebuilds model-step text/tool_call groups and records the latest
// durable state of each tool batch.
func scanRunState(ctx context.Context, st *store.S, run store.Run) (*runScan, error) {
	scan := &runScan{batches: map[string]*priorToolBatch{}}
	var open *scannedStep
	closed := true
	after := int64(0)
	for {
		events, err := st.ListRunEventsAfter(ctx, run.UserID, run.ID, after, recoveryEventPageSize)
		if err != nil {
			return nil, fmt.Errorf("%w: run %s events: %v", agentapi.ErrRecoveryUnavailable, run.ID, err)
		}
		if len(events) == 0 {
			break
		}
		for _, ev := range events {
			if ev.Seq <= after {
				return nil, fmt.Errorf("%w: run %s event sequence is not strictly increasing at %d", agentapi.ErrRecoveryUnavailable, run.ID, ev.Seq)
			}
			if ev.RunID != "" && ev.RunID != run.ID {
				return nil, fmt.Errorf("%w: event %d of run %s belongs to run %s", agentapi.ErrRecoveryUnavailable, ev.Seq, run.ID, ev.RunID)
			}
			after = ev.Seq
			switch ev.Kind {
			case "text_delta":
				var we store.WorkerEvent
				if err := json.Unmarshal([]byte(ev.PayloadJSON), &we); err != nil || (we.Kind != "" && we.Kind != "text_delta") {
					return nil, fmt.Errorf("%w: run %s has a corrupt text_delta event at seq %d", agentapi.ErrRecoveryUnavailable, run.ID, ev.Seq)
				}
				scan.sawWorker = true
				if open == nil || closed || open.hasText {
					open = &scannedStep{}
					scan.steps = append(scan.steps, open)
					closed = false
				}
				open.text += we.Text
				open.hasText = open.hasText || we.Text != ""
			case "tool_call":
				var we store.WorkerEvent
				if err := json.Unmarshal([]byte(ev.PayloadJSON), &we); err != nil || (we.Kind != "" && we.Kind != "tool_call") ||
					strings.TrimSpace(we.CallID) == "" || strings.TrimSpace(we.Name) == "" {
					return nil, fmt.Errorf("%w: run %s has a corrupt tool_call event at seq %d", agentapi.ErrRecoveryUnavailable, run.ID, ev.Seq)
				}
				scan.sawWorker = true
				if open == nil || closed {
					open = &scannedStep{}
					scan.steps = append(scan.steps, open)
					closed = false
				}
				open.calls = append(open.calls, scannedCall{CallID: we.CallID, Name: we.Name})
			case "tool_result", "status":
				var we store.WorkerEvent
				if err := json.Unmarshal([]byte(ev.PayloadJSON), &we); err != nil || (we.Kind != "" && we.Kind != ev.Kind) {
					return nil, fmt.Errorf("%w: run %s has a corrupt %s event at seq %d", agentapi.ErrRecoveryUnavailable, run.ID, ev.Kind, ev.Seq)
				}
				scan.sawWorker = true
				open = nil
				closed = true
			case "tool_batch":
				var b priorToolBatch
				if err := json.Unmarshal([]byte(ev.PayloadJSON), &b); err != nil ||
					strings.TrimSpace(b.BatchID) == "" || strings.TrimSpace(b.StepID) == "" || len(b.Calls) == 0 {
					return nil, fmt.Errorf("%w: run %s has a corrupt tool batch event at seq %d", agentapi.ErrRecoveryUnavailable, run.ID, ev.Seq)
				}
				seenCall := map[string]bool{}
				for _, c := range b.Calls {
					if strings.TrimSpace(c.CallID) == "" || strings.TrimSpace(c.Name) == "" || seenCall[c.CallID] {
						return nil, fmt.Errorf("%w: run %s tool batch %s has an invalid call list", agentapi.ErrRecoveryUnavailable, run.ID, b.BatchID)
					}
					seenCall[c.CallID] = true
				}
				if _, exists := scan.batches[b.BatchID]; !exists {
					scan.batchOrder = append(scan.batchOrder, b.BatchID)
				}
				copyB := b
				scan.batches[b.BatchID] = &copyB
				scan.sawBatch = true
				open = nil
				closed = true
			case "checkpoint", "control_task":
				open = nil
				closed = true
			case "terminal":
				var tf terminalFact
				if err := json.Unmarshal([]byte(ev.PayloadJSON), &tf); err != nil {
					return nil, fmt.Errorf("%w: run %s has a corrupt terminal event at seq %d", agentapi.ErrRecoveryUnavailable, run.ID, ev.Seq)
				}
				scan.terminal = &tf
				open = nil
				closed = true
			}
		}
	}
	return scan, nil
}

// loadRunReceipts reads the Run's receipt journal indexed by call id. A
// duplicate call id in the journal is corrupt (the schema forbids it).
func loadRunReceipts(ctx context.Context, st *store.S, run store.Run) (map[string]store.Receipt, error) {
	rows, err := st.ListRunReceipts(ctx, run.UserID, run.ID)
	if err != nil {
		return nil, fmt.Errorf("%w: run %s receipts: %v", agentapi.ErrRecoveryUnavailable, run.ID, err)
	}
	out := make(map[string]store.Receipt, len(rows))
	for _, r := range rows {
		if r.RunID != "" && r.RunID != run.ID {
			return nil, fmt.Errorf("%w: receipt %s of run %s leaked into run %s", agentapi.ErrRecoveryUnavailable, r.OperationKey, r.RunID, run.ID)
		}
		if strings.TrimSpace(r.CallID) == "" {
			return nil, fmt.Errorf("%w: run %s receipt %s has no call id", agentapi.ErrRecoveryUnavailable, run.ID, r.OperationKey)
		}
		if _, dup := out[r.CallID]; dup {
			return nil, fmt.Errorf("%w: run %s has two receipts for call %s", agentapi.ErrRecoveryUnavailable, run.ID, r.CallID)
		}
		out[r.CallID] = r
	}
	return out, nil
}

func receiptIDOf(r store.Receipt, ok bool) string {
	if !ok {
		return ""
	}
	return r.OperationKey
}

// reconciledCallResult decides whether one batch call has a confirmed result.
// The batch state's done+result is authoritative; a crash between completing
// the receipt and saving the batch state is reconciled from the terminal
// (succeeded/failed) receipt's stored result. An intent receipt is an unknown
// outcome and stays pending (never treated as a result).
func reconciledCallResult(run store.Run, call priorToolCall, receipt store.Receipt, hasReceipt bool) (json.RawMessage, bool, error) {
	raw := bytes.TrimSpace(call.Result)
	hasResult := len(raw) > 0 && !bytes.Equal(raw, []byte("null"))
	if call.Done {
		if !hasResult {
			return nil, false, fmt.Errorf("%w: run %s call %s is marked done without a result", agentapi.ErrRecoveryUnavailable, run.ID, call.CallID)
		}
		return raw, true, nil
	}
	if hasResult {
		return nil, false, fmt.Errorf("%w: run %s call %s has a result but is not marked done", agentapi.ErrRecoveryUnavailable, run.ID, call.CallID)
	}
	if hasReceipt {
		switch receipt.Status {
		case "succeeded", "failed":
			stored := bytes.TrimSpace([]byte(receipt.ResultJSON))
			if len(stored) == 0 || bytes.Equal(stored, []byte("null")) {
				return nil, false, fmt.Errorf("%w: run %s call %s has a terminal receipt without a stored result", agentapi.ErrRecoveryUnavailable, run.ID, call.CallID)
			}
			return stored, true, nil
		case "intent", "":
			return nil, false, nil
		default:
			return nil, false, fmt.Errorf("%w: run %s call %s has an unknown receipt status %q", agentapi.ErrRecoveryUnavailable, run.ID, call.CallID, receipt.Status)
		}
	}
	return nil, false, nil
}

// persistedToolResult is the minimal, forward-compatible view of one persisted
// workerhttp.ToolResult JSON. Unknown fields are ignored; content parts are
// inspected individually so text, json and asset references are all preserved.
type persistedToolResult struct {
	CallID  string            `json:"call_id"`
	Status  string            `json:"status"`
	Content []json.RawMessage `json:"content"`
	Error   *struct {
		Class     string `json:"class"`
		Message   string `json:"message"`
		Retryable bool   `json:"retryable"`
	} `json:"error"`
}

// recoveryPartsOfResult converts a persisted ToolResult into ordered recovery
// content parts and whether the entry is an error. All text (including "json"
// payloads) is kept verbatim; asset references are kept as pinned
// {ref,version,kind} parts. A non-text part that lacks the pinned metadata
// fails closed instead of being dropped or converted into a guessed URL.
func recoveryPartsOfResult(run store.Run, call priorToolCall, raw json.RawMessage) ([]snapshot.RecoveryPart, bool, string, error) {
	var res persistedToolResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, false, "", fmt.Errorf("%w: run %s call %s tool result is not valid json", agentapi.ErrRecoveryUnavailable, run.ID, call.CallID)
	}
	if res.CallID != "" && res.CallID != call.CallID {
		return nil, false, "", fmt.Errorf("%w: run %s call %s tool result belongs to call %s", agentapi.ErrRecoveryUnavailable, run.ID, call.CallID, res.CallID)
	}
	switch res.Status {
	case "ok", "error", "denied":
	default:
		return nil, false, "", fmt.Errorf("%w: run %s call %s has an unconfirmed tool result status %q", agentapi.ErrRecoveryUnavailable, run.ID, call.CallID, res.Status)
	}
	parts := make([]snapshot.RecoveryPart, 0, len(res.Content))
	for i, item := range res.Content {
		converted, err := recoveryPartOfContent(item)
		if err != nil {
			return nil, false, "", fmt.Errorf("%w: run %s call %s content[%d]: %v", agentapi.ErrRecoveryUnavailable, run.ID, call.CallID, i, err)
		}
		parts = append(parts, converted...)
	}
	if len(parts) == 0 && res.Error != nil && strings.TrimSpace(res.Error.Message) != "" {
		parts = append(parts, snapshot.RecoveryPart{Type: "text", Text: res.Error.Message})
	}
	isError := res.Status != "ok" || res.Error != nil
	return parts, isError, res.Status, nil
}

// recoveryPartOfContent projects one persisted tool-result content part.
// Tool results carry {kind,text,ref}; canonical recovery assets carry
// {type:"asset",ref,version,kind,mime_type?,alt?} and may additionally expose
// version/mime_type/alt on a {kind,ref} part. Text is preserved for any
// text-bearing kind ("text", "json", ...). A ref without a pinned version or a
// non-text part without canonical asset metadata is an error: content is never
// silently dropped.
func recoveryPartOfContent(raw json.RawMessage) ([]snapshot.RecoveryPart, error) {
	var p struct {
		Type     string `json:"type"`
		Kind     string `json:"kind"`
		Text     string `json:"text"`
		Ref      string `json:"ref"`
		Version  string `json:"version"`
		MimeType string `json:"mime_type"`
		Alt      string `json:"alt"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("content part is not a json object")
	}
	kind := strings.TrimSpace(p.Kind)
	ref := strings.TrimSpace(p.Ref)
	if p.Type == "asset" || ref != "" || isAssetKind(kind) || p.Version != "" || p.MimeType != "" || p.Alt != "" {
		if ref == "" {
			return nil, fmt.Errorf("asset reference is missing ref")
		}
		if strings.TrimSpace(p.Version) == "" {
			return nil, fmt.Errorf("asset reference %q is missing its pinned version", ref)
		}
		if !isAssetKind(kind) {
			return nil, fmt.Errorf("asset reference %q has unsupported kind %q", ref, kind)
		}
		out := make([]snapshot.RecoveryPart, 0, 2)
		// A part carrying both text and a ref keeps its text as a leading text
		// part; neither the prose nor the pinned reference is discarded.
		if p.Text != "" {
			out = append(out, snapshot.RecoveryPart{Type: "text", Text: p.Text})
		}
		out = append(out, snapshot.RecoveryPart{
			Type: "asset", Ref: p.Ref, Version: p.Version, Kind: kind, MimeType: p.MimeType, Alt: p.Alt,
		})
		return out, nil
	}
	if p.Type != "" && p.Type != "text" {
		return nil, fmt.Errorf("unsupported content part type %q", p.Type)
	}
	switch kind {
	case "", "text", "json":
		return []snapshot.RecoveryPart{{Type: "text", Text: p.Text}}, nil
	default:
		return nil, fmt.Errorf("content part kind %q has neither text nor pinned asset metadata", kind)
	}
}

func isAssetKind(kind string) bool {
	switch kind {
	case "image", "video", "audio", "file":
		return true
	}
	return false
}

func recoveryTextOf(parts []snapshot.RecoveryPart) string {
	texts := make([]string, 0, len(parts))
	for _, p := range parts {
		if p.Type == "text" && p.Text != "" {
			texts = append(texts, p.Text)
		}
	}
	return strings.Join(texts, "\n")
}

func recoveryEntryExists(entries []snapshot.RecoveryEntry, id string) bool {
	for _, e := range entries {
		if e.ID == id {
			return true
		}
	}
	return false
}

// recoveryStepID and recoveryBatchID mirror the TypeScript worker's stable
// step and batch id derivation (agent/src/worker/model-stream.ts and tools.ts).
func recoveryStepID(runID string, stepIndex int) string {
	sum := sha256.Sum256([]byte(runID + "\x00" + strconv.Itoa(stepIndex)))
	return "ms_" + hex.EncodeToString(sum[:])[:32]
}

func recoveryBatchID(runID, stepID string) string {
	sum := sha256.Sum256([]byte(runID + "\x00" + stepID + "\x00tool-batch"))
	return "tb_" + hex.EncodeToString(sum[:])[:32]
}
