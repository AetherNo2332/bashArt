package app

import (
	"context"
	"errors"

	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/authz"
	"yingce/backend/internal/identity"
	taskmod "yingce/backend/internal/task"
	ecommerceadapter "yingce/backend/internal/taskadapters/ecommerce"
)

// ErrEcommerceMaterializerPending is returned until the ecommerce result
// materializer is wired. It fails closed instead of reporting a false success.
// Debt: ECOMMERCE-MATERIALIZER-01.
var ErrEcommerceMaterializerPending = errors.New("ecommerce task runtime: result materializer is not wired")

// EcommerceTaskTargetRegistry builds the target authorizer registry that the
// task control plane uses for ecommerce submissions. Construction is strict:
// a missing repository or a failed registration is cached and returned on
// every call so ecommerce authorization can never run half-wired.
func (s *Service) EcommerceTaskTargetRegistry() (*authz.Registry, error) {
	if s.ecommerceTargetRegistry != nil {
		return s.ecommerceTargetRegistry, nil
	}
	if s.ecommerceTargetErr != nil {
		return nil, s.ecommerceTargetErr
	}
	if s.repo == nil {
		s.ecommerceTargetErr = ecommerceadapter.ErrUnavailable
		return nil, s.ecommerceTargetErr
	}
	authorizer, err := ecommerceadapter.NewAuthorizer(ecommerceadapter.AuthorizerOptions{Repository: s.repo})
	if err != nil {
		s.ecommerceTargetErr = err
		return nil, err
	}
	registry := authz.NewRegistry()
	if err = registry.RegisterTarget(ecommerceadapter.KindEcommerceProject, authorizer); err != nil {
		s.ecommerceTargetErr = err
		return nil, err
	}
	s.ecommerceTargetRegistry = registry
	return registry, nil
}

// EcommerceTaskResultSink registers the ecommerce result sink for the task
// control plane. The sink revalidates the execution lease before delegating;
// the router only routes by consumer kind.
func (s *Service) EcommerceTaskResultSink() (*ecommerceadapter.ResultSink, error) {
	if s.ecommerceResultSink != nil {
		return s.ecommerceResultSink, nil
	}
	if s.ecommerceResultSinkErr != nil {
		return nil, s.ecommerceResultSinkErr
	}
	if s.repo == nil {
		s.ecommerceResultSinkErr = ecommerceadapter.ErrUnavailable
		return nil, s.ecommerceResultSinkErr
	}
	sink, err := ecommerceadapter.NewResultSink(ecommerceadapter.SinkOptions{
		Repository:   s.repo,
		Materializer: ecommerceTaskMaterializer{service: s},
	})
	if err != nil {
		s.ecommerceResultSinkErr = err
		return nil, err
	}
	router := taskmod.NewSinkRouter()
	if err = sink.Register(router); err != nil {
		s.ecommerceResultSinkErr = err
		return nil, err
	}
	s.ecommerceResultRouter = router
	s.ecommerceResultSink = sink
	return sink, nil
}

// ecommerceTaskMaterializer is the migration bridge between the task result
// sink and the ecommerce workbench persistence. Until the result write path is
// moved behind an ExecutionLease, it fails closed instead of pretending the
// result was stored.
type ecommerceTaskMaterializer struct {
	service *Service
}

func (m ecommerceTaskMaterializer) Materialize(ctx context.Context, taskID string) error {
	if m.service == nil || m.service.repo == nil || ctx == nil {
		return ErrEcommerceMaterializerPending
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return ErrEcommerceMaterializerPending
}

var _ ecommerceadapter.Materializer = ecommerceTaskMaterializer{}

// EcommerceTaskPrincipal mints the principal used to authorize an ecommerce
// target. It delegates to the single app-level TaskPrincipal so ecommerce and
// canvas cannot drift into two identity mappings, and it keeps the ecommerce
// adapter's error contract for an unavailable repository or unknown account.
func (s *Service) EcommerceTaskPrincipal(userID string) (identity.Principal, error) {
	principal, err := s.TaskPrincipal(userID)
	switch {
	case errors.Is(err, errTaskPrincipalUnavailable):
		return identity.Principal{}, ecommerceadapter.ErrUnavailable
	case errors.Is(err, errTaskPrincipalAccount):
		return identity.Principal{}, ecommerceadapter.ErrPrincipalRequired
	case errors.Is(err, modelaccess.ErrUnsupportedRole):
		return identity.Principal{}, authz.ErrInvalidUserFacts
	default:
		return principal, err
	}
}
