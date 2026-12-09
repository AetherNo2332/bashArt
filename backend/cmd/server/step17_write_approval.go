package main

import (
	"encoding/json"
	"errors"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	"yingce/backend/internal/shortplay"
	shortplaypersist "yingce/backend/internal/shortplay/persistence"
)

type step17WriteApprovalBindings struct {
	Transaction    func(runops.ApprovalRun, func(*model.CloudAgentExecution, *repository.Repository) error) error
	CanvasForStore func(*repository.Repository, canvasruntime.WritePreviewScope) (runops.ApprovalCanvas, error)
}

func newStep17WriteApprovalBindings(repo *repository.Repository, svc *service.Service) (*step17WriteApprovalBindings, error) {
	if repo == nil || svc == nil || step17MediaNil(svc.ResourceStorageLocker()) {
		return nil, runops.ErrUnavailable
	}
	return &step17WriteApprovalBindings{
		Transaction: func(run runops.ApprovalRun, apply func(*model.CloudAgentExecution, *repository.Repository) error) error {
			if apply == nil {
				return runops.ErrUnavailable
			}
			locker := svc.ResourceStorageLocker()
			locker.Lock()
			defer locker.Unlock()
			return repo.MutateCloudAgent(run.UserID, run.RunID, run.Revision, apply)
		},
		CanvasForStore: func(tx *repository.Repository, scope canvasruntime.WritePreviewScope) (runops.ApprovalCanvas, error) {
			if tx == nil || svc.AgentCanvasNodeHosts == nil {
				return nil, runops.ErrUnavailable
			}
			identity, projection, err := svc.AgentCanvasNodeHosts(tx, scope.UserID)
			if err != nil {
				return nil, err
			}
			scope.Identity, scope.Projection = identity, projection
			return &step17WriteApprovalCanvas{repo: tx, svc: svc, scope: scope}, nil
		},
	}, nil
}

type step17WriteApprovalCanvas struct {
	step17MediaCharacterHost
	repo  *repository.Repository
	svc   *service.Service
	scope canvasruntime.WritePreviewScope
}

func (h *step17WriteApprovalCanvas) PrepareCanvas(call canvasruntime.Call) (runops.ApprovalPreparation, error) {
	var ledger *canvasruntime.CanvasReadLedger
	if len(h.scope.Ledger) > 0 {
		if err := json.Unmarshal(h.scope.Ledger, &ledger); err != nil {
			return runops.ApprovalPreparation{}, err
		}
	}
	context := &canvasruntime.WriteContext{Ledger: ledger, RequireRead: true, Models: canvasruntime.NewNodeModels(h.scope.Identity, h.scope.Projection)}
	resolved, preview, err := canvasruntime.ResolveCloudAgentCanvasCommandApproval(h.repo, h.scope.UserID, h.scope.CanvasID, call, context)
	return runops.ApprovalPreparation{Call: resolved, Preview: preview}, err
}
func (h *step17WriteApprovalCanvas) PrepareWrite(call canvasruntime.Call) (runops.ApprovalPreparation, error) {
	preview, err := canvasruntime.PrepareWritePreview(h.repo, h.scope, call, h)
	return runops.ApprovalPreparation{Call: call, Preview: preview}, err
}
func (h *step17WriteApprovalCanvas) Director(call canvasruntime.Call) (agentadapter.MutationPreview, error) {
	if h.svc.AgentCanvasDirectorForStore == nil {
		return agentadapter.MutationPreview{}, runops.ErrUnavailable
	}
	owner, err := h.svc.AgentCanvasDirectorForStore(h.repo)
	if err != nil {
		return agentadapter.MutationPreview{}, err
	}
	return runops.DirectorApproval(owner, h.scope.UserID, h.scope.CanvasID, h.scope.RunID, call)
}
func (h *step17WriteApprovalCanvas) Shortplay(call canvasruntime.Call) (agentadapter.MutationPreview, error) {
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
func (h *step17WriteApprovalCanvas) PinPrepared(id string, raw json.RawMessage) error {
	var prepared step17MediaPrepared
	if err := json.Unmarshal(raw, &prepared); err != nil {
		return err
	}
	return canvasruntime.PinPreparedMedia(h.repo, h.scope.UserID, h.scope.RunID, id, &prepared)
}

var _ runops.ApprovalCanvas = (*step17WriteApprovalCanvas)(nil)
