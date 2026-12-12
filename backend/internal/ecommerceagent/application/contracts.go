package application

import (
	"context"
	"encoding/json"
	"io"
	"time"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
)

// StoreTxPort preserves repository-owned atomic run reservation, page CAS and
// finish/settlement operations. It never exposes a transaction handle.
type StoreTxPort interface {
	EcommerceAgentRunByKey(string, string) (*model.EcommerceAgentRun, error)
	EcommerceAgentAnalysis(string, string) (*model.EcommerceAgentAnalysis, error)
	SaveEcommerceAgentAnalysis(*model.EcommerceAgentAnalysis) error
	EcommerceAgentRun(string, string) (*model.EcommerceAgentRun, error)
	LatestEcommerceAgentRunByProject(string, string) (*model.EcommerceAgentRun, error)
	RequestEcommerceAgentCancel(string, string) error
	CreateEcommerceAgentRun(*model.EcommerceAgentRun, *model.EcommerceProject, *model.BillingOrder) error
	SaveEcommerceAgentPage(string, *model.EcommerceAgentPage) error
	EcommerceAgentPages(string, string) ([]model.EcommerceAgentPage, error)
	SaveEcommerceAgentResult(string, string, string, string, string) error
	FinishEcommerceAgentRun(string, string, string, string) (*model.EcommerceAgentRun, error)
	SaveEcommerceAgentCanvas(string, string, string) (*model.EcommerceAgentCanvasVersion, error)
	EcommerceAgentCanvas(string, string) ([]model.EcommerceAgentCanvasVersion, error)
	EcommerceProject(string, string) (*model.EcommerceProject, error)
	SaveEcommerceProject(*model.EcommerceProject, int64) error
	EcommerceRecommendation(string, string) (*model.EcommerceCreativeRecommendation, error)
	TaskControlBindingForTask(string) (*model.TaskControlBinding, error)
	TaskForControlOwner(string, string, string) (*model.Task, error)
	ChannelModel(string) (json.RawMessage, error)
	ChannelModelByKey(string, string) (json.RawMessage, error)
	SystemChannelsByIDs([]string, bool) ([]ChannelFacts, error)
}
type ChannelFacts struct{ Enabled bool }
type ChannelConnection struct{ BaseURL, APIKey string }
type Grantor interface {
	GrantForTarget(context.Context, identity.Principal, taskmod.TargetRef) (identity.Grant, error)
}

// BindingStore is provided only by the transaction-scoped cmd adapter.
type BindingStore interface {
	SaveTask(*model.Task) error
	CreateTaskControlBinding(*model.TaskControlBinding) error
}
type BindingHook func(BindingStore, *model.Task) error

type Dependencies struct {
	Store                               StoreTxPort
	RequireFeature                      func(string) error
	ImportImage                         func(string, string) (*model.Resource, error)
	OpenResource                        func(string, string) (*model.Resource, io.ReadCloser, error)
	UploadImage                         func(string, string, []byte) (*model.Resource, error)
	SystemChannel                       func(string) (ChannelConnection, error)
	AgentSetting                        func() (ecommerceagent.AgentSetting, error)
	RequireUserAccess                   func(string) error
	RequireChannelForUser               func(string, string) error
	ResolveLogicalModelRaw              func(string, string, json.RawMessage) (json.RawMessage, error)
	ResolveProviderSnapshot             func(json.RawMessage) (json.RawMessage, error)
	NormalizedChannelModelCapabilityRaw func(json.RawMessage) (json.RawMessage, error)
	RunTextJSON                         func(context.Context, json.RawMessage) (json.RawMessage, error)
	PostProviderForm                    func(context.Context, json.RawMessage, string, string, []byte) (json.RawMessage, error)
	NewEcommerceBillingDraft            func(string, string, string, string, string) (*model.BillingOrder, error)
	MarkBillingRunning                  func(string) error
	RegisterActiveTask                  func(string, context.CancelFunc)
	UnregisterActiveTask                func(string)
	CancelActiveTask                    func(string)
	TaskPrincipal                       func(string) (identity.Principal, error)
	// GrantForTarget must close over the existing process-wide ControlService.
	// A callback permits construction before task bootstrap without another authority.
	GrantForTarget func(context.Context, identity.Principal, taskmod.TargetRef) (identity.Grant, error)
	Now            func() time.Time
}
