package app

import (
	"context"
	"errors"

	"yingce/backend/internal/authz"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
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
// target. It goes through authz.Factory.User so no caller can hand-build an
// owner or capability set. Disabled or unknown accounts fail closed.
func (s *Service) EcommerceTaskPrincipal(userID string) (identity.Principal, error) {
	if s.repo == nil {
		return identity.Principal{}, ecommerceadapter.ErrUnavailable
	}
	user, err := s.repo.User(userID)
	if err != nil || user == nil {
		return identity.Principal{}, ecommerceadapter.ErrPrincipalRequired
	}
	var role authz.AccountRole
	switch user.Role {
	case model.UserRoleUser:
		role = authz.AccountRoleUser
	case model.UserRoleAdmin:
		role = authz.AccountRoleAdmin
	default:
		return identity.Principal{}, authz.ErrInvalidUserFacts
	}
	status := authz.AccountStatus(user.Status)
	return authz.NewFactory().User(authz.UserFacts{
		ID: user.ID, Role: role, Status: status,
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite),
	})
}
