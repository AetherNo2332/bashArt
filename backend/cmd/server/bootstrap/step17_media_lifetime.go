package bootstrap

import (
	"context"

	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/model"
)

// step17MediaLifetime adapts the original recovery and cancellation authority
// to the media runtime lifecycle. It holds no independent state.
type step17MediaLifetime struct {
	load func(string, string) (*model.CloudAgentExecution, error)
	svc  *Host
}

func (h *step17MediaLifetime) Verify(run mediaflow.Run) error {
	if h == nil || h.load == nil || h.svc == nil {
		return mediaflow.ErrUnavailable
	}
	row, err := h.load(run.UserID, run.RunID)
	if err != nil {
		return err
	}
	state, err := cloudAgentDecode(row)
	if err != nil {
		return err
	}
	if err := h.svc.verifyAgentCapabilityDirectory(&state); err != nil {
		return h.svc.stopIncompatibleAgentDirectory(row, &state, err)
	}
	return nil
}
func (h *step17MediaLifetime) Terminate(run mediaflow.Run, message string) error {
	if h == nil || h.load == nil || h.svc == nil {
		return mediaflow.ErrUnavailable
	}
	row, err := h.load(run.UserID, run.RunID)
	if err != nil {
		return err
	}
	return h.svc.terminateCloudAgent(row, message)
}
func (h *step17MediaLifetime) FinishCleanup(ctx context.Context, run mediaflow.Run) error {
	if h == nil || h.load == nil || h.svc == nil {
		return mediaflow.ErrUnavailable
	}
	row, err := h.load(run.UserID, run.RunID)
	if err != nil {
		return err
	}
	return h.svc.finishCloudAgentCleanup(ctx, row)
}

var _ mediaflow.DirectoryGuard = (*step17MediaLifetime)(nil)
var _ mediaflow.CleanupHost = (*step17MediaLifetime)(nil)
