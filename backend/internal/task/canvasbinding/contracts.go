package canvasbinding

import (
	"context"
	"time"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/task"
)

type TaskRequest struct {
	Mode           string         `json:"mode"`
	Type           string         `json:"type,omitempty"`
	Operation      string         `json:"operation,omitempty"`
	Prompt         string         `json:"prompt"`
	LogicalModelID string         `json:"logicalModelId,omitempty"`
	Input          map[string]any `json:"input,omitempty"`
	// CanvasID is the explicit control-plane target for a canvas task. It is
	// always taken from the command, never derived from ProjectID.
	CanvasID string `json:"canvasId,omitempty"`
}
type Consumer struct {
	Kind         string `json:"kind,omitempty"`
	RowID        string `json:"rowId,omitempty"`
	ColumnID     string `json:"columnId,omitempty"`
	Field        string `json:"field,omitempty"`
	OutputNodeID string `json:"outputNodeId,omitempty"`
	// RowIDs 只用于 storyboard_document：非空表示局部重拆这几行（必须连续且未锁定），空表示整表拆镜。
	RowIDs []string `json:"rowIds,omitempty"`
}
type SubmitRequest struct {
	Intent       string           `json:"intent,omitempty"`
	Command      commands.Command `json:"command"`
	TargetNodeID string           `json:"targetNodeId"`
	Task         TaskRequest      `json:"task"`
	Consumer     Consumer         `json:"consumer,omitempty"`
}
type TaskHandle struct {
	TaskID    string           `json:"taskId"`
	VersionID string           `json:"versionId,omitempty"`
	Receipt   commands.Receipt `json:"receipt"`
}
type PrevisSubmitRequest struct {
	Command commands.Command `json:"command"`
	SceneID string           `json:"sceneId"`
	ShotID  string           `json:"shotId"`
	Options map[string]any   `json:"options,omitempty"`
}
type PreparedTask struct {
	Task             model.Task
	BillingOrder     *model.BillingOrder
	ActiveTaskLimit  int
	ChannelID        string
	ChannelUpdatedAt time.Time
	ModelUpdatedAt   time.Time
	// ControlBinding is the control-plane authority row that must be written in
	// the same transaction as Task. Nil means a legacy submission without a
	// registered target; it must not be fabricated at commit time.
	ControlBinding *model.TaskControlBinding
}
type TaskSubmitter interface {
	Prepare(context.Context, identity.Principal, TaskRequest) (PreparedTask, error)
	Commit(context.Context, *repository.Repository, PreparedTask) error
	Wake()
}

// MaterializerOptions forwards the application hooks the canvas materializer
// needs. It mirrors ServiceOptions so one configuration surface drives both
// packages.
type MaterializerOptions struct {
	PrepareOutput   func(context.Context, model.Task, model.CanvasTaskBinding) (model.Task, error)
	ValidateOutputs func(context.Context, *repository.Repository, string, int, int64) error
}

// MaterializerPort is the canvas-domain materialization engine. The canvas
// package owns the implementation; internal/task holds only this contract so the
// capability package never imports the canvas domain or repository layer.
type MaterializerPort interface {
	Materialize(context.Context, string) error
	DrainMaterializations(context.Context) error
	MaterializeLeased(context.Context, task.ExecutionLease) error
}

// MaterializerFactory builds MaterializerPort with this package's repository,
// command service and materialization hooks. The composition root supplies it,
// which keeps the dependency direction capability -> business_domain out of the
// task package.
type MaterializerFactory func(*repository.Repository, *commands.Service, MaterializerOptions) MaterializerPort
