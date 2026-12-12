package bootstrap

import (
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/repository"
)

func newStep17CanvasSplitModels(repo *repository.Repository, resolve func(userID, token string) (runops.SplitSelection, error)) func(string) runops.SplitModelReader {
	return runops.NewCanvasSplitModels(repo, resolve)
}
