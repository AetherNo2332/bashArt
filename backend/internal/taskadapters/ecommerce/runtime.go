package ecommerce

import (
	"time"

	"yingce/backend/internal/authz"
	taskmod "yingce/backend/internal/task"
)

// BuildTargetRegistry registers the fail-closed ecommerce project authorizer.
// A nil repository is a construction error so the control plane can never run
// ecommerce authorization half-wired.
func BuildTargetRegistry(repo Repository, now func() time.Time, ttl time.Duration) (*authz.Registry, error) {
	authorizer, err := NewAuthorizer(AuthorizerOptions{Repository: repo, Now: now, TTL: ttl})
	if err != nil {
		return nil, err
	}
	registry := authz.NewRegistry()
	if err = registry.RegisterTarget(KindEcommerceProject, authorizer); err != nil {
		return nil, err
	}
	return registry, nil
}

// BuildResultSink builds the ecommerce result sink and registers it on a fresh
// router under ConsumerEcommerce. The materializer must revalidate the target
// domain; the sink only proves the lease and binding tuple match.
func BuildResultSink(repo SinkRepository, materializer Materializer, now func() time.Time) (*ResultSink, *taskmod.SinkRouter, error) {
	sink, err := NewResultSink(SinkOptions{Repository: repo, Materializer: materializer, Now: now})
	if err != nil {
		return nil, nil, err
	}
	router := taskmod.NewSinkRouter()
	if err = sink.Register(router); err != nil {
		return nil, nil, err
	}
	return sink, router, nil
}
