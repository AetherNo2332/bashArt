package store

import (
	"encoding/json"
	"errors"

	"gorm.io/gorm"
	"yingce/backend/internal/agent/runlife"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// RunReader adapts root-task and execution rows to the runlife read policy.
// Checkpoint state stays generic and is decoded by the caller's single codec;
// the reader never imports the bootstrap state shape.
type RunReader[Root, Execution, State any] struct {
	Repo      *repository.Repository
	Decode    func(*model.CloudAgentExecution) (Execution, error)
	RootFacts func(Root) (version int, idempotencyKey string)
	Request   func(Execution) agentruntime.CloudAgentRequest
	Project   func(runlife.ReadDecision, Root, Execution) State
}

// RunRef is one readable run plus the caller's projected view state.
type RunRef[State any] struct {
	UserID     string
	Identity   runlife.ReadIdentity
	LegacyTask *model.Task
	State      State
}

// NewRunReader binds the caller's codec and projection to the repository rows.
func NewRunReader[Root, Execution, State any](repo *repository.Repository, decode func(*model.CloudAgentExecution) (Execution, error), rootFacts func(Root) (int, string), request func(Execution) agentruntime.CloudAgentRequest, project func(runlife.ReadDecision, Root, Execution) State) RunReader[Root, Execution, State] {
	return RunReader[Root, Execution, State]{Repo: repo, Decode: decode, RootFacts: rootFacts, Request: request, Project: project}
}

type runReadHost[Root, Execution any] struct {
	repo      *repository.Repository
	decode    func(*model.CloudAgentExecution) (Execution, error)
	rootFacts func(Root) (int, string)
	request   func(Execution) agentruntime.CloudAgentRequest
	task      *model.Task
	root      Root
	execution Execution
}

func (h *runReadHost[Root, Execution]) Missing(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}

func (h *runReadHost[Root, Execution]) Root(userID, id string) (runlife.RootTaskRead, error) {
	task, err := h.repo.TaskForUser(userID, id)
	if err != nil {
		return runlife.RootTaskRead{}, err
	}
	if task == nil {
		return runlife.RootTaskRead{}, runlife.ErrUnavailable
	}
	h.task = task
	var input struct {
		Agent Root `json:"cloudAgent"`
	}
	decodeErr := json.Unmarshal([]byte(task.InputJSON), &input)
	h.root = input.Agent
	version, idempotencyKey := h.rootFacts(input.Agent)
	return runlife.RootTaskRead{
		Identity:       runlife.ReadIdentity{ID: task.ID, CanvasID: task.ProjectID, Status: string(task.Status), Model: task.Model, CreatedAt: task.CreatedAt, UpdatedAt: task.UpdatedAt},
		Operation:      task.Operation,
		InputVersion:   version,
		IdempotencyKey: idempotencyKey,
		DecodeError:    decodeErr,
	}, nil
}

func (h *runReadHost[Root, Execution]) Execution(userID, id string) (runlife.ExecutionRead, error) {
	run, err := h.repo.CloudAgent(userID, id)
	if err != nil {
		return runlife.ExecutionRead{}, err
	}
	if run == nil {
		return runlife.ExecutionRead{}, runlife.ErrUnavailable
	}
	state, decodeErr := h.decode(run)
	h.execution = state
	return runlife.ExecutionRead{
		Identity:    runlife.ReadIdentity{ID: run.ID, CanvasID: run.CanvasID, Status: run.Status, CreatedAt: run.CreatedAt, UpdatedAt: run.UpdatedAt},
		Request:     h.request(state),
		DecodeError: decodeErr,
	}, nil
}

// Resolve retains the root-input-first decision, legacy task capture and the
// caller's projection without exposing an untyped checkpoint.
func (r RunReader[Root, Execution, State]) Resolve(userID, id string) (RunRef[State], error) {
	if r.Repo == nil || r.Decode == nil || r.RootFacts == nil || r.Request == nil || r.Project == nil {
		return RunRef[State]{}, runlife.ErrUnavailable
	}
	host := &runReadHost[Root, Execution]{repo: r.Repo, decode: r.Decode, rootFacts: r.RootFacts, request: r.Request}
	decision, err := runlife.ReadRun(host, userID, id)
	if err != nil {
		return RunRef[State]{}, err
	}
	var legacy *model.Task
	if decision.Legacy {
		legacy = host.task
	}
	return RunRef[State]{
		UserID:     userID,
		Identity:   decision.Identity,
		LegacyTask: legacy,
		State:      r.Project(decision, host.root, host.execution),
	}, nil
}

// LoadReadable preserves the read-only seeding fallback for a legacy root task
// whose execution row has not been materialized yet.
func (r RunReader[Root, Execution, State]) LoadReadable(userID, id string, seed func(*model.Task, State) error) (RunRef[State], error) {
	if seed == nil {
		return RunRef[State]{}, runlife.ErrUnavailable
	}
	ref, err := r.Resolve(userID, id)
	if err != nil {
		return RunRef[State]{}, err
	}
	err = runlife.EnsureReadableExecution(ref.LegacyTask != nil, func() error {
		_, err := r.Repo.CloudAgent(userID, id)
		return err
	}, func(err error) bool {
		return errors.Is(err, gorm.ErrRecordNotFound)
	}, func() error {
		return seed(ref.LegacyTask, ref.State)
	})
	if err != nil {
		return RunRef[State]{}, err
	}
	return ref, nil
}

// ChangedSince keeps idle streams on the persisted revision instead of a
// process-local notification.
func (r RunReader[Root, Execution, State]) ChangedSince(userID, id string, revision int64) (bool, error) {
	if r.Repo == nil {
		return false, runlife.ErrUnavailable
	}
	current, err := r.Repo.CloudAgentRevision(userID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, kernel.NotFound("Agent 运行不存在")
	}
	if err != nil {
		return false, err
	}
	return current != revision, nil
}

// Require validates ownership and readability without exposing a checkpoint.
func (r RunReader[Root, Execution, State]) Require(userID, id string) error {
	_, err := r.Resolve(userID, id)
	return err
}
