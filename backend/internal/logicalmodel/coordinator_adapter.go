package logicalmodel

import (
	"context"
	"time"
)

// PlatformCoordinator is the composition-side coordinator surface. It reports
// availability with HasRedis, while CoordinatorPort keeps Enabled for runtime
// call sites.
type PlatformCoordinator interface {
	HasRedis() bool
	RouteCatalogVersion(context.Context) (int64, error)
	BumpRouteCatalogVersion(context.Context) error
	RouteBlockedUntil(context.Context, string) (time.Time, error)
	BlockRoute(context.Context, string, time.Time) error
}

// NewPlatformCoordinator adapts a platform coordinator to CoordinatorPort. It
// returns nil for a nil port so composition can assign it unconditionally.
func NewPlatformCoordinator(port PlatformCoordinator) CoordinatorPort {
	if missingDependency(port) {
		return nil
	}
	return platformCoordinator{port}
}

type platformCoordinator struct{ port PlatformCoordinator }

func (c platformCoordinator) Enabled() bool { return c.port.HasRedis() }

func (c platformCoordinator) RouteCatalogVersion(ctx context.Context) (int64, error) {
	return c.port.RouteCatalogVersion(ctx)
}

func (c platformCoordinator) BumpRouteCatalogVersion(ctx context.Context) error {
	return c.port.BumpRouteCatalogVersion(ctx)
}

func (c platformCoordinator) RouteBlockedUntil(ctx context.Context, key string) (time.Time, error) {
	return c.port.RouteBlockedUntil(ctx, key)
}

func (c platformCoordinator) BlockRoute(ctx context.Context, key string, until time.Time) error {
	return c.port.BlockRoute(ctx, key, until)
}
