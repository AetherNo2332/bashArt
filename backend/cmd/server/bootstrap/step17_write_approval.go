package bootstrap

import (
	"encoding/json"

	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/repository"
)

type step17WriteApprovalBindings = runops.WriteApprovalBindings

func newStep17WriteApprovalBindings(repo *repository.Repository, svc *Host) (*step17WriteApprovalBindings, error) {
	if repo == nil || svc == nil || step17MediaNil(svc.ResourceStorageLocker()) {
		return nil, runops.ErrUnavailable
	}
	return runops.NewWriteApprovalBindings(runops.WriteApprovalPorts{
		Repo:   repo,
		Locker: svc.ResourceStorageLocker,
		NodeHosts: func(tx *repository.Repository, userID string) (canvasruntime.NodeModelHost, canvasruntime.NodeProjectionHost, error) {
			if tx == nil || svc.AgentCanvasNodeHosts == nil {
				return nil, nil, runops.ErrUnavailable
			}
			return svc.AgentCanvasNodeHosts(tx, userID)
		},
		Director: func(tx *repository.Repository) (runops.DirectorCanvas, error) {
			if tx == nil || svc.AgentCanvasDirectorForStore == nil {
				return nil, runops.ErrUnavailable
			}
			return svc.AgentCanvasDirectorForStore(tx)
		},
		Pin: func(tx *repository.Repository, userID, runID, approvalID string, raw json.RawMessage) error {
			var prepared step17MediaPrepared
			if err := json.Unmarshal(raw, &prepared); err != nil {
				return err
			}
			return canvasruntime.PinPreparedMedia(tx, userID, runID, approvalID, &prepared)
		},
	})
}
