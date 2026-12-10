package bootstrap

import (
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/repository"
)

// The signed-token resolver remains the shared selection authority. This
// adapter only projects storage records; it never copies token validation.
type step17CanvasSplitModels struct {
	repo    *repository.Repository
	userID  string
	resolve func(userID, token string) (runops.SplitSelection, error)
}

func newStep17CanvasSplitModels(repo *repository.Repository, resolve func(userID, token string) (runops.SplitSelection, error)) func(string) runops.SplitModelReader {
	return func(userID string) runops.SplitModelReader { return &step17CanvasSplitModels{repo, userID, resolve} }
}
func (h *step17CanvasSplitModels) ResolveSplitSelection(token string) (runops.SplitSelection, error) {
	if h == nil || h.resolve == nil {
		return runops.SplitSelection{}, runops.ErrUnavailable
	}
	return h.resolve(h.userID, token)
}
func (h *step17CanvasSplitModels) SplitChannelModels(channelID string) ([]runops.SplitModel, error) {
	if h == nil || h.repo == nil {
		return nil, runops.ErrUnavailable
	}
	rows, err := h.repo.ChannelModels(channelID, false)
	if err != nil {
		return nil, err
	}
	result := make([]runops.SplitModel, 0, len(rows))
	for _, row := range rows {
		result = append(result, runops.SplitModel{Key: row.ModelKey, Capability: row.Capability})
	}
	return result, nil
}

var _ runops.SplitModelReader = (*step17CanvasSplitModels)(nil)
