package assembly

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"bashart/backend/capability/agent/approval"
	"bashart/backend/capability/agent/route"
	"bashart/backend/capability/agent/store"
	"bashart/backend/capability/agent/surface/workerhttp"
	"bashart/backend/foundation/agentprotocol"
	"bashart/backend/foundation/toolapi"
)

const (
	agentToolApprovalTTL = 30 * time.Minute
)

type agentToolRunner struct {
	catalog   *route.T
	store     *store.S
	approvals *approval.T
	now       func() time.Time
	newID     func() (string, error)
}

// agentToolRunnerDeps is the complete dependency statement of the S4 tool
// runner. Policy is the assembly-owned by_policy rule; nil means no rule is
// configured, so every by_policy call requires an explicit approval (fail
// closed). The old four-argument constructor remains call-site compatible and
// wires nil Policy.
type agentToolRunnerDeps struct {
	Catalog *route.T
	Store   *store.S
	Now     func() time.Time
	NewID   func() (string, error)
	Policy  approval.Policy
}

func newAgentToolRunner(catalog *route.T, st *store.S, now func() time.Time, newID func() (string, error)) (*agentToolRunner, error) {
	return newAgentToolRunnerWithDeps(agentToolRunnerDeps{Catalog: catalog, Store: st, Now: now, NewID: newID})
}

func newAgentToolRunnerWithDeps(deps agentToolRunnerDeps) (*agentToolRunner, error) {
	if deps.Catalog == nil || deps.Store == nil || deps.Now == nil || deps.NewID == nil {
		return nil, errors.New("assembly: agent tool runner requires catalog, store, Now and NewID")
	}
	rules, err := approval.New(approval.Deps{Policy: deps.Policy})
	if err != nil {
		return nil, err
	}
	return &agentToolRunner{catalog: deps.Catalog, store: deps.Store, approvals: rules, now: deps.Now, newID: deps.NewID}, nil
}

var _ workerhttp.ToolRunner = (*agentToolRunner)(nil)

// toolReconciler is an optional provider capability used only to settle a
// durable receipt intent whose outcome was not recorded (business success
// before receipt completion, or a crash in that gap). A provider that can
// confirm the committed outcome by the stable Call.IdemKey implements it and
// returns confirmed=true with that result; it must not repeat a side effect.
// A provider that does not implement it is never re-invoked for an intent: the
// call stays unknown and the executor stops instead of guessing.
type toolReconciler interface {
	Reconcile(ctx context.Context, call toolapi.Call) (result toolapi.Result, confirmed bool, err error)
}

type frozenToolSpec struct {
	Name        string          `json:"name"`
	Version     int             `json:"version"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema"`
	Write       bool            `json:"write"`
	Approval    string          `json:"approval"`
}

type toolRunSnapshot struct {
	RunID             string `json:"run_id"`
	OwnerUserID       string `json:"owner_user_id"`
	DefinitionID      string `json:"definition_id"`
	DefinitionVersion int    `json:"definition_version"`
	Scope             struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	} `json:"scope"`
	Tools []frozenToolSpec `json:"tools"`
}

type toolCallState struct {
	CallID        string                 `json:"call_id"`
	Name          string                 `json:"name"`
	Args          json.RawMessage        `json:"args"`
	Decision      string                 `json:"decision"`
	Reason        string                 `json:"reason,omitempty"`
	ApprovalID    string                 `json:"approval_id,omitempty"`
	BindingDigest string                 `json:"binding_digest,omitempty"`
	ToolVersion   int                    `json:"tool_version"`
	ArgsDigest    string                 `json:"args_digest,omitempty"`
	Done          bool                   `json:"done,omitempty"`
	Result        *workerhttp.ToolResult `json:"result,omitempty"`
}

type toolBatchState struct {
	BatchID   string          `json:"batch_id"`
	StepID    string          `json:"step_id"`
	NextIndex int64           `json:"next_index"`
	Calls     []toolCallState `json:"calls"`
}

func (r *agentToolRunner) loadState(ctx context.Context, owner, runID, batchID string) (toolBatchState, bool, error) {
	raw, ok, err := r.store.GetToolBatch(ctx, owner, runID, batchID)
	if err != nil || !ok {
		return toolBatchState{}, ok, err
	}
	var state toolBatchState
	if err := json.Unmarshal(raw, &state); err != nil || state.BatchID != batchID {
		return toolBatchState{}, false, &workerhttp.FrameError{Code: agentprotocol.CodeInternal, Message: "persisted tool batch state is corrupt"}
	}
	return state, true, nil
}

func (r *agentToolRunner) saveState(ctx context.Context, owner, runID string, state *toolBatchState) error {
	body, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if err := r.store.SaveToolBatch(ctx, owner, runID, state.BatchID, body); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return &workerhttp.FrameError{Code: agentprotocol.CodeLeaseLost, Message: "tool batch changed concurrently"}
		}
		return err
	}
	return nil
}

func canonicalArgs(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 {
		raw = json.RawMessage("{}")
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	obj, ok := value.(map[string]any)
	if !ok || obj == nil {
		return nil, errors.New("args must be a JSON object")
	}
	body, err := json.Marshal(obj)
	return json.RawMessage(body), err
}

func argsDigest(args json.RawMessage) string {
	sum := sha256.Sum256(args)
	return hex.EncodeToString(sum[:])
}

func approvalIDFor(owner, runID, batchID, callID string) string {
	sum := sha256.Sum256([]byte(owner + "\x00" + runID + "\x00" + batchID + "\x00" + callID))
	return "ap_" + hex.EncodeToString(sum[:16])
}

// operationKeyFor is the stable operation id of one logical call: run, model
// step batch and call id together identify it, so reusing a call id in another
// step never shares a receipt (design: run + step + call). Retries of the same
// call inside its batch reuse the same key.
func operationKeyFor(runID, batchID, callID, name string, version int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%s\x00%s\x00%d", runID, batchID, callID, name, version)))
	return "op_" + hex.EncodeToString(sum[:20])
}

// approvalBindingFor rebuilds the trusted binding of one frozen call from the
// stored runner inputs. Every field comes from the trusted run/snapshot/store
// path or from the canonicalised call args; no model field is used raw.
func approvalBindingFor(ownerUserID, runID, batchID string, snapshot *toolRunSnapshot, spec frozenToolSpec, call *toolCallState) approval.Binding {
	targetKind, targetID := snapshot.Scope.Type, snapshot.Scope.ID
	if strings.TrimSpace(targetKind) == "" || strings.TrimSpace(targetID) == "" {
		targetKind, targetID = "agent", ownerUserID
	}
	// Recompute the args digest from the canonical stored args instead of
	// trusting the separately persisted digest: a state row whose args and
	// digest disagree must not authorize execution.
	digest := argsDigest(call.Args)
	return approval.Binding{
		OwnerUserID: ownerUserID, RunID: runID, OperationID: batchID + ":" + call.CallID,
		TargetKind: targetKind, TargetID: targetID, DefinitionID: snapshot.DefinitionID,
		DefinitionVersion: snapshot.DefinitionVersion, ToolName: spec.Name,
		ToolVersion: spec.Version, CallDigest: digest,
	}
}

func toolSpecIn(snapshot *toolRunSnapshot, name string) (frozenToolSpec, bool) {
	for _, spec := range snapshot.Tools {
		if spec.Name == name {
			return spec, true
		}
	}
	return frozenToolSpec{}, false
}

// approvalMatchesBinding checks every bound field of the durable decision, not
// only the digest string: a tampered approval row whose stale BindingDigest
// still matches the call must not authorize execution.
func approvalMatchesBinding(a store.Approval, b approval.Binding, digest string) bool {
	return a.BindingDigest == digest && a.OwnerUserID == b.OwnerUserID && a.RunID == b.RunID &&
		a.OperationID == b.OperationID && a.TargetKind == b.TargetKind && a.TargetID == b.TargetID &&
		a.DefinitionID == b.DefinitionID && a.DefinitionVersion == b.DefinitionVersion &&
		a.ToolName == b.ToolName && a.ToolVersion == b.ToolVersion && a.CallDigest == b.CallDigest
}

// toolapiCallFor is the single trusted call envelope handed to a provider. Its
// IdemKey is the stable operation id derived from run, call, tool and version.
func (r *agentToolRunner) toolapiCallFor(in workerhttp.ToolAdvanceInput, snapshot *toolRunSnapshot, call *toolCallState, spec frozenToolSpec, opKey string) toolapi.Call {
	return toolapi.Call{
		Name: toolapi.Name(call.Name), Run: toolapi.RunRef{RunID: in.RunID, LeaseID: in.LeaseID, Surface: "agent", ScopeID: snapshot.Scope.ID},
		Caller: toolapi.PrincipalView{UserID: in.OwnerUserID}, Args: call.Args, IdemKey: opKey,
	}
}

func toolResultFromAPI(callID string, result toolapi.Result) workerhttp.ToolResult {
	out := workerhttp.ToolResult{CallID: callID, Status: "ok"}
	for _, content := range result.Content {
		out.Content = append(out.Content, workerhttp.ToolContent{Kind: content.Kind, Text: content.Text, Ref: content.Ref})
	}
	for _, cost := range result.Cost {
		out.Cost = append(out.Cost, workerhttp.ToolCost{Unit: cost.Unit, Amount: cost.Amount, Ledger: cost.Ledger})
	}
	return out
}

// decodeStoredToolResult parses a terminal receipt result and checks its
// call/status against the receipt state so a corrupt row is never replayed as
// success.
func decodeStoredToolResult(receipt store.Receipt, callID string) (workerhttp.ToolResult, error) {
	var stored workerhttp.ToolResult
	if err := json.Unmarshal([]byte(receipt.ResultJSON), &stored); err != nil || stored.CallID != callID || stored.Status == "" {
		return workerhttp.ToolResult{}, errors.New("stored tool receipt is corrupt")
	}
	switch receipt.Status {
	case "succeeded":
		if stored.Status != "ok" {
			return workerhttp.ToolResult{}, errors.New("stored tool receipt is corrupt")
		}
	case "failed":
		if stored.Status == "ok" {
			return workerhttp.ToolResult{}, errors.New("stored tool receipt is corrupt")
		}
	default:
		return workerhttp.ToolResult{}, errors.New("stored tool receipt is not terminal")
	}
	return stored, nil
}

// ToolBatch classifies each model-requested call against the frozen snapshot.
// It never executes a tool here. Unknown tools/versions are denied; tools with
// an approval policy get a durable, exactly bound approval row. The whole
// classification is persisted once before tool-advance can act on it.
func (r *agentToolRunner) ToolBatch(ctx context.Context, in workerhttp.ToolBatchInput) (workerhttp.ToolBatchResult, error) {
	rawSnapshot, err := r.store.GetRunSnapshot(ctx, in.OwnerUserID, in.RunID)
	if err != nil {
		return workerhttp.ToolBatchResult{}, &workerhttp.FrameError{Code: agentprotocol.CodeRunNotFound, Message: "run snapshot not found"}
	}
	var snapshot toolRunSnapshot
	if err := json.Unmarshal([]byte(rawSnapshot), &snapshot); err != nil || snapshot.RunID != in.RunID ||
		snapshot.OwnerUserID != in.OwnerUserID || strings.TrimSpace(snapshot.DefinitionID) == "" ||
		snapshot.DefinitionVersion < 1 {
		return workerhttp.ToolBatchResult{}, &workerhttp.FrameError{Code: agentprotocol.CodeInternal, Message: "frozen snapshot is invalid for tool batch"}
	}
	if state, ok, err := r.loadState(ctx, in.OwnerUserID, in.RunID, in.BatchID); err != nil {
		return workerhttp.ToolBatchResult{}, err
	} else if ok {
		if state.StepID != in.StepID || len(state.Calls) != len(in.Calls) {
			return workerhttp.ToolBatchResult{}, &workerhttp.FrameError{Code: agentprotocol.CodeDuplicateStepMismatch, Message: "batch id was reused with different calls"}
		}
		for i, call := range in.Calls {
			args, aerr := canonicalArgs(call.Args)
			if aerr != nil || state.Calls[i].CallID != call.CallID || state.Calls[i].Name != call.Name ||
				string(state.Calls[i].Args) != string(args) {
				return workerhttp.ToolBatchResult{}, &workerhttp.FrameError{Code: agentprotocol.CodeDuplicateStepMismatch, Message: "batch id was reused with different calls"}
			}
		}
		return toolBatchResultOf(state), nil
	}
	specByName := make(map[string]frozenToolSpec, len(snapshot.Tools))
	for _, spec := range snapshot.Tools {
		specByName[spec.Name] = spec
	}
	state := toolBatchState{BatchID: in.BatchID, StepID: in.StepID, NextIndex: 0}
	now := r.now().UTC()
	for _, call := range in.Calls {
		args, aerr := canonicalArgs(call.Args)
		if aerr != nil {
			return workerhttp.ToolBatchResult{}, &workerhttp.FrameError{Code: agentprotocol.CodeInvalidValue, Message: "tool call args must be a JSON object"}
		}
		cs := toolCallState{CallID: call.CallID, Name: call.Name, Args: args, ArgsDigest: argsDigest(args), Decision: approval.DecisionDenied}
		spec, known := specByName[call.Name]
		if !known {
			cs.Reason = "tool is not available in the frozen catalog"
			state.Calls = append(state.Calls, cs)
			continue
		}
		cs.ToolVersion = spec.Version
		live, _, resolveErr := r.catalog.Resolve(toolapi.Name(call.Name), spec.Version)
		if resolveErr != nil {
			cs.Reason = "tool is not available in the frozen catalog"
			state.Calls = append(state.Calls, cs)
			continue
		}
		// The frozen declaration and the live catalog must agree on the
		// authority-bearing fields. A divergent snapshot can never downgrade a
		// write/always tool into a read-only/no-approval call.
		if live.Write != spec.Write || live.Approval.String() != spec.Approval {
			cs.Reason = "frozen tool declaration does not match the live catalog"
			state.Calls = append(state.Calls, cs)
			continue
		}
		binding := approvalBindingFor(in.OwnerUserID, in.RunID, in.BatchID, &snapshot, spec, &cs)
		decision, reason := r.approvals.Classify(ctx, binding, approval.ToolClass{Write: spec.Write, Approval: spec.Approval})
		switch decision {
		case approval.DecisionExecute:
			cs.Decision = decision
			state.Calls = append(state.Calls, cs)
			continue
		case approval.DecisionDenied:
			cs.Decision = decision
			cs.Reason = reason
			state.Calls = append(state.Calls, cs)
			continue
		case approval.DecisionPendingApproval:
		default:
			return workerhttp.ToolBatchResult{}, &workerhttp.FrameError{Code: agentprotocol.CodeInternal, Message: "approval classification is invalid"}
		}
		digest, derr := r.approvals.Digest(binding)
		if derr != nil {
			return workerhttp.ToolBatchResult{}, &workerhttp.FrameError{Code: agentprotocol.CodeInternal, Message: "approval binding is invalid"}
		}
		approvalID := approvalIDFor(in.OwnerUserID, in.RunID, in.BatchID, call.CallID)
		summary := strings.TrimSpace(call.Name + " " + string(args))
		if len([]rune(summary)) > 500 {
			summary = string([]rune(summary)[:500])
		}
		created, cerr := r.store.CreateApproval(ctx, store.Approval{
			ID: approvalID, OwnerUserID: in.OwnerUserID, RunID: in.RunID, OperationID: binding.OperationID,
			TargetKind: binding.TargetKind, TargetID: binding.TargetID, DefinitionID: snapshot.DefinitionID,
			DefinitionVersion: snapshot.DefinitionVersion, ToolName: spec.Name, ToolVersion: spec.Version,
			CallDigest: binding.CallDigest, BindingDigest: digest, Summary: summary,
			Status: "pending", RequestedAt: now, UpdatedAt: now, ExpiresAt: now.Add(agentToolApprovalTTL),
		})
		if cerr != nil {
			existing, gerr := r.store.GetApproval(ctx, in.OwnerUserID, approvalID)
			if gerr != nil || !approvalMatchesBinding(existing, binding, digest) {
				return workerhttp.ToolBatchResult{}, &workerhttp.FrameError{Code: agentprotocol.CodeDuplicateStepMismatch, Message: "approval id collision or binding mismatch"}
			}
			created = existing
		}
		cs.Decision = approval.DecisionPendingApproval
		cs.ApprovalID = created.ID
		cs.BindingDigest = digest
		state.Calls = append(state.Calls, cs)
	}
	if err := r.saveState(ctx, in.OwnerUserID, in.RunID, &state); err != nil {
		return workerhttp.ToolBatchResult{}, err
	}
	return toolBatchResultOf(state), nil
}

func toolBatchResultOf(state toolBatchState) workerhttp.ToolBatchResult {
	out := workerhttp.ToolBatchResult{BatchID: state.BatchID, NextIndex: 0,
		Decisions: make([]workerhttp.ToolBatchDecision, 0, len(state.Calls))}
	for _, call := range state.Calls {
		d := workerhttp.ToolBatchDecision{CallID: call.CallID, Status: call.Decision, ApprovalID: call.ApprovalID}
		if call.Decision == approval.DecisionDenied {
			d.Reason = call.Reason
			if d.Reason == "" {
				d.Reason = "tool is not available in the frozen catalog or its args are invalid"
			}
		}
		out.Decisions = append(out.Decisions, d)
	}
	return out
}

func toolErrorResult(callID, class, message string, retryable bool) workerhttp.ToolResult {
	status := "error"
	if class == "denied" {
		status = "denied"
	}
	return workerhttp.ToolResult{CallID: callID, Status: status, Error: &workerhttp.ToolError{
		Class: class, Message: message, Retryable: retryable,
	}}
}

type receiptState int

const (
	receiptAbsent receiptState = iota
	receiptTerminal
	receiptIntent
)

// ToolAdvance executes the batch in order from after_index. Durable receipts
// make a retried call return its first result without a second side effect. A
// pending/denied/expired/revoked approval stops before the tool call; a
// persisted intent whose result is unknown stops with an error instead of
// re-dispatching, unless a provider can reconcile it by the stable operation
// id without a second side effect.
func (r *agentToolRunner) ToolAdvance(ctx context.Context, in workerhttp.ToolAdvanceInput) (workerhttp.ToolAdvanceResult, error) {
	state, ok, err := r.loadState(ctx, in.OwnerUserID, in.RunID, in.BatchID)
	if err != nil {
		return workerhttp.ToolAdvanceResult{}, err
	}
	if !ok {
		return workerhttp.ToolAdvanceResult{}, &workerhttp.FrameError{Code: agentprotocol.CodeInvalidValue, Message: "unknown tool batch"}
	}
	if in.AfterIndex < 0 || in.AfterIndex > int64(len(state.Calls)) {
		return workerhttp.ToolAdvanceResult{}, &workerhttp.FrameError{Code: agentprotocol.CodeInvalidValue, Message: "after_index is out of range"}
	}
	// A terminal run (including an execution-time cancel or deactivation) never
	// starts another side effect, even for an approved call.
	run, err := r.store.GetRun(ctx, in.OwnerUserID, in.RunID)
	if err != nil {
		return workerhttp.ToolAdvanceResult{}, &workerhttp.FrameError{Code: agentprotocol.CodeRunNotFound, Message: "run not found"}
	}
	if run.Status == "succeeded" || run.Status == "failed" || run.Status == "canceled" {
		return workerhttp.ToolAdvanceResult{}, &workerhttp.FrameError{Code: agentprotocol.CodeLeaseLost, Message: "run is terminal; tool batch is no longer writable"}
	}
	out := workerhttp.ToolAdvanceResult{BatchID: state.BatchID, Results: make([]workerhttp.ToolResult, 0),
		NextIndex: int64(len(state.Calls)), Status: "complete"}
	rawSnapshot, err := r.store.GetRunSnapshot(ctx, in.OwnerUserID, in.RunID)
	if err != nil {
		return workerhttp.ToolAdvanceResult{}, &workerhttp.FrameError{Code: agentprotocol.CodeRunNotFound, Message: "run snapshot not found"}
	}
	var snapshot toolRunSnapshot
	if err := json.Unmarshal([]byte(rawSnapshot), &snapshot); err != nil || snapshot.RunID != in.RunID ||
		snapshot.OwnerUserID != in.OwnerUserID || strings.TrimSpace(snapshot.DefinitionID) == "" ||
		snapshot.DefinitionVersion < 1 {
		return workerhttp.ToolAdvanceResult{}, &workerhttp.FrameError{Code: agentprotocol.CodeInternal, Message: "frozen snapshot is invalid"}
	}
	now := r.now().UTC()
	changed := false
	// denyAt persists a denied call and stops the batch at that call (is one
	// past the denied index), so later calls are never executed.
	denyAt := func(i int, call *toolCallState, msg string) (workerhttp.ToolAdvanceResult, error) {
		res := toolErrorResult(call.CallID, "denied", msg, false)
		call.Result, call.Done = &res, true
		changed = true
		out.Results = append(out.Results, res)
		out.Status, out.NextIndex = "denied", int64(i+1)
		if err := r.saveState(ctx, in.OwnerUserID, in.RunID, &state); err != nil {
			return workerhttp.ToolAdvanceResult{}, err
		}
		return out, nil
	}
	// unknownAt stops at an intent whose outcome cannot be confirmed (or may not
	// be confirmed without dispatching again). The call stays un-done so a
	// later advance can reconcile it once it is safe to do so.
	unknownAt := func(i int, call *toolCallState) (workerhttp.ToolAdvanceResult, error) {
		out.Results = append(out.Results, toolErrorResult(call.CallID, "internal", "tool operation outcome is unknown; not re-dispatched", false))
		out.Status, out.NextIndex = "partial", int64(i)
		if changed {
			if err := r.saveState(ctx, in.OwnerUserID, in.RunID, &state); err != nil {
				return workerhttp.ToolAdvanceResult{}, err
			}
		}
		return out, nil
	}
	for i := int(in.AfterIndex); i < len(state.Calls); i++ {
		call := &state.Calls[i]
		if call.Done && call.Result != nil {
			out.Results = append(out.Results, *call.Result)
			if call.Result.Status == "denied" {
				// A denied call stopped the batch when it first executed. A
				// replay must stop there again instead of advancing to calls
				// that were never executed.
				out.Status, out.NextIndex = "denied", int64(i+1)
				return out, nil
			}
			continue
		}
		switch call.Decision {
		case approval.DecisionDenied:
			msg := call.Reason
			if msg == "" {
				msg = "tool is not available in the frozen catalog"
			}
			return denyAt(i, call, msg)
		case approval.DecisionPendingApproval:
			spec, found := toolSpecIn(&snapshot, call.Name)
			if !found || spec.Version != call.ToolVersion {
				return workerhttp.ToolAdvanceResult{}, &workerhttp.FrameError{Code: agentprotocol.CodeDefinitionMismatch, Message: "tool version no longer matches the frozen snapshot"}
			}
			// Receipts are authoritative: a committed side effect is replayed
			// even if its approval has since expired or been revoked. No side
			// effect and no approval re-check is needed to return the already
			// recorded result.
			stored, rstate, rerr := r.inspectReceipt(ctx, in, call, spec)
			if rerr != nil {
				return workerhttp.ToolAdvanceResult{}, rerr
			}
			if rstate == receiptTerminal {
				call.Result, call.Done = &stored, true
				changed = true
				out.Results = append(out.Results, stored)
				if stored.Status == "denied" {
					out.Status, out.NextIndex = "denied", int64(i+1)
					if err := r.saveState(ctx, in.OwnerUserID, in.RunID, &state); err != nil {
						return workerhttp.ToolAdvanceResult{}, err
					}
					return out, nil
				}
				continue
			}
			// Rebuild the expected binding from the frozen snapshot and the
			// stored call state, then verify the durable approval row matches
			// every bound field.
			binding := approvalBindingFor(in.OwnerUserID, in.RunID, in.BatchID, &snapshot, spec, call)
			expectedDigest, derr := r.approvals.Digest(binding)
			if derr != nil {
				return workerhttp.ToolAdvanceResult{}, &workerhttp.FrameError{Code: agentprotocol.CodeInternal, Message: "approval binding is invalid"}
			}
			if (call.ArgsDigest != "" && call.ArgsDigest != binding.CallDigest) || call.BindingDigest != expectedDigest ||
				call.ToolVersion != binding.ToolVersion || call.Name != binding.ToolName {
				if rstate == receiptIntent {
					return unknownAt(i, call)
				}
				return denyAt(i, call, "approval binding no longer matches the call")
			}
			existing, checkErr := r.store.CheckApproval(ctx, in.OwnerUserID, call.ApprovalID, expectedDigest, now)
			if checkErr != nil {
				if errors.Is(checkErr, store.ErrApprovalPending) {
					out.Results = append(out.Results, workerhttp.ToolResult{CallID: call.CallID, Status: "pending_approval"})
					out.Status, out.NextIndex = "pending_approval", int64(i)
					out.Approval = &workerhttp.ToolApproval{ApprovalID: call.ApprovalID, Status: "pending"}
					if changed {
						_ = r.saveState(ctx, in.OwnerUserID, in.RunID, &state)
					}
					return out, nil
				}
				if rstate == receiptIntent {
					// An intent may already have committed the side effect, so a
					// revoked/expired approval forbids re-invoking the tool; the
					// call stays unknown instead of being re-dispatched or
					// reported as a clean denial.
					return unknownAt(i, call)
				}
				msg := "approval was denied"
				if errors.Is(checkErr, store.ErrApprovalExpired) {
					msg = "approval has expired"
				} else if errors.Is(checkErr, store.ErrApprovalMismatch) {
					msg = "approval binding no longer matches the call"
				}
				return denyAt(i, call, msg)
			}
			if !approvalMatchesBinding(existing, binding, expectedDigest) {
				if rstate == receiptIntent {
					return unknownAt(i, call)
				}
				return denyAt(i, call, "approval binding no longer matches the call")
			}
			if rstate == receiptIntent {
				opKey := operationKeyFor(in.RunID, in.BatchID, call.CallID, call.Name, spec.Version)
				res, confirmed, rerr := r.reconcileIntent(ctx, in, &snapshot, call, spec, opKey)
				if rerr != nil {
					return workerhttp.ToolAdvanceResult{}, rerr
				}
				if !confirmed {
					return unknownAt(i, call)
				}
				call.Result, call.Done = &res, true
				changed = true
				out.Results = append(out.Results, res)
				if res.Status == "denied" {
					out.Status, out.NextIndex = "denied", int64(i+1)
					if err := r.saveState(ctx, in.OwnerUserID, in.RunID, &state); err != nil {
						return workerhttp.ToolAdvanceResult{}, err
					}
					return out, nil
				}
				continue
			}
		case approval.DecisionExecute:
			spec, found := toolSpecIn(&snapshot, call.Name)
			if !found || spec.Version != call.ToolVersion {
				return workerhttp.ToolAdvanceResult{}, &workerhttp.FrameError{Code: agentprotocol.CodeDefinitionMismatch, Message: "tool version no longer matches the frozen snapshot"}
			}
			stored, rstate, rerr := r.inspectReceipt(ctx, in, call, spec)
			if rerr != nil {
				return workerhttp.ToolAdvanceResult{}, rerr
			}
			if rstate == receiptTerminal {
				call.Result, call.Done = &stored, true
				changed = true
				out.Results = append(out.Results, stored)
				if stored.Status == "denied" {
					out.Status, out.NextIndex = "denied", int64(i+1)
					if err := r.saveState(ctx, in.OwnerUserID, in.RunID, &state); err != nil {
						return workerhttp.ToolAdvanceResult{}, err
					}
					return out, nil
				}
				continue
			}
			if spec.Approval == "by_policy" {
				// A policy allow is a decision for this exact call, not a
				// permanent grant: re-evaluate it at execution time. A policy
				// that no longer allows the call fails closed; with an intent
				// receipt the call stays unknown because the tool must not be
				// re-invoked without a current allow.
				binding := approvalBindingFor(in.OwnerUserID, in.RunID, in.BatchID, &snapshot, spec, call)
				current, reason := r.approvals.Classify(ctx, binding, approval.ToolClass{Write: spec.Write, Approval: spec.Approval})
				if current != approval.DecisionExecute {
					if rstate == receiptIntent {
						return unknownAt(i, call)
					}
					if reason == "" {
						reason = "approval policy no longer allows the call"
					}
					return denyAt(i, call, reason)
				}
			}
		default:
			return workerhttp.ToolAdvanceResult{}, &workerhttp.FrameError{Code: agentprotocol.CodeInternal, Message: "tool batch has an unknown decision"}
		}
		res, unknown, execErr := r.executeOneTool(ctx, in, &snapshot, call)
		if execErr != nil {
			return workerhttp.ToolAdvanceResult{}, execErr
		}
		out.Results = append(out.Results, res)
		if unknown {
			out.Status, out.NextIndex = "partial", int64(i)
			if changed {
				if err := r.saveState(ctx, in.OwnerUserID, in.RunID, &state); err != nil {
					return workerhttp.ToolAdvanceResult{}, err
				}
			}
			return out, nil
		}
		call.Result, call.Done = &res, true
		changed = true
		if res.Status == "denied" {
			out.Status, out.NextIndex = "denied", int64(i+1)
			if err := r.saveState(ctx, in.OwnerUserID, in.RunID, &state); err != nil {
				return workerhttp.ToolAdvanceResult{}, err
			}
			return out, nil
		}
	}
	if changed {
		if err := r.saveState(ctx, in.OwnerUserID, in.RunID, &state); err != nil {
			return workerhttp.ToolAdvanceResult{}, err
		}
	}
	return out, nil
}

// inspectReceipt reads the durable receipt journal for one call without
// dispatching anything. It returns the stored result only for a terminal
// receipt (succeeded/failed), reports receiptIntent for an unsettled intent and
// receiptAbsent when no receipt exists. A receipt for another request identity
// or in an unknown state fails closed.
func (r *agentToolRunner) inspectReceipt(ctx context.Context, in workerhttp.ToolAdvanceInput, call *toolCallState, spec frozenToolSpec) (workerhttp.ToolResult, receiptState, error) {
	opKey := operationKeyFor(in.RunID, in.BatchID, call.CallID, call.Name, spec.Version)
	receipt, err := r.store.GetReceipt(ctx, in.OwnerUserID, opKey)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return workerhttp.ToolResult{}, receiptAbsent, nil
		}
		return workerhttp.ToolResult{}, receiptAbsent, &workerhttp.FrameError{Code: agentprotocol.CodeInternal, Message: "tool receipt could not be read"}
	}
	wantDigest := argsDigest(call.Args)
	if receipt.OwnerUserID != in.OwnerUserID || receipt.RunID != in.RunID || receipt.CallID != call.CallID ||
		receipt.ToolName != call.Name || receipt.ToolVersion != spec.Version || receipt.RequestDigest != wantDigest {
		return workerhttp.ToolResult{}, receiptAbsent, &workerhttp.FrameError{Code: agentprotocol.CodeInternal, Message: "stored tool receipt does not match the call"}
	}
	switch receipt.Status {
	case "succeeded", "failed":
		stored, derr := decodeStoredToolResult(receipt, call.CallID)
		if derr != nil {
			return workerhttp.ToolResult{}, receiptAbsent, &workerhttp.FrameError{Code: agentprotocol.CodeInternal, Message: "stored tool receipt is corrupt"}
		}
		return stored, receiptTerminal, nil
	case "intent":
		return workerhttp.ToolResult{}, receiptIntent, nil
	default:
		return workerhttp.ToolResult{}, receiptAbsent, &workerhttp.FrameError{Code: agentprotocol.CodeInternal, Message: "tool receipt is in an unknown state"}
	}
}

// reconcileIntent asks a provider that can confirm the operation by its stable
// idempotency key for the committed outcome and, on success, completes the
// receipt under the same operation key. A provider that cannot confirm it, or
// reports an error, leaves the receipt as intent so the caller stops with
// partial/unknown. No false success and no blind re-dispatch.
func (r *agentToolRunner) reconcileIntent(ctx context.Context, in workerhttp.ToolAdvanceInput, snapshot *toolRunSnapshot, call *toolCallState, spec frozenToolSpec, opKey string) (workerhttp.ToolResult, bool, error) {
	_, provider, err := r.catalog.Resolve(toolapi.Name(call.Name), spec.Version)
	if err != nil || provider == nil {
		return workerhttp.ToolResult{}, false, nil
	}
	reconciler, ok := provider.(toolReconciler)
	if !ok {
		return workerhttp.ToolResult{}, false, nil
	}
	result, confirmed, rerr := reconciler.Reconcile(ctx, r.toolapiCallFor(in, snapshot, call, spec, opKey))
	if rerr != nil || !confirmed {
		return workerhttp.ToolResult{}, false, nil
	}
	res := toolResultFromAPI(call.CallID, result)
	resultJSON, _ := json.Marshal(res)
	if _, cerr := r.store.CompleteReceipt(ctx, in.OwnerUserID, opKey, string(resultJSON)); cerr != nil {
		return workerhttp.ToolResult{}, false, nil
	}
	return res, true, nil
}

// executeOneTool returns unknown=true when the durable receipt shows an intent
// without a confirmed result: the side effect must not be dispatched again.
func (r *agentToolRunner) executeOneTool(ctx context.Context, in workerhttp.ToolAdvanceInput, snapshot *toolRunSnapshot, call *toolCallState) (workerhttp.ToolResult, bool, error) {
	spec, found := toolSpecIn(snapshot, call.Name)
	if !found || spec.Version != call.ToolVersion {
		return workerhttp.ToolResult{}, false, &workerhttp.FrameError{Code: agentprotocol.CodeDefinitionMismatch, Message: "tool version no longer matches the frozen snapshot"}
	}
	if err := validateToolArgs(spec.InputSchema, call.Args); err != nil {
		return toolErrorResult(call.CallID, "invalid", "tool args do not match the frozen input schema", false), false, nil
	}
	resolved, provider, err := r.catalog.Resolve(toolapi.Name(call.Name), spec.Version)
	if err != nil || provider == nil {
		return toolErrorResult(call.CallID, "unavailable", "tool executor is unavailable", false), false, nil
	}
	if resolved.Write != spec.Write || resolved.Approval.String() != spec.Approval {
		return toolErrorResult(call.CallID, "denied", "frozen tool declaration no longer matches the live catalog", false), false, nil
	}
	opKey := operationKeyFor(in.RunID, in.BatchID, call.CallID, call.Name, spec.Version)
	wantDigest := argsDigest(call.Args)
	if call.ArgsDigest != "" && call.ArgsDigest != wantDigest {
		return toolErrorResult(call.CallID, "denied", "persisted tool call digest does not match its args", false), false, nil
	}
	intentJSON, _ := json.Marshal(map[string]any{"args": json.RawMessage(call.Args), "name": call.Name, "version": spec.Version})
	receipt, created, err := r.store.BeginReceipt(ctx, store.Receipt{
		OperationKey: opKey, OwnerUserID: in.OwnerUserID, RunID: in.RunID, CallID: call.CallID,
		ToolName: call.Name, ToolVersion: spec.Version, RequestDigest: wantDigest, IntentJSON: string(intentJSON),
	})
	if err != nil {
		return workerhttp.ToolResult{}, false, &workerhttp.FrameError{Code: agentprotocol.CodeInternal, Message: "tool intent could not be recorded"}
	}
	if !created {
		if receipt.OwnerUserID != in.OwnerUserID || receipt.RunID != in.RunID || receipt.CallID != call.CallID ||
			receipt.ToolName != call.Name || receipt.ToolVersion != spec.Version || receipt.RequestDigest != wantDigest {
			return workerhttp.ToolResult{}, false, &workerhttp.FrameError{Code: agentprotocol.CodeInternal, Message: "stored tool receipt does not match the call"}
		}
		switch receipt.Status {
		case "succeeded", "failed":
			stored, derr := decodeStoredToolResult(receipt, call.CallID)
			if derr != nil {
				return workerhttp.ToolResult{}, false, &workerhttp.FrameError{Code: agentprotocol.CodeInternal, Message: "stored tool receipt is corrupt"}
			}
			return stored, false, nil
		case "intent":
			res, confirmed, rerr := r.reconcileIntent(ctx, in, snapshot, call, spec, opKey)
			if rerr != nil {
				return workerhttp.ToolResult{}, false, rerr
			}
			if confirmed {
				return res, false, nil
			}
			return toolErrorResult(call.CallID, "internal", "tool operation outcome is unknown; not re-dispatched", false), true, nil
		default:
			return toolErrorResult(call.CallID, "internal", "tool receipt is in an unknown state; not re-dispatched", false), true, nil
		}
	}
	toolResult, invokeErr := provider.Invoke(ctx, r.toolapiCallFor(in, snapshot, call, spec, opKey))
	result := workerhttp.ToolResult{CallID: call.CallID, Status: "ok"}
	if invokeErr != nil {
		class, message, retryable := "internal", "tool execution failed", false
		var toolErr *toolapi.Error
		if errors.As(invokeErr, &toolErr) && toolErr != nil {
			class, message, retryable = toolErr.Class.String(), toolErr.Message, toolErr.Retryable
		}
		if class == "denied" {
			result = toolErrorResult(call.CallID, "denied", message, retryable)
		} else {
			result = workerhttp.ToolResult{CallID: call.CallID, Status: "error",
				Error: &workerhttp.ToolError{Class: class, Message: message, Retryable: retryable}}
		}
	} else {
		result = toolResultFromAPI(call.CallID, toolResult)
	}
	resultJSON, _ := json.Marshal(result)
	if result.Status == "ok" {
		if _, err := r.store.CompleteReceipt(ctx, in.OwnerUserID, opKey, string(resultJSON)); err != nil {
			// The side effect committed but its receipt did not. Leave the
			// receipt at intent and the batch call unfinished: the next advance
			// reconciles by the stable operation key instead of re-dispatching
			// or persisting a final tool error that would block recovery.
			return toolErrorResult(call.CallID, "internal", "tool result receipt could not be completed", false), true, nil
		}
	} else {
		if _, err := r.store.FailReceipt(ctx, in.OwnerUserID, opKey, string(resultJSON)); err != nil {
			return toolErrorResult(call.CallID, "internal", "tool failure receipt could not be completed", false), true, nil
		}
	}
	return result, false, nil
}

// validateToolArgs is a strict subset of JSON Schema sufficient for the
// frozen tool declarations: object properties with required, additional
// properties denied, primitive types, enums, string length and numeric bounds.
func validateToolArgs(schemaRaw, argsRaw json.RawMessage) error {
	if len(schemaRaw) == 0 {
		var obj map[string]any
		return json.Unmarshal(argsRaw, &obj)
	}
	var schema map[string]any
	if err := json.Unmarshal(schemaRaw, &schema); err != nil {
		return err
	}
	var value any
	if err := json.Unmarshal(argsRaw, &value); err != nil {
		return err
	}
	return validateSchemaValue(schema, value)
}

func validateSchemaValue(schema map[string]any, value any) error {
	if expected, ok := schema["type"].(string); ok {
		switch expected {
		case "object":
			if _, ok := value.(map[string]any); !ok {
				return errors.New("expected object")
			}
		case "array":
			if _, ok := value.([]any); !ok {
				return errors.New("expected array")
			}
		case "string":
			if _, ok := value.(string); !ok {
				return errors.New("expected string")
			}
		case "boolean":
			if _, ok := value.(bool); !ok {
				return errors.New("expected boolean")
			}
		case "integer", "number":
			if _, ok := value.(float64); !ok {
				return errors.New("expected number")
			}
			if expected == "integer" {
				if n, ok := value.(float64); ok && n != float64(int64(n)) {
					return errors.New("expected integer")
				}
			}
		}
	}
	if enum, ok := schema["enum"].([]any); ok {
		matched := false
		for _, candidate := range enum {
			if reflect.DeepEqual(candidate, value) {
				matched = true
				break
			}
		}
		if !matched {
			return errors.New("value is not in enum")
		}
	}
	if obj, ok := value.(map[string]any); ok {
		required := map[string]bool{}
		if list, ok := schema["required"].([]any); ok {
			for _, item := range list {
				if key, ok := item.(string); ok {
					required[key] = true
					if _, present := obj[key]; !present {
						return fmt.Errorf("missing required field %q", key)
					}
				}
			}
		}
		properties, _ := schema["properties"].(map[string]any)
		if allow, set := schema["additionalProperties"].(bool); set && !allow {
			for key := range obj {
				if _, allowed := properties[key]; !allowed {
					return fmt.Errorf("unknown field %q", key)
				}
			}
		}
		for key, rawProp := range properties {
			child, present := obj[key]
			if !present {
				continue
			}
			prop, ok := rawProp.(map[string]any)
			if !ok {
				continue
			}
			if err := validateSchemaValue(prop, child); err != nil {
				return fmt.Errorf("field %q: %w", key, err)
			}
		}
	}
	if text, ok := value.(string); ok {
		n := int64(utf8.RuneCountInString(text))
		if min, ok := numberAsInt64(schema["minLength"]); ok && n < min {
			return errors.New("string is too short")
		}
		if max, ok := numberAsInt64(schema["maxLength"]); ok && n > max {
			return errors.New("string is too long")
		}
	}
	if number, ok := value.(float64); ok {
		if min, ok := numberAsInt64(schema["minimum"]); ok && number < float64(min) {
			return errors.New("number is below minimum")
		}
		if max, ok := numberAsInt64(schema["maximum"]); ok && number > float64(max) {
			return errors.New("number is above maximum")
		}
	}
	return nil
}

func numberAsInt64(value any) (int64, bool) {
	n, ok := value.(float64)
	if !ok || n != float64(int64(n)) {
		return 0, false
	}
	return int64(n), true
}
