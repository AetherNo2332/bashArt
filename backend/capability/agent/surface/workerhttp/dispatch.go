package workerhttp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	agentapi "bashart/backend/capability/agent/api"
	"bashart/backend/capability/agent/api/dto"
	"bashart/backend/capability/agent/snapshot"
	"bashart/backend/capability/agent/store"
	identityapi "bashart/backend/capability/identity/api"
	taskapi "bashart/backend/capability/task/api"
)

// DispatcherDeps is the dispatch tick's external dependency statement: the
// agent store, the server-side definition resolver and scope gate, the identity
// principal issuer and the Task control-lease submitter.
type DispatcherDeps struct {
	Store              *store.S
	Definitions        agentapi.DefinitionResolver
	Scopes             agentapi.ScopeGate
	TaskPrincipal      func(ctx context.Context, userID string) (identityapi.Principal, error)
	SubmitControlLease func(ctx context.Context, principal taskapi.Principal, submission taskapi.Submission) (taskapi.Handle, error)
	Now                func() time.Time
	NewID              func() (string, error)
}

// Dispatcher turns ready queued messages into a Run plus its unbilled
// agent.run control lease. The durable order is:
//
//	claim message -> resolve definition/scope -> build frozen snapshot ->
//	insert Run + snapshot + queue binding atomically -> submit the deterministic
//	agent.run:<runID> Task -> bind the returned Task id to the Run.
//
// Every interruption point is resumable from durable state: a claimed message
// without a run is bound again, a queued run without a Task is submitted again
// with the same idempotency key, and a Task accepted before a lost response is
// found by that same key. A tick never creates a second Run for one message.
type Dispatcher struct {
	deps DispatcherDeps
	snap *snapshot.T
}

// NewDispatcher validates the dependency statement.
func NewDispatcher(deps DispatcherDeps) (*Dispatcher, error) {
	if deps.Store == nil || deps.Definitions == nil || deps.Scopes == nil ||
		deps.TaskPrincipal == nil || deps.SubmitControlLease == nil || deps.Now == nil || deps.NewID == nil {
		return nil, errors.New("agent/workerhttp: dispatcher requires Store, Definitions, Scopes, TaskPrincipal, SubmitControlLease, Now and NewID")
	}
	snap, err := snapshot.New(snapshot.Deps{})
	if err != nil {
		return nil, err
	}
	return &Dispatcher{deps: deps, snap: snap}, nil
}

func identityToTaskPrincipal(p identityapi.Principal) taskapi.Principal {
	caps := make([]string, 0, len(p.Capabilities))
	for _, c := range p.Capabilities {
		caps = append(caps, string(c))
	}
	return taskapi.Principal{
		UserID: p.UserID, SessionID: p.SessionID, OwnerKind: p.OwnerKind, Actor: p.Actor,
		Role: p.Role, Status: p.Status, Capabilities: caps, IssuedAt: p.IssuedAt, ExpiresAt: p.ExpiresAt,
	}
}

func controlSubmission(runID, owner string) taskapi.Submission {
	return taskapi.Submission{
		Target: taskapi.Target{Kind: "agent", ID: owner}, ConsumerKind: "agent",
		BusinessRef: runID, IdempotencyKey: "agent.run:" + runID,
		Intent: taskapi.Intent{Capability: "agent.run", Operation: "run"},
	}
}

// resolveForRun resolves the exact definition version bound to the durable
// session/run and the enabled scope type. It never accepts a wire-supplied
// owner, scope or definition.
func (d *Dispatcher) resolveForRun(ctx context.Context, owner, scopeType, scopeID, defID string, defVersion int, msg *store.Message) (agentapi.RunDefinition, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(scopeType) == "" || strings.TrimSpace(scopeID) == "" {
		return agentapi.RunDefinition{}, fmt.Errorf("%w: owner and effective scope are required", agentapi.ErrInvalid)
	}
	scope := dto.ScopeRef{Type: scopeType, ID: scopeID}
	caller := dto.Caller{UserID: owner}
	if err := d.deps.Scopes.CheckScope(ctx, caller, scope); err != nil {
		return agentapi.RunDefinition{}, err
	}
	def, err := d.deps.Definitions.Resolve(ctx, agentapi.ResolveDefinitionRequest{
		Scope: scope, DefinitionID: defID, Version: defVersion,
	})
	if err != nil {
		return agentapi.RunDefinition{}, err
	}
	if def.ID != defID || def.Version != defVersion {
		return agentapi.RunDefinition{}, fmt.Errorf("%w: session binds %s@v%d, resolver returned %s@v%d",
			agentapi.ErrDefinitionMismatch, defID, defVersion, def.ID, def.Version)
	}
	if msg != nil && strings.TrimSpace(msg.ModelID) != "" && msg.ModelID != def.ModelID {
		return agentapi.RunDefinition{}, fmt.Errorf("%w: message model %q is not the definition model %q",
			agentapi.ErrDefinitionMismatch, msg.ModelID, def.ModelID)
	}
	if _, err := d.snap.EffectiveSkills(def, "[]"); err != nil {
		return agentapi.RunDefinition{}, fmt.Errorf("%w: %v", agentapi.ErrDefinitionMismatch, err)
	}
	return def, nil
}

// buildSnapshot resolves the session-bound definition and projects the fully
// frozen initial snapshot for one tentatively identified run.
func (d *Dispatcher) buildSnapshot(ctx context.Context, run store.Run, msg store.Message) (string, []byte, error) {
	sess, err := d.deps.Store.GetSession(ctx, run.UserID, run.SessionID)
	if err != nil {
		return "", nil, err
	}
	if sess.ScopeType != run.ScopeType || sess.ScopeID != run.ScopeID ||
		sess.DefinitionID != run.DefinitionID || sess.DefinitionVersion != run.DefinitionVersion {
		return "", nil, fmt.Errorf("%w: run scope/definition does not match its session binding", agentapi.ErrDefinitionMismatch)
	}
	// Rebuild the confirmed recovery branch from durable prior-run state:
	// user messages, persisted tool batch states, terminal text and the latest
	// confirmed checkpoint. The new run's user message is appended as the leaf
	// and is not marked injected until its own run delivers it.
	recovery, err := d.buildRecovery(ctx, run)
	if err != nil {
		return "", nil, err
	}
	def, err := d.resolveForRun(ctx, run.UserID, run.ScopeType, run.ScopeID, run.DefinitionID, run.DefinitionVersion, &msg)
	if err != nil {
		return "", nil, err
	}
	skills, err := d.snap.EffectiveSkills(def, msg.SkillIDsJSON)
	if err != nil {
		return "", nil, fmt.Errorf("%w: %v", agentapi.ErrDefinitionMismatch, err)
	}
	body, err := d.snap.Build(snapshot.Input{
		RunID: run.ID, SessionID: run.SessionID, OwnerUserID: run.UserID, MessageID: msg.ID,
		ScopeType: run.ScopeType, ScopeID: run.ScopeID, Text: msg.Text,
		SelectionsJSON: msg.SelectionsJSON, BudgetMicrocredits: msg.BudgetMicrocredits, Definition: def,
		Recovery: recovery,
	})
	if err != nil {
		return "", nil, fmt.Errorf("%w: %v", agentapi.ErrDefinitionMismatch, err)
	}
	return skills, body, nil
}

// verifyFrozenRun checks that an already persisted run still resolves to the
// exact definition version and tool catalog that produced its snapshot. It is
// the drift check used before a control Task is (re)submitted.
func (d *Dispatcher) verifyFrozenRun(ctx context.Context, run store.Run) error {
	if run.Status != "queued" {
		return nil
	}
	raw, err := d.deps.Store.GetRunSnapshot(ctx, run.UserID, run.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("%w: queued run has no frozen snapshot", agentapi.ErrDefinitionMismatch)
		}
		return err
	}
	msg, err := d.deps.Store.GetMessage(ctx, run.UserID, run.MessageID)
	if err != nil {
		return err
	}
	if msg.SessionID != run.SessionID || msg.Status != "claimed" {
		return fmt.Errorf("%w: run message is not the claimed message of this session", agentapi.ErrDefinitionMismatch)
	}
	_, expected, err := d.buildSnapshot(ctx, run, msg)
	if err != nil {
		return err
	}
	if string(expected) != raw {
		return fmt.Errorf("%w: frozen snapshot differs from the current definition/tool catalog", agentapi.ErrDefinitionMismatch)
	}
	return nil
}

// errDispatchOwnerInactive classifies the trusted account gate refusing an
// owner. A Tick skips that owner without touching its durable queued/claimed
// rows: nothing is dispatched, no error aborts dispatch for other owners, and a
// re-activated account's work can still be picked up by a later tick.
var errDispatchOwnerInactive = errors.New("agent/workerhttp: owner is not active")

// activeTaskPrincipal mints and verifies the live background principal for the
// run owner. It is called before claiming, before an initial snapshot is
// persisted and again before every control Task submit, so a suspended account
// cannot make work claimable or callable.
func (d *Dispatcher) activeTaskPrincipal(ctx context.Context, userID string) (taskapi.Principal, error) {
	principal, err := d.deps.TaskPrincipal(ctx, userID)
	if err != nil {
		// identity answers a missing or suspended account with classified
		// authentication/authorization errors. Only those mean "not active";
		// any other failure stays an error so the caller does not mistake an
		// identity outage for a suspended owner.
		if errors.Is(err, identityapi.ErrDenied) || errors.Is(err, identityapi.ErrUnauthenticated) {
			return taskapi.Principal{}, errDispatchOwnerInactive
		}
		return taskapi.Principal{}, err
	}
	if principal.UserID != userID || principal.Status != "active" {
		return taskapi.Principal{}, errDispatchOwnerInactive
	}
	return identityToTaskPrincipal(principal), nil
}

// submitControlLeaseWithPrincipal creates or finds the unbilled agent.run
// control Task for the run using the deterministic idempotency key and business
// ref, then binds its Task id to the run in the agent store. A response lost
// after Task acceptance converges on the same Task on the next tick; no second
// Run is ever created for that.
func (d *Dispatcher) submitControlLeaseWithPrincipal(ctx context.Context, run store.Run, principal taskapi.Principal) error {
	handle, err := d.deps.SubmitControlLease(ctx, principal, controlSubmission(run.ID, run.UserID))
	if err != nil {
		return fmt.Errorf("agent/workerhttp: submit run control lease for %s: %w", run.ID, err)
	}
	if strings.TrimSpace(handle.TaskID) == "" {
		return fmt.Errorf("agent/workerhttp: submit run control lease for %s returned no task id", run.ID)
	}
	if err := d.deps.Store.BindRunControlTask(ctx, run.UserID, run.ID, handle.TaskID); err != nil {
		return fmt.Errorf("agent/workerhttp: bind control task %s to run %s: %w", handle.TaskID, run.ID, err)
	}
	return nil
}

// submitControlLease re-verifies the active owner principal, then submits the
// deterministic Task for an already frozen run.
func (d *Dispatcher) submitControlLease(ctx context.Context, run store.Run) error {
	principal, err := d.activeTaskPrincipal(ctx, run.UserID)
	if err != nil {
		return err
	}
	return d.submitControlLeaseWithPrincipal(ctx, run, principal)
}

// dispatchClaimedMessage completes the claim -> run+snapshot -> control Task
// sequence for one already claimed message. It returns true only when this
// tick created or found the control Task and bound it to the Run.
func (d *Dispatcher) dispatchClaimedMessage(ctx context.Context, item store.DispatchableMessage) (bool, error) {
	q, _, err := d.deps.Store.GetQueue(ctx, item.UserID, item.SessionID)
	if err != nil {
		return false, err
	}
	if q.ActiveRunID != "" || (q.Paused && !item.Promoted) {
		return false, nil
	}
	msg, err := d.deps.Store.GetMessage(ctx, item.UserID, item.MessageID)
	if err != nil {
		return false, err
	}
	if msg.SessionID != item.SessionID || msg.Status != "claimed" {
		return false, nil
	}
	sess, err := d.deps.Store.GetSession(ctx, item.UserID, item.SessionID)
	if err != nil {
		return false, err
	}
	runID, err := d.deps.NewID()
	if err != nil {
		return false, err
	}
	tentative := store.Run{
		ID: runID, SessionID: sess.ID, UserID: item.UserID,
		ScopeType: sess.ScopeType, ScopeID: sess.ScopeID, MessageID: msg.ID,
		Model: msg.ModelID, SkillIDsJSON: msg.SkillIDsJSON, BudgetMicrocredits: msg.BudgetMicrocredits,
		DefinitionID: sess.DefinitionID, DefinitionVersion: sess.DefinitionVersion,
	}
	// Authorization precedes resolution and persistence: only an active,
	// authorized owner can turn a claimed message into a frozen run snapshot.
	principal, err := d.activeTaskPrincipal(ctx, item.UserID)
	if err != nil {
		return false, err
	}
	def, err := d.resolveForRun(ctx, tentative.UserID, tentative.ScopeType, tentative.ScopeID,
		tentative.DefinitionID, tentative.DefinitionVersion, &msg)
	if err != nil {
		return false, err
	}
	skills, body, err := d.buildSnapshot(ctx, tentative, msg)
	if err != nil {
		return false, err
	}
	seed := store.Run{ID: runID, Model: def.ModelID, SkillIDsJSON: skills}
	run, err := d.deps.Store.StartRunForMessageWithSnapshot(ctx, item.UserID, item.SessionID, msg.ID, seed, string(body))
	if err != nil {
		if errors.Is(err, store.ErrConflict) || errors.Is(err, store.ErrQueuePaused) {
			// Another instance won the bind, or the queue was paused before the
			// run could be created. Do not start a second run.
			return false, nil
		}
		return false, err
	}
	if run.Model == "" {
		run.Model = def.ModelID
	}
	if err := d.submitControlLeaseWithPrincipal(ctx, run, principal); err != nil {
		return false, err
	}
	return true, nil
}

// Tick advances up to limit dispatchable runs. A tick error after a durable
// intermediate state is safe: the next tick resumes from the store. An owner
// whose trusted account gate refuses is skipped: its queued or already-claimed
// rows stay durable with no Run and no control Task, and a later tick picks
// them up again once the account is active. A skipped owner never aborts
// dispatch for other owners.
func (d *Dispatcher) Tick(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	// Scan a wider candidate window than the work budget so suspended owners at
	// the head of the durable order do not starve active owners behind them.
	// The store queries cap a single page at 200.
	scan := limit
	if scan < 200 {
		scan = 200
	}
	// A classified "this owner may not dispatch now" answer from the identity
	// gate (or from the store's matching gate) is a skip, never a tick failure.
	skipOwner := func(err error) bool {
		return errors.Is(err, errDispatchOwnerInactive) || errors.Is(err, store.ErrOwnerInactive) ||
			errors.Is(err, taskapi.ErrDenied)
	}
	processed := 0

	// 1. Resume the "claimed message, no Run yet" crash window.
	claimed, err := d.deps.Store.NextClaimedMessagesWithoutRun(ctx, scan)
	if err != nil {
		return processed, err
	}
	for _, item := range claimed {
		if processed >= limit {
			break
		}
		if _, err := d.activeTaskPrincipal(ctx, item.UserID); err != nil {
			if errors.Is(err, errDispatchOwnerInactive) {
				continue
			}
			return processed, err
		}
		ok, err := d.dispatchClaimedMessage(ctx, item)
		if err != nil {
			if skipOwner(err) {
				continue
			}
			return processed, err
		}
		if ok {
			processed++
		}
	}

	// 2. Claim fresh queued messages (revision CAS + pause/promote policy).
	if processed < limit {
		ready, err := d.deps.Store.NextDispatchableMessages(ctx, scan)
		if err != nil {
			return processed, err
		}
		for _, item := range ready {
			if processed >= limit {
				break
			}
			if _, err := d.activeTaskPrincipal(ctx, item.UserID); err != nil {
				if errors.Is(err, errDispatchOwnerInactive) {
					continue
				}
				return processed, err
			}
			q, _, err := d.deps.Store.GetQueue(ctx, item.UserID, item.SessionID)
			if err != nil {
				return processed, err
			}
			msg, err := d.deps.Store.ClaimQueuedMessage(ctx, item.UserID, item.SessionID, item.MessageID, q.Revision)
			if err != nil {
				if errors.Is(err, store.ErrConflict) || errors.Is(err, store.ErrQueuePaused) || errors.Is(err, store.ErrOwnerInactive) {
					continue
				}
				return processed, err
			}
			ok, err := d.dispatchClaimedMessage(ctx, store.DispatchableMessage{
				UserID: item.UserID, SessionID: item.SessionID, MessageID: msg.ID, Promoted: msg.Promoted,
			})
			if err != nil {
				if skipOwner(err) {
					continue
				}
				return processed, err
			}
			if ok {
				processed++
			}
		}
	}

	// 3. Resume the "Run bound, control Task missing or response lost" crash
	// windows. The deterministic idempotency key returns the same Task if it
	// was already accepted. An owner suspended before the control Task exists
	// keeps the frozen Run queued without submitting anything new.
	if processed < limit {
		runs, err := d.deps.Store.NextQueuedRunsWithoutControlTask(ctx, scan)
		if err != nil {
			return processed, err
		}
		for _, run := range runs {
			if processed >= limit {
				break
			}
			if _, err := d.activeTaskPrincipal(ctx, run.UserID); err != nil {
				if errors.Is(err, errDispatchOwnerInactive) {
					continue
				}
				return processed, err
			}
			if err := d.verifyFrozenRun(ctx, run); err != nil {
				return processed, err
			}
			if err := d.submitControlLease(ctx, run); err != nil {
				if skipOwner(err) {
					// The account was suspended between the pre-check and the
					// Task submit; leave the already-frozen Run queued.
					continue
				}
				return processed, err
			}
			processed++
		}
	}
	return processed, nil
}
