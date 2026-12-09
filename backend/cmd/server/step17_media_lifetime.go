package main

import (
	"context"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/service"
)

type step17MediaLifetime struct{ svc *service.Service }

func (h *step17MediaLifetime) Verify(run mediaflow.Run) error {
	if h == nil || h.svc == nil {
		return mediaflow.ErrUnavailable
	}
	return h.svc.VerifyAgentMediaDirectory(run)
}
func (h *step17MediaLifetime) Terminate(run mediaflow.Run, message string) error {
	if h == nil || h.svc == nil {
		return mediaflow.ErrUnavailable
	}
	return h.svc.TerminateAgentMedia(run, message)
}
func (h *step17MediaLifetime) FinishCleanup(ctx context.Context, run mediaflow.Run) error {
	if h == nil || h.svc == nil {
		return mediaflow.ErrUnavailable
	}
	return h.svc.FinishAgentMediaCleanup(ctx, run)
}

var _ mediaflow.DirectoryGuard = (*step17MediaLifetime)(nil)
var _ mediaflow.CleanupHost = (*step17MediaLifetime)(nil)
