package storyboard

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/task"
)

// Canvas task-control values. KindCanvas and the consumer kinds must match the
// registrations in taskadapters/canvas and the canvas materializer.
const KindCanvas = identity.ResourceKind("canvas")

const (
	Consumer         = task.ConsumerKind("storyboard")
	ConsumerDocument = task.ConsumerKind("storyboard_document")
)

var (
	ErrBindingTask          = errors.New("storyboard: canvas task binding requires a task id")
	ErrBindingOwner         = errors.New("storyboard: canvas task binding requires an owner")
	ErrBindingOwnerMismatch = errors.New("storyboard: canvas task binding owner does not match the task owner")
	ErrBindingCanvas        = errors.New("storyboard: canvas task binding requires a canvas id")
	ErrBindingEpoch         = errors.New("storyboard: canvas task binding requires a document epoch")
	ErrBindingClock         = errors.New("storyboard: canvas task binding requires a creation time")
)

// TargetForCanvas is the control-plane target of one canvas document. The ID
// must come from an already-authorized canvas; this function does not validate
// ownership.
func TargetForCanvas(canvasID string) task.TargetRef {
	return task.TargetRef{Kind: KindCanvas, ID: strings.TrimSpace(canvasID)}
}

// ConsumerRef is the durable result route of a canvas task. It uses the same
// JSON tags as the canvas task binding consumer so the materializer can read it
// back without a second shape.
type ConsumerRef struct {
	Kind         string   `json:"kind,omitempty"`
	RowID        string   `json:"rowId,omitempty"`
	ColumnID     string   `json:"columnId,omitempty"`
	Field        string   `json:"field,omitempty"`
	OutputNodeID string   `json:"outputNodeId,omitempty"`
	RowIDs       []string `json:"rowIds,omitempty"`
}

// CanvasBinding is the input of one canvas task binding. The control-plane
// target is the canvas itself; the consumer says where the result lands.
type CanvasBinding struct {
	TaskID            string
	OwnerID           string
	CanvasID          string
	Epoch             string
	ActorID           string
	ClientID          string
	OperationID       string
	TargetNodeID      string
	Mode              string
	Consumer          ConsumerRef
	ResultContextJSON string
	OriginalContent   string
	MediaVersionJSON  string
	CreatedAt         time.Time
}

// NewCanvasTaskBinding builds the binding row a canvas submission persists in
// the same transaction as its task. Missing canvas, owner, epoch or consumer
// fails closed instead of writing a binding that cannot be re-authorized.
func NewCanvasTaskBinding(in CanvasBinding) (*model.CanvasTaskBinding, error) {
	taskID := strings.TrimSpace(in.TaskID)
	if taskID == "" {
		return nil, ErrBindingTask
	}
	ownerID := strings.TrimSpace(in.OwnerID)
	if ownerID == "" {
		return nil, ErrBindingOwner
	}
	canvasID := strings.TrimSpace(in.CanvasID)
	if canvasID == "" {
		return nil, ErrBindingCanvas
	}
	epoch := strings.TrimSpace(in.Epoch)
	if epoch == "" {
		return nil, ErrBindingEpoch
	}
	if in.CreatedAt.IsZero() {
		return nil, ErrBindingClock
	}
	consumer, err := json.Marshal(in.Consumer)
	if err != nil {
		return nil, err
	}
	return &model.CanvasTaskBinding{
		TaskID:            taskID,
		OwnerID:           ownerID,
		CanvasID:          canvasID,
		Epoch:             epoch,
		ActorID:           strings.TrimSpace(in.ActorID),
		ClientID:          strings.TrimSpace(in.ClientID),
		OperationID:       strings.TrimSpace(in.OperationID),
		TargetNodeID:      strings.TrimSpace(in.TargetNodeID),
		Mode:              strings.TrimSpace(in.Mode),
		ConsumerJSON:      string(consumer),
		ResultContextJSON: in.ResultContextJSON,
		OriginalContent:   in.OriginalContent,
		MediaVersionJSON:  in.MediaVersionJSON,
		CreatedAt:         in.CreatedAt,
	}, nil
}

// NewCanvasTaskBindingForTask binds a task row to its canvas and fails closed
// when the caller's owner differs from the persisted task owner. The task ID
// comes from the persisted row, never from a request body.
func NewCanvasTaskBindingForTask(taskRow *model.Task, ownerID string, in CanvasBinding) (*model.CanvasTaskBinding, error) {
	if taskRow == nil || strings.TrimSpace(taskRow.ID) == "" {
		return nil, ErrBindingTask
	}
	owner := strings.TrimSpace(ownerID)
	if owner == "" || strings.TrimSpace(taskRow.UserID) == "" || taskRow.UserID != owner {
		return nil, ErrBindingOwnerMismatch
	}
	in.TaskID = taskRow.ID
	in.OwnerID = owner
	return NewCanvasTaskBinding(in)
}
