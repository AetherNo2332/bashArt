package materializer

import (
	"context"
	"errors"
	"sync"

	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// ErrUnavailable means the materializer was built without its repository or
// command service. Every entry point fails closed instead of skipping the write.
var ErrUnavailable = errors.New("canvas materializer: repository or command service is not wired")

// Options carries the application hooks the materializer needs. The task-side
// canvasbinding facade forwards its own ServiceOptions values here so one
// configuration surface drives both packages.
type Options struct {
	PrepareOutput   func(context.Context, model.Task, model.CanvasTaskBinding) (model.Task, error)
	ValidateOutputs func(context.Context, *repository.Repository, string, int, int64) error
}

// Service owns canvas task result materialization: durable outputs, media
// version settlement, previs scenes and serialized uncertainty acknowledgement.
// Authority never comes from client input; every write runs through
// commands.Service host policy with the binding or lease principal.
type Service struct {
	repo          *repository.Repository
	commands      *commands.Service
	options       Options
	materializeMu sync.Mutex
}

// New builds the canvas materializer.
func New(repo *repository.Repository, cs *commands.Service, options ...Options) *Service {
	s := &Service{repo: repo, commands: cs}
	if len(options) > 0 {
		s.options = options[0]
	}
	return s
}

// ready reports whether the materializer can touch durable state at all.
func (s *Service) ready() error {
	if s == nil || s.repo == nil || s.commands == nil {
		return ErrUnavailable
	}
	return nil
}
