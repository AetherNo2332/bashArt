package application

import (
	"encoding/json"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// terminal actions intentionally bypass revision and storage accounting, as do
// exact proposal replays. Every mutation still runs in the caller's RunTx.
func applyCreationRunAction(repo RunTx, userID, id string, run *model.CreationRun, action string, req creationRequest, now time.Time) (bool, any, error) {
	if action == "claim" {
		return false, nil, claimCreationRun(run, req, now)
	}
	if err := validateCreationGuard(run, req.CreationGuard); err != nil {
		return false, nil, err
	}
	switch action {
	case "heartbeat":
		until := now.Add(45 * time.Second)
		run.LeaseExpiresAt = &until
		return true, map[string]any{"leaseExpiresAt": until}, nil
	case "release":
		run.LeaseExpiresAt = nil
		return true, map[string]any{"released": true}, nil
	case "save":
		return false, nil, saveCreationRun(run, req)
	case "proposal-approve":
		return approveCreationProposal(repo, userID, id, run, req, now)
	case "proposal-invalidate":
		return false, nil, invalidateCreationProposal(repo, id, run, req)
	default:
		return false, nil, kernel.BadAuthRequest("未知创作操作")
	}
}
func claimCreationRun(run *model.CreationRun, req creationRequest, now time.Time) error {
	if req.Owner == "" || len(req.Owner) > 120 || req.ExpectedEpoch != run.ExecutionEpoch {
		return creationConflict("执行代次已变化")
	}
	run.ExecutionEpoch++
	run.ExecutionOwner = req.Owner
	until := now.Add(45 * time.Second)
	run.LeaseExpiresAt = &until
	return nil
}
func saveCreationRun(run *model.CreationRun, req creationRequest) error {
	if req.Revision != run.Revision {
		return ErrCreationConflict
	}
	if err := validateCreationJSON(req.State); err != nil {
		return err
	}
	if !strings.Contains("|idle|running|waiting_answer|waiting_proposal|waiting_canvas|waiting_payment|waiting_task|paused|completed|cancelled|", "|"+req.Status+"|") || req.Status == "" {
		return kernel.BadAuthRequest("创作状态无效")
	}
	if run.Status == "cancelled" && req.Status != "cancelled" {
		return creationConflict("已取消会话不能继续执行")
	}
	b, _ := json.Marshal(req.State)
	run.StateJSON = string(b)
	run.Status = req.Status
	return nil
}
func approveCreationProposal(repo RunTx, userID, id string, run *model.CreationRun, req creationRequest, now time.Time) (bool, any, error) {
	if req.Revision != run.Revision || req.ProposalVersion <= 0 {
		return false, nil, ErrCreationConflict
	}
	if err := validateCreationOps(req.Ops); err != nil {
		return false, nil, err
	}
	if err := validateCreationJSON(req.Proposal); err != nil {
		return false, nil, err
	}
	if err := validateProposalResources(repo, userID, req.Ops); err != nil {
		return false, nil, err
	}
	hash := creationHash([]any{req.Proposal, req.Ops})
	if req.ProposalVersion <= run.ApprovedProposalVersion {
		if req.ProposalVersion == run.ApprovedProposalVersion && hash == run.ApprovedProposalHash {
			return true, creationRunOutput(*run), nil
		}
		return false, nil, ErrCreationConflict
	}
	if err := repo.RevokeCreationSubmissions(id); err != nil {
		return false, nil, err
	}
	b, _ := json.Marshal(req.Ops)
	run.ApprovedOperationsJSON = string(b)
	run.ApprovedProposalVersion = req.ProposalVersion
	run.ApprovedProposalHash = hash
	run.ApprovedAt = &now
	run.ApprovedCanvasJSON = ""
	if run.CanvasID != "" {
		baseline, err := creationApprovalBaselineForCanvas(repo, userID, run.CanvasID, req.Ops)
		if err != nil {
			return false, nil, err
		}
		run.ApprovedCanvasJSON = baseline
	}
	return false, nil, nil
}
func validateProposalResources(repo RunTx, userID string, ops []creationCanvasOp) error {
	for _, op := range ops {
		key := stringValue(op.Metadata["storageKey"])
		if key == "" {
			continue
		}
		if !strings.HasPrefix(key, "resource:") {
			return kernel.BadAuthRequest("已有素材必须来自当前账号资源库")
		}
		resource, err := repo.ResourceForUser(userID, strings.TrimPrefix(key, "resource:"))
		if err != nil {
			return err
		}
		if resource.Status != model.ResourceStatusReady {
			return kernel.BadAuthRequest("已有素材尚未就绪")
		}
	}
	return nil
}
func invalidateCreationProposal(repo RunTx, id string, run *model.CreationRun, req creationRequest) error {
	if req.Revision != run.Revision {
		return ErrCreationConflict
	}
	if err := repo.RevokeCreationSubmissions(id); err != nil {
		return err
	}
	run.ApprovedAt = nil
	run.ApprovedProposalHash = ""
	run.ApprovedOperationsJSON = ""
	run.ApprovedCanvasJSON = ""
	return nil
}
