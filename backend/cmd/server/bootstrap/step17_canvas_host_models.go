package bootstrap

import (
	"context"

	"yingce/backend/internal/canvas/agentadapter/runops"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/repository"
)

func (h *step17CanvasHost) commandValidation(ctx context.Context, tx *repository.Repository, p identity.Principal) (commands.ValidationContext, error) {
	if h == nil || h.models == nil || tx == nil || ctx == nil {
		return commands.ValidationContext{Principal: p, ModelInputLimits: map[string]map[string]int{}}, canvasapp.ErrUnavailable
	}
	return runops.CommandValidation(ctx, tx, h.models, p)
}

func (h *step17CanvasHost) strictCommands(tx *repository.Repository) (*commands.Service, error) {
	if h == nil || tx == nil || h.models == nil {
		return nil, canvasapp.ErrUnavailable
	}
	return runops.StrictCanvasCommands(tx, h.models)
}
