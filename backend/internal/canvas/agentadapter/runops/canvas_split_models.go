package runops

import "yingce/backend/internal/repository"

// CanvasSplitModels projects storage records behind the shared signed-token
// resolver. It never validates the token itself.
type CanvasSplitModels struct {
	repo    *repository.Repository
	userID  string
	resolve func(userID, token string) (SplitSelection, error)
}

func NewCanvasSplitModels(repo *repository.Repository, resolve func(userID, token string) (SplitSelection, error)) func(string) SplitModelReader {
	return func(userID string) SplitModelReader {
		return &CanvasSplitModels{repo: repo, userID: userID, resolve: resolve}
	}
}

func (h *CanvasSplitModels) ResolveSplitSelection(token string) (SplitSelection, error) {
	if h == nil || h.resolve == nil {
		return SplitSelection{}, ErrUnavailable
	}
	return h.resolve(h.userID, token)
}

func (h *CanvasSplitModels) SplitChannelModels(channelID string) ([]SplitModel, error) {
	if h == nil || h.repo == nil {
		return nil, ErrUnavailable
	}
	rows, err := h.repo.ChannelModels(channelID, false)
	if err != nil {
		return nil, err
	}
	result := make([]SplitModel, 0, len(rows))
	for _, row := range rows {
		result = append(result, SplitModel{Key: row.ModelKey, Capability: row.Capability})
	}
	return result, nil
}

var _ SplitModelReader = (*CanvasSplitModels)(nil)
