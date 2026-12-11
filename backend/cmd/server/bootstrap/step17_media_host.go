package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"yingce/backend/internal/agent/sessionprincipal"
	sessionprincipalstore "yingce/backend/internal/agent/sessionprincipal/store"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

type step17MediaHost struct {
	repo          *repository.Repository
	svc           *Host
	hooks         step17MediaHooks
	holdsStorage  bool
	runs          mediaflow.RunStore
	draftRecorder canvasruntime.MutationRecorder
}
type step17MediaBindings struct {
	Runtime       *mediaflow.Runtime
	ForStore      func(*repository.Repository) (*mediaflow.Runtime, error)
	DraftForStore func(*repository.Repository, mediaflow.Run, mediaflow.Call, mediaflow.WriteAdmission, canvasruntime.MutationRecorder) (mediaflow.WriteDraft, error)
}

func newStep17MediaBindings(repo *repository.Repository, svc *Host, hooks step17MediaHooks) (*step17MediaBindings, error) {
	if repo == nil || svc == nil || hooks.RecordCompletion == nil || hooks.RecordCanvasMutation == nil {
		return nil, mediaflow.ErrUnavailable
	}
	h := &step17MediaHost{repo: repo, svc: svc, hooks: hooks}
	runs, err := newStep17MediaRunStore(repo, svc.ResourceStorageLocker(), step17MediaRunHooks{Snapshot: svc.AgentMediaSnapshot, Bind: h.bindTransaction})
	if err != nil {
		return nil, err
	}
	h.runs = runs
	runtime, err := h.runtime(repo, false)
	if err != nil {
		return nil, err
	}
	return &step17MediaBindings{Runtime: runtime, ForStore: func(tx *repository.Repository) (*mediaflow.Runtime, error) { return h.runtime(tx, true) }, DraftForStore: h.prepareDraft}, nil
}

// The approval caller owns the canonical state and its event recorder. Drafts
// must record into that state before the caller saves its checkpoint once.
func (h *step17MediaHost) prepareDraft(tx *repository.Repository, run mediaflow.Run, call mediaflow.Call, admission mediaflow.WriteAdmission, recorder canvasruntime.MutationRecorder) (mediaflow.WriteDraft, error) {
	if h == nil || h.svc == nil || tx == nil || !tx.InTransaction() || recorder == nil {
		return mediaflow.WriteDraft{}, mediaflow.ErrUnavailable
	}
	bound := *h
	bound.draftRecorder = recorder
	bound.hooks.RecordCanvasMutation = func(actualTx *repository.Repository, _ *model.CloudAgentExecution, input canvasruntime.Mutation) error {
		if actualTx != tx || input.RunID != run.RunID || input.UserID != run.UserID || input.CanvasID != run.CanvasID {
			return mediaflow.ErrUnavailable
		}
		return recorder(actualTx, input)
	}
	runtime, err := bound.runtime(tx, true)
	if err != nil {
		return mediaflow.WriteDraft{}, err
	}
	return runtime.PrepareBoundWriteDraft(run, call, admission)
}

type step17MediaDraftTransaction struct{ *step17MediaTransaction }

// Unlike the ordinary media transaction, approval drafts never reload a run or
// encode a second checkpoint. Only the caller's recorder appends the event.
func (tx step17MediaDraftTransaction) RecordMutation(m mediaflow.Mutation) error {
	if tx.step17MediaTransaction == nil || tx.host == nil || tx.host.hooks.RecordCanvasMutation == nil {
		return mediaflow.ErrUnavailable
	}
	after, err := tx.documents.ReadDocument(m.Before.UserID, m.Before.CanvasID)
	if err != nil {
		return err
	}
	input := canvasruntime.Mutation{RunID: m.RunID, UserID: m.Before.UserID, CanvasID: m.Before.CanvasID, StepID: kernel.FirstNonEmpty(m.CallID, m.TaskID), Operation: m.Operation, BeforeRevision: m.Before.Revision, AfterRevision: after.Revision, BeforeJSON: string(m.Before.Raw), HasSubmittedTask: m.TaskID != ""}
	return tx.host.hooks.RecordCanvasMutation(tx.repo, nil, input)
}

func (h *step17MediaHost) runtime(tx *repository.Repository, holdsStorage bool) (*mediaflow.Runtime, error) {
	if tx == nil || h.svc.AgentCanvasDocumentPortForStore == nil || h.svc.ModelRuntimeForStore == nil {
		return nil, mediaflow.ErrUnavailable
	}
	bound := &step17MediaHost{repo: tx, svc: h.svc, hooks: h.hooks, holdsStorage: holdsStorage, runs: h.runs}
	port, err := h.svc.AgentCanvasDocumentPortForStore(tx)
	if err != nil {
		return nil, err
	}
	documents, err := newStep17MediaDocuments(tx, port, bound.authorizeVersionRead)
	if err != nil {
		return nil, err
	}
	models, err := h.svc.ModelRuntimeForStore(tx)
	if err != nil {
		return nil, err
	}
	modelPort, err := newStep17MediaModels(tx, models, h.svc.SettingsEncryptionKey)
	if err != nil {
		return nil, err
	}
	reads := &step17MediaReads{repo: tx, svc: h.svc}
	references := &step17MediaReferences{repo: tx}
	var transaction mediaflow.Transaction
	if tx.InTransaction() {
		mediaTx := &step17MediaTransaction{host: bound, repo: tx, documents: documents, references: references}
		transaction = mediaTx
		if h.draftRecorder != nil {
			transaction = step17MediaDraftTransaction{mediaTx}
		}
	}
	lifetime := &step17MediaLifetime{load: tx.CloudAgent, svc: h.svc}
	return mediaflow.New(mediaflow.Dependencies{BoundTransaction: transaction, Runs: h.runs, Documents: documents, Billing: reads, Policy: reads, Resources: reads, Models: modelPort, Admission: &step17MediaAdmission{svc: h.svc, holdsStorage: holdsStorage}, References: references, Storyboard: &step17MediaStoryboard{repo: tx, svc: h.svc, documents: documents}, Runner: &step17MediaRunner{start: h.svc.StartAgentMediaRunner}, Cleanup: lifetime, Directory: lifetime, Generations: bound})
}

// Bind uses the foundation's original storage lock and CAS; this constructor
// only binds media capabilities to that already-open transaction.
func (h *step17MediaHost) bindTransaction(tx *repository.Repository, row *model.CloudAgentExecution) (mediaflow.Transaction, error) {
	return newStep17MediaTransaction(tx, row, h.svc, h.hooks)
}
func newStep17MediaTransaction(tx *repository.Repository, row *model.CloudAgentExecution, svc *Host, hooks step17MediaHooks) (mediaflow.Transaction, error) {
	if tx == nil || row == nil || svc == nil || svc.AgentCanvasDocumentPortForStore == nil {
		return nil, mediaflow.ErrUnavailable
	}
	run, err := svc.AgentMediaSnapshot(row)
	if err != nil {
		return nil, err
	}
	bound := &step17MediaHost{repo: tx, svc: svc, hooks: hooks, holdsStorage: true}
	port, err := svc.AgentCanvasDocumentPortForStore(tx)
	if err != nil {
		return nil, err
	}
	documents, err := newStep17MediaDocuments(tx, port, bound.authorizeVersionRead)
	if err != nil {
		return nil, err
	}
	return &step17MediaTransaction{host: bound, repo: tx, row: row, run: run, documents: documents, references: &step17MediaReferences{repo: tx}}, nil
}
func (h *step17MediaHost) authorizeVersionRead(run mediaflow.Run) error {
	row, err := h.repo.CloudAgent(run.UserID, run.RunID)
	if err != nil {
		return err
	}
	p, err := sessionprincipal.ForRun(sessionprincipalstore.New(h.repo), row, identity.CapabilityRead)
	if err != nil {
		return err
	}
	canvas := &step17CanvasHost{repo: h.repo, models: h.svc.ModelRuntimeForStore}
	commands, err := canvas.strictCommands(h.repo)
	if err != nil {
		return err
	}
	_, err = commands.ReadSnapshot(context.Background(), p, run.CanvasID)
	return err
}
func (h *step17MediaHost) RecordCompletion(tx mediaflow.Transaction, run mediaflow.Run, taskID, before string) error {
	bound, ok := tx.(*step17MediaTransaction)
	if !ok || bound == nil {
		return mediaflow.ErrUnavailable
	}
	return bound.RecordCompletion(taskID, before)
}
func (h *step17MediaHost) EnsureBatch(tx mediaflow.Transaction, run mediaflow.Run, taskID, nodeID, mode, title string) (string, error) {
	bound, ok := tx.(*step17MediaTransaction)
	if !ok || bound == nil {
		return "", mediaflow.ErrUnavailable
	}
	batch, _, err := bound.repo.EnsureAgentGenerationBatchTask(model.AgentGenerationBatch{ID: kernel.NewID(), UserID: run.UserID, CanvasID: run.CanvasID, ConversationID: kernel.FirstNonEmpty(run.ConversationID, run.RunID), SourceRunID: run.RunID}, model.AgentGenerationBatchTask{TaskID: taskID, UserID: run.UserID, NodeID: nodeID, Mode: mode, Title: title})
	if err != nil {
		return "", err
	}
	return batch.ID, nil
}

// CleanupBatch keeps submitted upstream media, cancels only unfinished work,
// and restarts the same media runner after cleanup.
type step17SeenPort interface {
	values() map[string]bool
}

type step17Seen struct{ valuesMap map[string]bool }

func (s step17Seen) values() map[string]bool { return s.valuesMap }

func (h *step17MediaHost) CleanupBatch(ctx context.Context, run *model.CloudAgentExecution, state *cloudAgentRuntime, seen step17SeenPort) (bool, error) {
	if h == nil || h.repo == nil || h.svc == nil || run == nil || state == nil {
		return false, mediaflow.ErrUnavailable
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return false, err
	}
	return mediaflow.CleanupBatch(ctx, raw, run.Status, seen.values(), mediaflow.BatchCleanupPort{
		Read: func(id string) (mediaflow.CleanupTask, error) {
			task, err := h.repo.TaskForUser(run.UserID, id)
			if err != nil {
				return mediaflow.CleanupTask{}, err
			}
			return mediaflow.CleanupTask{Active: model.TaskStatusActive(task.Status), Terminal: cloudAgentTaskTerminal(task.Status)}, nil
		},
		Missing: func(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) },
		Cancel: func(ctx context.Context, id, source string) error {
			return h.svc.cancelCloudAgentCleanupTask(ctx, run.UserID, id, source)
		},
		Start: func() { h.svc.startCloudAgentMediaBatchRunner(run.UserID, run.ID) },
	})
}

var _ mediaflow.GenerationHost = (*step17MediaHost)(nil)
var _ mediaflow.Transaction = step17MediaDraftTransaction{}
