package runops

import (
	"encoding/json"
	"errors"
	"sync"

	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/shortplay"
	shortplaypersist "yingce/backend/internal/shortplay/persistence"
)

// WriteApprovalBindings exposes the two stable factories the Agent approval
// checkpoint needs. Both close over the caller's storage lock and transaction.
type WriteApprovalBindings struct {
	Transaction    func(ApprovalRun, func(*model.CloudAgentExecution, *repository.Repository) error) error
	CanvasForStore func(*repository.Repository, canvasruntime.WritePreviewScope) (ApprovalCanvas, error)
}

type WriteApprovalPorts struct {
	Repo      *repository.Repository
	Locker    func() sync.Locker
	NodeHosts func(*repository.Repository, string) (canvasruntime.NodeModelHost, canvasruntime.NodeProjectionHost, error)
	Director  func(*repository.Repository) (DirectorCanvas, error)
	Pin       func(*repository.Repository, string, string, string, json.RawMessage) error
}

func NewWriteApprovalBindings(ports WriteApprovalPorts) (*WriteApprovalBindings, error) {
	if ports.Repo == nil || ports.Locker == nil || ports.NodeHosts == nil || ports.Director == nil || ports.Pin == nil {
		return nil, ErrUnavailable
	}
	return &WriteApprovalBindings{
		Transaction: func(run ApprovalRun, apply func(*model.CloudAgentExecution, *repository.Repository) error) error {
			if apply == nil {
				return ErrUnavailable
			}
			locker := ports.Locker()
			if missing(locker) {
				return ErrUnavailable
			}
			locker.Lock()
			defer locker.Unlock()
			return ports.Repo.MutateCloudAgent(run.UserID, run.RunID, run.Revision, apply)
		},
		CanvasForStore: func(tx *repository.Repository, scope canvasruntime.WritePreviewScope) (ApprovalCanvas, error) {
			if tx == nil {
				return nil, ErrUnavailable
			}
			identity, projection, err := ports.NodeHosts(tx, scope.UserID)
			if err != nil {
				return nil, err
			}
			scope.Identity, scope.Projection = identity, projection
			return &writeApprovalCanvas{repo: tx, ports: ports, scope: scope}, nil
		},
	}, nil
}

type writeApprovalCanvas struct {
	repo  *repository.Repository
	ports WriteApprovalPorts
	scope canvasruntime.WritePreviewScope
}

func (h *writeApprovalCanvas) PrepareCanvas(call canvasruntime.Call) (ApprovalPreparation, error) {
	var ledger *canvasruntime.CanvasReadLedger
	if len(h.scope.Ledger) > 0 {
		if err := json.Unmarshal(h.scope.Ledger, &ledger); err != nil {
			return ApprovalPreparation{}, err
		}
	}
	context := &canvasruntime.WriteContext{Ledger: ledger, RequireRead: true, Models: canvasruntime.NewNodeModels(h.scope.Identity, h.scope.Projection)}
	resolved, preview, err := canvasruntime.ResolveCloudAgentCanvasCommandApproval(h.repo, h.scope.UserID, h.scope.CanvasID, call, context)
	return ApprovalPreparation{Call: resolved, Preview: preview}, err
}

func (h *writeApprovalCanvas) PrepareWrite(call canvasruntime.Call) (ApprovalPreparation, error) {
	preview, err := canvasruntime.PrepareWritePreview(h.repo, h.scope, call, h)
	return ApprovalPreparation{Call: call, Preview: preview}, err
}

func (h *writeApprovalCanvas) Director(call canvasruntime.Call) (agentadapter.MutationPreview, error) {
	owner, err := h.ports.Director(h.repo)
	if err != nil {
		return agentadapter.MutationPreview{}, err
	}
	return DirectorApproval(owner, h.scope.UserID, h.scope.CanvasID, h.scope.RunID, call)
}

func (h *writeApprovalCanvas) Shortplay(call canvasruntime.Call) (agentadapter.MutationPreview, error) {
	domain, err := shortplay.NewService(shortplay.ServiceOptions{Store: shortplaypersist.Store{Repository: h.repo}})
	if err != nil {
		return agentadapter.MutationPreview{}, err
	}
	plan, err := domain.PrepareAgentAsset(h.scope.UserID, h.scope.CanvasID, call.Function.Arguments)
	if err != nil {
		var validation *shortplay.ValidationError
		if errors.As(err, &validation) {
			return agentadapter.MutationPreview{}, canvasruntime.NewArgumentError(kernel.BadAuthRequest(validation.Message))
		}
		return agentadapter.MutationPreview{}, shortplay.HTTPError(err)
	}
	raw, err := json.Marshal(plan.Preview)
	if err != nil {
		return agentadapter.MutationPreview{}, err
	}
	var preview agentadapter.MutationPreview
	err = json.Unmarshal(raw, &preview)
	return preview, err
}

func (h *writeApprovalCanvas) PinPrepared(id string, raw json.RawMessage) error {
	return h.ports.Pin(h.repo, h.scope.UserID, h.scope.RunID, id, raw)
}

var _ ApprovalCanvas = (*writeApprovalCanvas)(nil)
var _ canvasruntime.WritePreviewHost = (*writeApprovalCanvas)(nil)
