package bootstrap

import (
	"log"
	"yingce/backend/internal/agent/sessionevent"
	"yingce/backend/internal/repository"
)

func newStep17SessionEvents(repo *repository.Repository) (*sessionevent.Service, error) {
	if repo == nil {
		return nil, sessionevent.ErrUnavailable
	}
	return &sessionevent.Service{Store: repo, Log: log.Printf}, nil
}
