package bootstrap

import (
	"context"
	"encoding/json"

	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// The caller supplies the exact repository used by MutateCloudAgent. The
// document authority and every adjacent lookup therefore see the same tx.
type step17MediaDocuments struct {
	repo                 *repository.Repository
	port                 canvasapp.AgentDocumentPort
	authorizeVersionRead func(mediaflow.Run) error
}

func newStep17MediaDocuments(tx *repository.Repository, port canvasapp.AgentDocumentPort, authorizeVersionRead func(mediaflow.Run) error) (*step17MediaDocuments, error) {
	if tx == nil || step17MediaNil(port) || authorizeVersionRead == nil {
		return nil, mediaflow.ErrUnavailable
	}
	return &step17MediaDocuments{repo: tx, port: port, authorizeVersionRead: authorizeVersionRead}, nil
}

func (h *step17MediaDocuments) AuthorizeVersionRead(run mediaflow.Run) error {
	if h == nil || h.authorizeVersionRead == nil {
		return mediaflow.ErrUnavailable
	}
	return h.authorizeVersionRead(run)
}

func step17MediaError(repo *repository.Repository, err error) error {
	if err != nil && repo != nil && repo.IsMissing(err) {
		return step17Classify(mediaflow.ErrMissing, err)
	}
	return err
}

func (h *step17MediaDocuments) ReadDocument(userID, canvasID string) (mediaflow.Document, error) {
	if h == nil || h.repo == nil || step17MediaNil(h.port) {
		return mediaflow.Document{}, mediaflow.ErrUnavailable
	}
	row, err := h.port.ReadDocument(context.Background(), userID, canvasID)
	if err != nil {
		return mediaflow.Document{}, step17MediaError(h.repo, err)
	}
	return mediaflow.Document{UserID: row.OwnerID, CanvasID: row.CanvasID, ProjectID: row.ProjectID, Revision: row.Revision, Raw: row.Document}, nil
}

func (h *step17MediaDocuments) SaveDocument(before mediaflow.Document, desired json.RawMessage) error {
	if h == nil || h.repo == nil || step17MediaNil(h.port) {
		return mediaflow.ErrUnavailable
	}
	_, err := h.port.SaveDocument(context.Background(), canvasapp.AgentDocumentWrite{
		OwnerID: before.UserID, CanvasID: before.CanvasID, ExpectedRevision: before.Revision,
		Before: before.Raw, Desired: desired, ReconcileReferences: true,
	})
	return err
}

func (h *step17MediaDocuments) ReadTask(userID, taskID string) (*model.Task, error) {
	v, e := h.repo.TaskForUser(userID, taskID)
	return v, step17MediaError(h.repo, e)
}
func (h *step17MediaDocuments) ReadResource(userID, id string) (*model.Resource, error) {
	v, e := h.repo.ResourceForUser(userID, id)
	return v, step17MediaError(h.repo, e)
}
func (h *step17MediaDocuments) ReadOwnerRun(userID, id string) (*model.CloudAgentExecution, error) {
	v, e := h.repo.CloudAgent(userID, id)
	return v, step17MediaError(h.repo, e)
}
func (h *step17MediaDocuments) ReadBinding(taskID string) (*model.CanvasTaskBinding, error) {
	v, e := h.repo.CanvasTaskBinding(taskID)
	return v, step17MediaError(h.repo, e)
}
func (h *step17MediaDocuments) ReadMaterialization(taskID string) (mediaflow.Materialization, error) {
	row, err := h.repo.CanvasMaterialization(taskID)
	if err != nil {
		return mediaflow.Materialization{}, step17MediaError(h.repo, err)
	}
	return mediaflow.Materialization{State: row.State, Outcome: row.Outcome}, nil
}
func (h *step17MediaDocuments) VersionTargetIssue(userID, canvasID string, node json.RawMessage, intent, mode string) (string, string) {
	if !json.Valid(node) {
		return "target_unavailable", "目标节点记录无效"
	}
	return canvasruntime.MediaVersionTargetIssue(h.repo, userID, canvasID, node, canvasruntime.MediaDependencyInput{Intent: intent, Mode: mode})
}

var _ mediaflow.DocumentStore = (*step17MediaDocuments)(nil)
