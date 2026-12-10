package application

import (
	"context"
	"encoding/json"
	"sync"
	"time"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
)

// TaskRequest carries generation intent; admission authority is supplied separately.
type TaskRequest struct {
	ProjectID         string          `json:"projectId"`
	Type              string          `json:"type"`
	Operation         string          `json:"operation"`
	Prompt            string          `json:"prompt"`
	Provider          string          `json:"provider"`
	Model             string          `json:"model"`
	LogicalModelID    string          `json:"logicalModelId"`
	RouteKind         string          `json:"routeKind,omitempty"`
	IdempotencyKey    string          `json:"idempotencyKey,omitempty"`
	ClientOperationID string          `json:"clientOperationId,omitempty"`
	Input             json.RawMessage `json:"input"`
	TraceID           string          `json:"-"`
	RequestID         string          `json:"-"`
	WorkbenchKind     string          `json:"-"`
}

type Admission struct {
	ID           string
	MaxCharge    int64
	AgentRunID   string
	GenerationID string
	ApprovalID   string
	Status       model.TaskStatus
	Stage        string
}

type PreparedTask struct {
	Task             *model.Task
	Order            *model.BillingOrder
	Routed           *logicalmodel.RoutedModel
	PinnedRoute      *logicalmodel.PinnedRoute
	ChannelID        string
	ChannelModelID   string
	ChannelModel     *model.ChannelModel
	ChannelUpdatedAt time.Time
	ModelUpdatedAt   time.Time
}

type TaskPreparer interface {
	PrepareCreationTask(string, TaskRequest, *Admission, string) (PreparedTask, error)
}

type SecretProtector interface {
	ProtectTaskSecretsRaw(json.RawMessage) (json.RawMessage, error)
}

type RunPolicy interface {
	RuntimePolicy() (platform.RuntimePolicySetting, error)
}

// RunTx is scoped to the repository's existing creation mutation transaction.
type RunTx interface {
	CreationSubmission(string, string, string) (*model.CreationSubmission, error)
	CreationSubmissions(string, string) ([]model.CreationSubmission, error)
	SaveCreationSubmission(*model.CreationSubmission) error
	RevokeCreationSubmissions(string) error
	CanvasProjectForUser(string, string) (*model.CanvasProject, error)
	CanvasDocument(string, string) (*model.CanvasProject, json.RawMessage, error)
	CreationPriceSignature(*model.Task, string, string) (string, error)
	TaskForUser(string, string) (*model.Task, error)
	ResourceForUser(string, string) (*model.Resource, error)
	AssetsForUserIDs(string, []string) ([]model.Asset, error)
	SystemChannel(string) (*model.ModelChannel, error)
	ChannelModelByKey(string, string) (*model.ChannelModel, error)
	ValidateCreationStorage(string, bool, int64) error
	ValidateCanvasStorage(string, bool, int64) error
	CommitCreationTask(*model.Task, *model.BillingOrder, platform.RuntimePolicySetting) error
	CreateCreationCanvas(identity.Principal, string, string, json.RawMessage) error
	SaveCreationCanvas(*model.CanvasProject, json.RawMessage, json.RawMessage) error
}

type RunStore interface {
	RunTx
	CreationRun(string, string) (*model.CreationRun, error)
	CreationRuns(string) ([]model.CreationRun, error)
	CreationRunByClientKey(string, string) (*model.CreationRun, error)
	CreateCreationRun(*model.CreationRun) error
	MutateCreationRun(string, string, func(*model.CreationRun, RunTx) error) error
}

type CanvasAccess interface {
	TaskPrincipal(string) (identity.Principal, error)
	ValidateCanvasMediaAssets(string, json.RawMessage) error
}

type ApplicationOptions struct {
	Store      RunStore
	Prepare    TaskPreparer
	Secrets    SecretProtector
	Policy     RunPolicy
	Canvas     CanvasAccess
	Locker     sync.Locker
	References *ReferenceService
	Wake       func()
	Worker     interface {
		GoLoop(func(context.Context)) bool
	}
}
