package assembly

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"bashart/backend/capability/agent/store"
	"bashart/backend/capability/agent/surface/workerhttp"
	agentcontextapi "bashart/backend/capability/agentcontext/api"
	"bashart/backend/capability/agentcontext/runner"
	"bashart/backend/foundation/agentprotocol"
)

// agentContextTokenBudget is the declared per-step context allowance. Provider
// fragments report rune-unit tokens; the budget sits well inside the frozen
// default model window (131072) minus its output allowance (4096), so context
// can never crowd out the answer it is meant to inform.
const agentContextTokenBudget = 8192

const (
	// Finished step requests and per-run delivered-fragment state are kept in
	// memory only. They make a worker retry of the same durable model step
	// reuse the exact already-decorated request (same Task fingerprint, no
	// second provider run, no duplicate injection).
	agentContextCacheTTL       = 30 * time.Minute
	agentContextMaxStepRecords = 512
	agentContextMaxRunStates   = 256
)

const (
	agentContextBlockOpen  = "[bashart-step-context]"
	agentContextBlockClose = "[/bashart-step-context]"
)

// agentContextSnapshot is the read-only part of the frozen run snapshot the
// decorator is allowed to read: owner, scope, step selections and the session.
// Everything comes from the server-owned snapshot, never from the worker frame.
type agentContextSnapshot struct {
	RunID       string `json:"run_id"`
	SessionID   string `json:"session_id"`
	OwnerUserID string `json:"owner_user_id"`
	Scope       struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	} `json:"scope"`
	Input struct {
		Selections []agentcontextapi.Selection `json:"selections"`
	} `json:"input"`
}

// agentContextRunState is the ordered set of fragments delivered to the
// current run so far. Every key ever accepted is remembered so a later step of
// the same run omits unchanged fragments as duplicates and carries the already
// delivered copies forward instead of appending them again.
type agentContextRunState struct {
	fragments []agentcontextapi.Fragment
	seen      map[string]bool
	touched   time.Time
}

// agentContextStepRecord is the finalized decoration of one durable model step.
// It is the retry anchor: a retried step with the same canonical base request
// gets exactly the bytes that were first sent onward.
type agentContextStepRecord struct {
	baseDigest [32]byte
	stepIndex  int64
	request    []byte
	fragments  []agentcontextapi.Fragment
	omitted    []agentcontextapi.Omitted
	// used is the declared token total of the fragments rendered into the
	// request (the merged set for this step, not just this pass's additions).
	used    int
	touched time.Time
}

// agentContextStepRunner decorates a workerhttp.ModelStepRunner with the
// platform's read-only context providers. Per model step it builds the Turn
// from the frozen run snapshot, runs the single agentcontext runner in declared
// provider order under the step token budget, injects the resulting fragments
// into the canonical request's system field and only then delegates to the real
// model-step runner. Required failures never reach the inner runner; optional
// failures are recorded in the step record's Omitted list and the step runs.
type agentContextStepRunner struct {
	inner    workerhttp.ModelStepRunner
	store    *store.S
	runner   *runner.T
	now      func() time.Time
	provider map[string]int

	mu    sync.Mutex
	steps map[string]*agentContextStepRecord
	runs  map[string]*agentContextRunState
}

// NewAgentContextModelStepRunner wraps a real model-step runner with the
// platform context providers. The composition root (AttachAgent) uses the same
// constructor; tests and other roots may call it directly with the providers
// returned by Platform.AgentContextProviders().
func NewAgentContextModelStepRunner(inner workerhttp.ModelStepRunner, st *store.S, providers []agentcontextapi.Provider, now func() time.Time) (workerhttp.ModelStepRunner, error) {
	return newAgentContextStepRunner(inner, st, providers, now)
}

func newAgentContextStepRunner(inner workerhttp.ModelStepRunner, st *store.S, providers []agentcontextapi.Provider, now func() time.Time) (*agentContextStepRunner, error) {
	if inner == nil || st == nil {
		return nil, errors.New("assembly: step context runner requires a model-step runner and the agent store")
	}
	if len(providers) == 0 {
		return nil, errors.New("assembly: step context runner requires at least one context provider")
	}
	if now == nil {
		now = time.Now
	}
	// One immutable runner owns provider order, dedupe and the token budget.
	// Restored-attempt keys are supplied per call through RunWithSeen.
	contextRunner, err := runner.New(runner.Deps{Providers: providers, LimitTokens: agentContextTokenBudget})
	if err != nil {
		return nil, fmt.Errorf("assembly: step context runner: %w", err)
	}
	rank := make(map[string]int, len(providers))
	for i, provider := range providers {
		rank[strings.TrimSpace(provider.Name())] = i
	}
	return &agentContextStepRunner{
		inner: inner, store: st, runner: contextRunner, now: now, provider: rank,
		steps: make(map[string]*agentContextStepRecord),
		runs:  make(map[string]*agentContextRunState),
	}, nil
}

var _ workerhttp.ModelStepRunner = (*agentContextStepRunner)(nil)

func agentContextStepKey(owner, runID, stepID string) string {
	return owner + "\x00" + runID + "\x00" + stepID
}

func agentContextRunKey(owner, runID string) string {
	return owner + "\x00" + runID
}

// ModelStep runs the context providers for this step and delegates the
// decorated request to the real model-step runner.
func (r *agentContextStepRunner) ModelStep(ctx context.Context, in workerhttp.ModelStepInput) (workerhttp.ModelStepOutput, error) {
	if r == nil || r.inner == nil || r.store == nil || r.runner == nil {
		return workerhttp.ModelStepOutput{}, &workerhttp.FrameError{Code: agentprotocol.CodeInternal, Message: "step context runner is not wired"}
	}
	if strings.TrimSpace(in.OwnerUserID) == "" || strings.TrimSpace(in.RunID) == "" || strings.TrimSpace(in.StepID) == "" {
		return workerhttp.ModelStepOutput{}, &workerhttp.FrameError{Code: agentprotocol.CodeInvalidValue, Message: "model-step identity is incomplete for step context"}
	}
	if err := validateAgentContextRequest(in.RequestJSON); err != nil {
		return workerhttp.ModelStepOutput{}, &workerhttp.FrameError{Code: agentprotocol.CodeInvalidValue, Message: "model request cannot carry step context"}
	}
	turn, err := r.loadTurn(ctx, in)
	if err != nil {
		return workerhttp.ModelStepOutput{}, err
	}
	digest := sha256.Sum256(in.RequestJSON)
	key := agentContextStepKey(in.OwnerUserID, in.RunID, in.StepID)
	if record, ok := r.cachedStep(key, digest, in.StepIndex); ok {
		// A retry of this durable step reuses the exact first decoration:
		// identical canonical bytes, identical Task fingerprint and no second
		// provider run or duplicate fragment injection.
		return r.delegate(ctx, in, record.request)
	}

	seen := r.runSeen(in.OwnerUserID, in.RunID)
	result, err := r.runner.RunWithSeen(ctx, turn, seen)
	if err != nil {
		// Required context failed: the step stops before any model/provider
		// call. Nothing is recorded as delivered.
		return workerhttp.ModelStepOutput{}, agentContextFrameError(err)
	}
	merged := r.mergeRun(in.OwnerUserID, in.RunID, result.Fragments)
	decorated, err := injectAgentContext(in.RequestJSON, renderAgentContext(merged))
	if err != nil {
		return workerhttp.ModelStepOutput{}, &workerhttp.FrameError{Code: agentprotocol.CodeInvalidValue, Message: "model request cannot carry step context"}
	}
	r.recordStep(key, digest, in.StepIndex, decorated, merged, result)
	return r.delegate(ctx, in, decorated)
}

func (r *agentContextStepRunner) delegate(ctx context.Context, in workerhttp.ModelStepInput, request []byte) (workerhttp.ModelStepOutput, error) {
	decorated := in
	decorated.RequestJSON = request
	return r.inner.ModelStep(ctx, decorated)
}

// loadTurn builds the read-only Turn from the frozen run snapshot. The owner,
// scope, session and selections come from the trusted snapshot row read with
// the owner/run binding; the worker frame only names the owner/run/step. A
// selection is a locator only: providers re-authorize every fetch.
func (r *agentContextStepRunner) loadTurn(ctx context.Context, in workerhttp.ModelStepInput) (agentcontextapi.Turn, error) {
	raw, err := r.store.GetRunSnapshot(ctx, in.OwnerUserID, in.RunID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return agentcontextapi.Turn{}, &workerhttp.FrameError{Code: agentprotocol.CodeRunNotFound, Message: "run snapshot not found"}
		}
		return agentcontextapi.Turn{}, &workerhttp.FrameError{Code: agentprotocol.CodeUnavailable, Message: "run snapshot is unavailable"}
	}
	var snapshot agentContextSnapshot
	if err := json.Unmarshal([]byte(raw), &snapshot); err != nil || snapshot.RunID != in.RunID ||
		snapshot.OwnerUserID != in.OwnerUserID || strings.TrimSpace(snapshot.SessionID) == "" ||
		strings.TrimSpace(snapshot.Scope.Type) == "" || strings.TrimSpace(snapshot.Scope.ID) == "" {
		return agentcontextapi.Turn{}, &workerhttp.FrameError{Code: agentprotocol.CodeDefinitionMismatch, Message: "frozen snapshot is invalid for step context"}
	}
	if in.StepIndex < 0 || in.StepIndex > 1<<30 {
		return agentcontextapi.Turn{}, &workerhttp.FrameError{Code: agentprotocol.CodeInvalidValue, Message: "model-step index is out of range for step context"}
	}
	turn := agentcontextapi.Turn{
		RunID: snapshot.RunID, SessionID: snapshot.SessionID, OwnerUserID: snapshot.OwnerUserID,
		Scope:      agentcontextapi.ScopeRef{Type: snapshot.Scope.Type, ID: snapshot.Scope.ID},
		Selections: make([]agentcontextapi.Selection, 0, len(snapshot.Input.Selections)),
		StepIndex:  int(in.StepIndex),
	}
	for _, selection := range snapshot.Input.Selections {
		turn.Selections = append(turn.Selections, agentcontextapi.Selection{ID: selection.ID, Kind: selection.Kind, Ref: selection.Ref})
	}
	if len(turn.Selections) == 0 {
		turn.Selections = nil
	}
	return turn, nil
}

func (r *agentContextStepRunner) cachedStep(key string, digest [32]byte, stepIndex int64) (agentContextStepRecord, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	record, ok := r.steps[key]
	if !ok {
		return agentContextStepRecord{}, false
	}
	now := r.now().UTC()
	if now.Sub(record.touched) > agentContextCacheTTL {
		delete(r.steps, key)
		return agentContextStepRecord{}, false
	}
	if record.baseDigest != digest || record.stepIndex != stepIndex {
		return agentContextStepRecord{}, false
	}
	record.touched = now
	return *record, true
}

func (r *agentContextStepRunner) recordStep(key string, digest [32]byte, stepIndex int64, request []byte, fragments []agentcontextapi.Fragment, result agentcontextapi.Result) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now().UTC()
	used := 0
	for _, fragment := range fragments {
		used += fragment.Tokens
	}
	r.steps[key] = &agentContextStepRecord{
		baseDigest: digest, stepIndex: stepIndex,
		request:   append([]byte(nil), request...),
		fragments: append([]agentcontextapi.Fragment(nil), fragments...),
		omitted:   append([]agentcontextapi.Omitted(nil), result.Omitted...),
		used:      used, touched: now,
	}
	r.evictStepsLocked(now)
}

// runSeen returns the fragment keys already delivered to earlier steps of this
// run. They are passed to the runner as Seen so unchanged fragments are omitted
// as duplicates and carried forward by mergeRun instead of being injected twice.
func (r *agentContextStepRunner) runSeen(owner, runID string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := agentContextRunKey(owner, runID)
	state, ok := r.runs[key]
	if !ok {
		return nil
	}
	now := r.now().UTC()
	if now.Sub(state.touched) > agentContextCacheTTL {
		delete(r.runs, key)
		return nil
	}
	seen := make([]string, 0, len(state.seen))
	for k := range state.seen {
		seen = append(seen, k)
	}
	sort.Strings(seen)
	return seen
}

// mergeRun accepts the fragments the runner did not omit this step, merges them
// with the run's previously delivered fragments (same fragment ID is replaced
// in place, new IDs are appended) and returns the canonical ordered set that
// renders the step context.
func (r *agentContextStepRunner) mergeRun(owner, runID string, accepted []agentcontextapi.Fragment) []agentcontextapi.Fragment {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := agentContextRunKey(owner, runID)
	now := r.now().UTC()
	state, ok := r.runs[key]
	if !ok || now.Sub(state.touched) > agentContextCacheTTL {
		state = &agentContextRunState{seen: make(map[string]bool)}
		r.runs[key] = state
	}
	// A fragment whose ID is replaced by new content supersedes its old key:
	// the old key must no longer look "already delivered" or a later revert to
	// the old content would be dropped as a duplicate.
	for _, fragment := range accepted {
		newKey := fragment.Key
		if newKey == "" {
			newKey = fragment.ID
		}
		for _, existing := range state.fragments {
			oldKey := existing.Key
			if oldKey == "" {
				oldKey = existing.ID
			}
			if existing.ID == fragment.ID && oldKey != newKey {
				delete(state.seen, oldKey)
			}
		}
	}
	state.fragments = mergeContextFragments(state.fragments, accepted, r.provider)
	for _, fragment := range accepted {
		seenKey := fragment.Key
		if seenKey == "" {
			seenKey = fragment.ID
		}
		state.seen[seenKey] = true
	}
	state.touched = now
	r.evictRunsLocked(now)
	return append([]agentcontextapi.Fragment(nil), state.fragments...)
}

func (r *agentContextStepRunner) evictStepsLocked(now time.Time) {
	for key, record := range r.steps {
		if now.Sub(record.touched) > agentContextCacheTTL {
			delete(r.steps, key)
		}
	}
	for len(r.steps) > agentContextMaxStepRecords {
		oldestKey, oldest := "", time.Time{}
		for key, record := range r.steps {
			if oldestKey == "" || record.touched.Before(oldest) {
				oldestKey, oldest = key, record.touched
			}
		}
		delete(r.steps, oldestKey)
	}
}

func (r *agentContextStepRunner) evictRunsLocked(now time.Time) {
	for key, state := range r.runs {
		if now.Sub(state.touched) > agentContextCacheTTL {
			delete(r.runs, key)
		}
	}
	for len(r.runs) > agentContextMaxRunStates {
		oldestKey, oldest := "", time.Time{}
		for key, state := range r.runs {
			if oldestKey == "" || state.touched.Before(oldest) {
				oldestKey, oldest = key, state.touched
			}
		}
		delete(r.runs, oldestKey)
	}
}

// contextRecord exposes one finalized step decoration for tests and
// diagnostics (fragments, omissions and tokens that shaped the request).
func (r *agentContextStepRunner) contextRecord(owner, runID, stepID string) (agentContextStepRecord, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	record, ok := r.steps[agentContextStepKey(owner, runID, stepID)]
	if !ok {
		return agentContextStepRecord{}, false
	}
	return *record, true
}

// mergeContextFragments merges accepted fragments over the previously delivered
// set: a fragment with an existing ID replaces it, a new ID is appended, and the
// result is ordered by declared provider order then fragment ID so the rendered
// context text is stable across steps, retries and restored attempts.
func mergeContextFragments(prior, accepted []agentcontextapi.Fragment, rank map[string]int) []agentcontextapi.Fragment {
	byID := make(map[string]agentcontextapi.Fragment, len(prior)+len(accepted))
	for _, fragment := range prior {
		byID[fragment.ID] = fragment
	}
	for _, fragment := range accepted {
		byID[fragment.ID] = fragment
	}
	out := make([]agentcontextapi.Fragment, 0, len(byID))
	for _, fragment := range byID {
		out = append(out, fragment)
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, iok := rank[strings.TrimSpace(out[i].Provider)]
		rj, jok := rank[strings.TrimSpace(out[j].Provider)]
		if !iok {
			ri = len(rank) + 1
		}
		if !jok {
			rj = len(rank) + 1
		}
		if ri != rj {
			return ri < rj
		}
		if out[i].Provider != out[j].Provider {
			return out[i].Provider < out[j].Provider
		}
		if out[i].ID != out[j].ID {
			return out[i].ID < out[j].ID
		}
		return out[i].Key < out[j].Key
	})
	return out
}

// renderAgentContext turns the ordered fragments into the system block injected
// into the model request. The block is deterministic for the same fragment set.
func renderAgentContext(fragments []agentcontextapi.Fragment) string {
	if len(fragments) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(agentContextBlockOpen)
	b.WriteString("\nRead-only context assembled for this step. It carries no authority; tools still authorize every call.")
	for _, fragment := range fragments {
		title := strings.TrimSpace(fragment.Title)
		if title == "" {
			title = fragment.ID
		}
		b.WriteString("\n\n## ")
		b.WriteString(title)
		if provider := strings.TrimSpace(fragment.Provider); provider != "" {
			b.WriteString(" (")
			b.WriteString(provider)
			b.WriteString(")")
		}
		b.WriteString("\n")
		b.WriteString(fragment.Text)
	}
	b.WriteString("\n")
	b.WriteString(agentContextBlockClose)
	return b.String()
}

// validateAgentContextRequest checks the canonical request shape the decorator
// can carry context in before any provider is asked to read: a JSON object with
// an optional string "system" field. StoreControl already canonicalized the
// worker frame; this keeps a hand-built or future malformed request from
// reaching providers or the real runner.
func validateAgentContextRequest(requestJSON []byte) error {
	var request map[string]json.RawMessage
	if err := json.Unmarshal(requestJSON, &request); err != nil || request == nil {
		return fmt.Errorf("model request must be a JSON object")
	}
	if raw, ok := request["system"]; ok {
		var system string
		if err := json.Unmarshal(raw, &system); err != nil {
			return fmt.Errorf("model request system must be a string")
		}
	}
	return nil
}

// injectAgentContext appends the context block to the canonical request's
// system string. Every other request field (messages, tools, resolved_tools,
// max_output_tokens and any future field) is carried through untouched; the
// result is a deterministic key-sorted object so the Task input fingerprint is
// stable for identical inputs.
func injectAgentContext(requestJSON []byte, block string) ([]byte, error) {
	if block == "" {
		return append([]byte(nil), requestJSON...), nil
	}
	var request map[string]json.RawMessage
	if err := json.Unmarshal(requestJSON, &request); err != nil || request == nil {
		return nil, fmt.Errorf("model request must be a JSON object")
	}
	var base string
	if raw, ok := request["system"]; ok {
		if err := json.Unmarshal(raw, &base); err != nil {
			return nil, fmt.Errorf("model request system must be a string")
		}
	}
	system := block
	if strings.TrimSpace(base) != "" {
		system = base + "\n\n" + block
	}
	encoded, err := json.Marshal(system)
	if err != nil {
		return nil, err
	}
	request["system"] = encoded
	return json.Marshal(request)
}

// agentContextFrameError classifies a context runner failure into the worker
// frame taxonomy without leaking provider prose. Required omissions and
// over-budget stop the step; a failed required provider is reported as
// unavailable so the worker's bounded retry may re-read the read-only context.
func agentContextFrameError(err error) error {
	var frame *workerhttp.FrameError
	if errors.As(err, &frame) {
		return frame
	}
	switch {
	case errors.Is(err, context.Canceled):
		return &workerhttp.FrameError{Code: agentprotocol.CodeCanceled, Message: "step context was canceled"}
	case errors.Is(err, context.DeadlineExceeded):
		return &workerhttp.FrameError{Code: agentprotocol.CodeTimeout, Message: "step context timed out"}
	case errors.Is(err, agentcontextapi.ErrRequiredMissing):
		return &workerhttp.FrameError{Code: agentprotocol.CodeUnavailable, Message: "required step context is unavailable"}
	case errors.Is(err, agentcontextapi.ErrBudgetExceeded):
		return &workerhttp.FrameError{Code: agentprotocol.CodeInvalidValue, Message: "required step context exceeds the step context budget"}
	case errors.Is(err, agentcontextapi.ErrProviderFailed):
		return &workerhttp.FrameError{Code: agentprotocol.CodeUnavailable, Message: "required step context provider failed"}
	case errors.Is(err, agentcontextapi.ErrInvalid):
		return &workerhttp.FrameError{Code: agentprotocol.CodeInternal, Message: "step context is misconfigured"}
	default:
		return &workerhttp.FrameError{Code: agentprotocol.CodeInternal, Message: "step context could not be prepared"}
	}
}
