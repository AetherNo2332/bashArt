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

func newAgentToolRunner(catalog *route.T, st *store.S, now func() time.Time, newID func() (string, error)) (*agentToolRunner, error) {
	if catalog == nil || st == nil || now == nil || newID == nil {
		return nil, errors.New("assembly: agent tool runner requires catalog, store, Now and NewID")
	}
	rules, err := approval.New(approval.Deps{})
	if err != nil {
		return nil, err
	}
	return &agentToolRunner{catalog: catalog, store: st, approvals: rules, now: now, newID: newID}, nil
}

var _ workerhttp.ToolRunner = (*agentToolRunner)(nil)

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

func operationKeyFor(runID, callID, name string, version int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%s\x00%d", runID, callID, name, version)))
	return "op_" + hex.EncodeToString(sum[:20])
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
		snapshot.OwnerUserID != in.OwnerUserID || snapshot.DefinitionVersion < 1 {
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
		cs := toolCallState{CallID: call.CallID, Name: call.Name, Args: args, ArgsDigest: argsDigest(args), Decision: "denied"}
		spec, known := specByName[call.Name]
		if !known {
			state.Calls = append(state.Calls, cs)
			continue
		}
		cs.ToolVersion = spec.Version
		if _, _, resolveErr := r.catalog.Resolve(toolapi.Name(call.Name), spec.Version); resolveErr != nil {
			state.Calls = append(state.Calls, cs)
			continue
		}
		if !spec.Write && spec.Approval == "none" {
			cs.Decision = "execute"
			state.Calls = append(state.Calls, cs)
			continue
		}
		targetKind := snapshot.Scope.Type
		targetID := snapshot.Scope.ID
		if strings.TrimSpace(targetKind) == "" || strings.TrimSpace(targetID) == "" {
			targetKind, targetID = "agent", in.OwnerUserID
		}
		binding := approval.Binding{
			OwnerUserID: in.OwnerUserID, RunID: in.RunID, OperationID: in.BatchID + ":" + call.CallID,
			TargetKind: targetKind, TargetID: targetID, DefinitionID: spec.Name,
			DefinitionVersion: snapshot.DefinitionVersion, ToolName: spec.Name, ToolVersion: spec.Version,
			CallDigest: argsDigest(args),
		}
		// Approval binding must carry the actual frozen definition id, not a
		// tool name. Rebuild with the snapshot definition id.
		binding.DefinitionID = snapshot.DefinitionID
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
			TargetKind: targetKind, TargetID: targetID, DefinitionID: snapshot.DefinitionID,
			DefinitionVersion: snapshot.DefinitionVersion, ToolName: spec.Name, ToolVersion: spec.Version,
			CallDigest: binding.CallDigest, BindingDigest: digest, Summary: summary,
			Status: "pending", RequestedAt: now, UpdatedAt: now, ExpiresAt: now.Add(agentToolApprovalTTL),
		})
		if cerr != nil {
			existing, gerr := r.store.GetApproval(ctx, in.OwnerUserID, approvalID)
			if gerr != nil || existing.BindingDigest != digest || existing.RunID != in.RunID ||
				existing.ToolName != spec.Name || existing.ToolVersion != spec.Version {
				return workerhttp.ToolBatchResult{}, &workerhttp.FrameError{Code: agentprotocol.CodeDuplicateStepMismatch, Message: "approval id collision or binding mismatch"}
			}
			created = existing
		}
		cs.Decision = "pending_approval"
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
		if call.Decision == "denied" {
			d.Reason = "tool is not available in the frozen catalog or its args are invalid"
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

// ToolAdvance executes the batch in order from after_index. Durable receipts
// make a retried call return its first result without a second side effect. A
// pending/denied/expired approval stops before the tool call; a persisted
// intent whose result is unknown stops with an error instead of re-dispatching.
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
	out := workerhttp.ToolAdvanceResult{BatchID: state.BatchID, Results: make([]workerhttp.ToolResult, 0),
		NextIndex: int64(len(state.Calls)), Status: "complete"}
	rawSnapshot, err := r.store.GetRunSnapshot(ctx, in.OwnerUserID, in.RunID)
	if err != nil {
		return workerhttp.ToolAdvanceResult{}, &workerhttp.FrameError{Code: agentprotocol.CodeRunNotFound, Message: "run snapshot not found"}
	}
	var snapshot toolRunSnapshot
	if err := json.Unmarshal([]byte(rawSnapshot), &snapshot); err != nil {
		return workerhttp.ToolAdvanceResult{}, &workerhttp.FrameError{Code: agentprotocol.CodeInternal, Message: "frozen snapshot is invalid"}
	}
	changed := false
	for i := int(in.AfterIndex); i < len(state.Calls); i++ {
		call := &state.Calls[i]
		if call.Done && call.Result != nil {
			out.Results = append(out.Results, *call.Result)
			continue
		}
		switch call.Decision {
		case "denied":
			res := toolErrorResult(call.CallID, "denied", "tool is not available in the frozen catalog", false)
			call.Result, call.Done = &res, true
			changed = true
			out.Results = append(out.Results, res)
			out.Status, out.NextIndex = "denied", int64(i+1)
			if changed {
				if err := r.saveState(ctx, in.OwnerUserID, in.RunID, &state); err != nil {
					return workerhttp.ToolAdvanceResult{}, err
				}
			}
			return out, nil
		case "pending_approval":
			_, checkErr := r.store.CheckApproval(ctx, in.OwnerUserID, call.ApprovalID, call.BindingDigest, r.now().UTC())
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
				class, msg := "denied", "approval was denied"
				if errors.Is(checkErr, store.ErrApprovalExpired) {
					msg = "approval has expired"
				} else if errors.Is(checkErr, store.ErrApprovalMismatch) {
					msg = "approval binding no longer matches the call"
				}
				res := toolErrorResult(call.CallID, class, msg, false)
				call.Result, call.Done = &res, true
				changed = true
				out.Results = append(out.Results, res)
				out.Status, out.NextIndex = "denied", int64(i+1)
				if err := r.saveState(ctx, in.OwnerUserID, in.RunID, &state); err != nil {
					return workerhttp.ToolAdvanceResult{}, err
				}
				return out, nil
			}
		case "execute":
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

// executeOneTool returns unknown=true when the durable receipt shows an intent
// without a known result: it must not dispatch the side effect again.
func (r *agentToolRunner) executeOneTool(ctx context.Context, in workerhttp.ToolAdvanceInput, snapshot *toolRunSnapshot, call *toolCallState) (workerhttp.ToolResult, bool, error) {
	var spec frozenToolSpec
	found := false
	for _, candidate := range snapshot.Tools {
		if candidate.Name == call.Name {
			spec, found = candidate, true
			break
		}
	}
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
	_ = resolved
	opKey := operationKeyFor(in.RunID, call.CallID, call.Name, spec.Version)
	intentJSON, _ := json.Marshal(map[string]any{"args": json.RawMessage(call.Args), "name": call.Name, "version": spec.Version})
	receipt, created, err := r.store.BeginReceipt(ctx, store.Receipt{
		OperationKey: opKey, OwnerUserID: in.OwnerUserID, RunID: in.RunID, CallID: call.CallID,
		ToolName: call.Name, ToolVersion: spec.Version, RequestDigest: call.ArgsDigest, IntentJSON: string(intentJSON),
	})
	if err != nil {
		return workerhttp.ToolResult{}, false, &workerhttp.FrameError{Code: agentprotocol.CodeInternal, Message: "tool intent could not be recorded"}
	}
	if !created {
		switch receipt.Status {
		case "succeeded", "failed":
			var stored workerhttp.ToolResult
			if json.Unmarshal([]byte(receipt.ResultJSON), &stored) == nil && stored.CallID == call.CallID && stored.Status != "" {
				return stored, false, nil
			}
			return workerhttp.ToolResult{}, false, &workerhttp.FrameError{Code: agentprotocol.CodeInternal, Message: "stored tool receipt is corrupt"}
		default:
			return toolErrorResult(call.CallID, "internal", "tool operation outcome is unknown; not re-dispatched", false), true, nil
		}
	}
	scopeID := snapshot.Scope.ID
	toolResult, invokeErr := provider.Invoke(ctx, toolapi.Call{
		Name: toolapi.Name(call.Name), Run: toolapi.RunRef{RunID: in.RunID, LeaseID: in.LeaseID, Surface: "agent", ScopeID: scopeID},
		Caller: toolapi.PrincipalView{UserID: in.OwnerUserID}, Args: call.Args, IdemKey: opKey,
	})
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
		for _, content := range toolResult.Content {
			result.Content = append(result.Content, workerhttp.ToolContent{Kind: content.Kind, Text: content.Text, Ref: content.Ref})
		}
		for _, cost := range toolResult.Cost {
			result.Cost = append(result.Cost, workerhttp.ToolCost{Unit: cost.Unit, Amount: cost.Amount, Ledger: cost.Ledger})
		}
	}
	resultJSON, _ := json.Marshal(result)
	if result.Status == "ok" {
		if _, err := r.store.CompleteReceipt(ctx, in.OwnerUserID, opKey, string(resultJSON)); err != nil {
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
