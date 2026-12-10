package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
)

// These hooks only access shared checkpoint/canonical and original lifecycle
// authority. All media decisions execute in mediaflow or the cmd adapters.
type step17MediaHooks struct {
	Snapshot             func(*model.CloudAgentExecution) (mediaflow.Run, error)
	Apply                func(*model.CloudAgentExecution, mediaflow.Commit) error
	RecordCompletion     func(*repository.Repository, *model.CloudAgentExecution, string, string) error
	RecordCanvasMutation func(*repository.Repository, *model.CloudAgentExecution, canvasruntime.Mutation) error
	StartRunner          func(string, string, func(context.Context) error) error
	Terminate            func(mediaflow.Run, string) error
	FinishCleanup        func(context.Context, mediaflow.Run) error
	VerifyDirectory      func(mediaflow.Run) error
}

type step17MediaTransaction struct {
	host       *step17MediaHost
	repo       *repository.Repository
	row        *model.CloudAgentExecution
	run        mediaflow.Run
	documents  *step17MediaDocuments
	references *step17MediaReferences
}

func (tx *step17MediaTransaction) Current() mediaflow.Run { return tx.run }
func (tx *step17MediaTransaction) Commit(c mediaflow.Commit) error {
	if tx == nil || tx.host == nil || tx.host.svc == nil || tx.row == nil {
		return mediaflow.ErrUnavailable
	}
	return tx.host.svc.ApplyAgentMediaCommit(tx.row, c)
}
func (tx *step17MediaTransaction) Documents() mediaflow.DocumentStore  { return tx.documents }
func (tx *step17MediaTransaction) References() mediaflow.ReferencePort { return tx.references }
func (tx *step17MediaTransaction) SaveDocument(before mediaflow.Document, next json.RawMessage) error {
	return tx.documents.SaveDocument(before, next)
}
func (tx *step17MediaTransaction) CommitTask(task *model.Task, order *model.BillingOrder, policy platform.RuntimePolicySetting) error {
	if tx.host.svc.CommitTransactionTask == nil {
		return mediaflow.ErrUnavailable
	}
	return tx.host.svc.CommitTransactionTask(tx.repo, task, order, policy, nil)
}
func (tx *step17MediaTransaction) LeaseResources(userID, runID, ownerID string, ids []string, expiry time.Time) error {
	return tx.repo.UpsertCloudAgentResourceLeases(userID, runID, ownerID, ids, expiry)
}
func (tx *step17MediaTransaction) ReleaseResources(userID, ownerID string) error {
	return tx.repo.ReleaseCloudAgentResourceLeases(userID, ownerID)
}
func (tx *step17MediaTransaction) SaveDiagnostic(userID, taskID, value string) error {
	return tx.repo.UpdateTaskExecutionDiagnostic(userID, taskID, value)
}
func (tx *step17MediaTransaction) GenerationFacts(task *model.Task) (json.RawMessage, error) {
	if task == nil {
		return nil, mediaflow.ErrUnavailable
	}
	return json.Marshal(taskmod.Diagnostic(tx.repo, task))
}
func (tx *step17MediaTransaction) SettleGeneration(userID, batchID, taskID string, outcome json.RawMessage) error {
	if !json.Valid(outcome) {
		return mediaflow.ErrUnavailable
	}
	if batchID == "" {
		batch, err := tx.repo.AgentGenerationBatchBySourceRun(userID, tx.run.RunID)
		if err != nil {
			if tx.repo.IsMissing(err) {
				return nil
			}
			return err
		}
		batchID = batch.ID
	}
	_, _, err := tx.repo.SettleAgentGenerationBatchTask(userID, batchID, taskID, outcome)
	return err
}
func (tx *step17MediaTransaction) RecordMutation(m mediaflow.Mutation) error {
	if tx.row == nil {
		row, err := tx.repo.CloudAgent(m.Before.UserID, m.RunID)
		if err != nil {
			return err
		}
		tx.row = row
		run, err := tx.host.hooks.Snapshot(row)
		if err != nil {
			return err
		}
		tx.run = run
	}
	after, err := tx.documents.ReadDocument(m.Before.UserID, m.Before.CanvasID)
	if err != nil {
		return err
	}
	input := canvasruntime.Mutation{RunID: m.RunID, UserID: m.Before.UserID, CanvasID: m.Before.CanvasID, StepID: kernel.FirstNonEmpty(m.CallID, m.TaskID), Operation: m.Operation, BeforeRevision: m.Before.Revision, AfterRevision: after.Revision, BeforeJSON: string(m.Before.Raw), HasSubmittedTask: m.TaskID != ""}
	return tx.host.hooks.RecordCanvasMutation(tx.repo, tx.row, input)
}
func (tx *step17MediaTransaction) RecordCompletion(taskID, before string) error {
	if tx == nil || tx.host == nil || tx.row == nil || tx.host.hooks.RecordCompletion == nil {
		return mediaflow.ErrUnavailable
	}
	return tx.host.hooks.RecordCompletion(tx.repo, tx.row, taskID, before)
}
func (tx *step17MediaTransaction) ReplaceLeases(userID, runID, approvalID string, ids []string, expiry time.Time) error {
	return tx.repo.ReplaceCloudAgentResourceLeases(userID, runID, approvalID, ids, expiry)
}
func (tx *step17MediaTransaction) PrepareApproval(userID string, document mediaflow.Document, plan mediaflow.Plan, request mediaflow.TaskRequest, task *model.Task, order *model.BillingOrder) (*mediaflow.Prepared, error) {
	var input map[string]any
	if err := json.Unmarshal(request.Input, &input); err != nil {
		return nil, err
	}
	if task == nil || !json.Valid(document.Raw) {
		return nil, mediaflow.ErrUnavailable
	}
	args := step17MediaDependency(plan.Args)
	var metadata struct {
		ResolvedCharacterVersions []string `json:"resolvedCharacterVersions"`
	}
	if value, ok := input["metadata"]; ok {
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &metadata); err != nil {
			return nil, err
		}
	}
	prepared, err := canvasruntime.PrepareMediaApproval(tx.repo, userID, document.Raw, args, input, task, order, logicalmodel.PinnedRouteFromPreparedTask(task, order), &step17MediaSelection{LogicalModelID: plan.Args.LogicalModelID, ChannelModelID: plan.Args.ChannelModelID})
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(prepared)
	if err != nil {
		return nil, err
	}
	var result mediaflow.Prepared
	err = json.Unmarshal(raw, &result)
	return &result, err
}
func step17MediaConflict(err error) error {
	if errors.Is(err, repository.ErrCreationConflict) {
		return errors.Join(mediaflow.ErrConflict, err)
	}
	return err
}

var _ mediaflow.Transaction = (*step17MediaTransaction)(nil)
