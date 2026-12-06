package app

import (
	"context"
	"errors"

	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
	tasks "yingce/backend/internal/task/canvasbinding"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
)

// CanvasCommandServices lazily enables the durable canvas command/task chain
// used by the web canvas so previs submissions and materialization use one
// permissioned path. Construction errors fail closed: the returned service
// denies every command instead of falling back to the legacy self-owner check.
func (s *Service) CanvasCommandServices() (*commands.Service, *tasks.Service) {
	if s.canvasCommands != nil && s.canvasTasks != nil {
		return s.canvasCommands, s.canvasTasks
	}
	if cmds, ts, err := s.CanvasCommandServicesStrict(); err == nil {
		return cmds, ts
	}
	if s.canvasCommands == nil || s.canvasTasks == nil {
		s.canvasCommands = commands.NewService(s.repo, commands.ServiceOptions{Authorize: denyCanvasCommand})
		s.canvasTasks = tasks.NewService(s.repo, s.canvasCommands, s.CanvasTaskSubmitter(), s.CanvasTaskOptions())
	}
	return s.canvasCommands, s.canvasTasks
}

// CanvasCommandServicesStrict builds the production canvas command/task pair.
// A nil repository, missing target authorizer, or sink construction error is a
// construction failure and must not be silently downgraded.
func (s *Service) CanvasCommandServicesStrict() (*commands.Service, *tasks.Service, error) {
	if s.canvasCommandErr != nil {
		return nil, nil, s.canvasCommandErr
	}
	if s.canvasCommands != nil && s.canvasTasks != nil && s.canvasResultSink != nil {
		return s.canvasCommands, s.canvasTasks, nil
	}
	if s.repo == nil {
		s.canvasCommandErr = commands.ErrRepositoryRequired
		return nil, nil, s.canvasCommandErr
	}
	authorizer, err := canvasadapter.NewAuthorizer(canvasadapter.AuthorizerOptions{Repository: s.repo})
	if err != nil {
		s.canvasCommandErr = err
		return nil, nil, err
	}
	cmds, err := commands.NewServiceStrict(s.repo, commands.ServiceOptions{
		Validation: s.CanvasCommandValidation,
		Authorize:  canvasadapter.CommandAuthorizer(authorizer),
	})
	if err != nil {
		s.canvasCommandErr = err
		return nil, nil, err
	}
	s.canvasCommands = cmds
	s.canvasTasks = tasks.NewService(s.repo, cmds, s.CanvasTaskSubmitter(), s.CanvasTaskOptions())
	if _, err = s.CanvasTaskResultSink(); err != nil {
		s.canvasCommandErr = err
		return nil, nil, err
	}
	s.canvasCommandMode = true
	return s.canvasCommands, s.canvasTasks, nil
}

// CanvasTaskResultSink registers the canvas result sink for the task control
// plane. The sink is constructed lazily with the same repository and
// materializer adapter; duplicate registration is rejected by the router.
func (s *Service) CanvasTaskResultSink() (*canvasadapter.ResultSink, error) {
	if s.canvasResultSink != nil {
		return s.canvasResultSink, nil
	}
	if s.canvasResultSinkErr != nil {
		return nil, s.canvasResultSinkErr
	}
	if s.canvasTasks == nil || s.repo == nil {
		s.canvasResultSinkErr = errors.New("canvas result sink: task service is not wired")
		return nil, s.canvasResultSinkErr
	}
	sink, err := canvasadapter.NewResultSink(canvasadapter.SinkOptions{
		Repository:   s.repo,
		Materializer: canvasTaskMaterializer{service: s.canvasTasks},
	})
	if err != nil {
		s.canvasResultSinkErr = err
		return nil, err
	}
	router := taskmod.NewSinkRouter()
	if err = sink.Register(router); err != nil {
		s.canvasResultSinkErr = err
		return nil, err
	}
	s.canvasResultRouter = router
	s.canvasResultSink = sink
	return sink, nil
}

// canvasTaskMaterializer adapts the canvas task service to the sink interface.
// The sink has already validated the lease; the materializer revalidates it
// against the durable control binding before any canvas write.
type canvasTaskMaterializer struct {
	service *tasks.Service
}

func (m canvasTaskMaterializer) MaterializeLeased(ctx context.Context, lease taskmod.ExecutionLease) error {
	if m.service == nil {
		return canvasadapter.ErrMaterializerMissing
	}
	return m.service.MaterializeLeased(ctx, lease)
}

// denyCanvasCommand is the fail-closed authorizer used when the strict
// composition root cannot be built.
func denyCanvasCommand(context.Context, *repository.Repository, identity.Principal, string, string) error {
	return commands.ErrAuthorizeRequired
}
