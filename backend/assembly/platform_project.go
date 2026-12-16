package assembly

import (
	"context"
	"fmt"

	assetsapi "bashart/backend/capability/assets/api"
	identityapi "bashart/backend/capability/identity/api"
	projectapi "bashart/backend/modules/project/api"
)

// platformProjectAssets adapts the assets-owned version pin lookup to Project's
// narrow read port. Business validation and error classification remain in the
// Project module; assets confirms ownership and the concrete version.
type platformProjectAssets struct {
	assets interface {
		Pin(ctx context.Context, ownerUserID, assetID string, version int32) (assetsapi.AssetVersion, error)
	}
}

func (a *platformProjectAssets) Pin(ctx context.Context, ownerUserID, assetID string, version int32) (projectapi.AssetVersion, error) {
	if a == nil || a.assets == nil {
		return projectapi.AssetVersion{}, projectapi.ErrUnavailable
	}
	versionPin, err := a.assets.Pin(ctx, ownerUserID, assetID, version)
	if err != nil {
		return projectapi.AssetVersion{}, err
	}
	return projectapi.AssetVersion{
		ID: versionPin.ID, AssetID: versionPin.AssetID,
		Version: versionPin.Version, ResourceID: versionPin.ResourceID,
	}, nil
}

// platformProjectReferences adapts Project's binding reference into the
// assets-owned durable reference ledger. Assets atomically verifies ownership
// and the delete seal; the Project domain keeps its own release outbox.
type platformProjectReferences struct {
	assets interface {
		AcquireAssetReference(ctx context.Context, ownerUserID, refID, resourceID, kind, assetID, versionID string) error
		ReleaseAssetReference(ctx context.Context, ownerUserID, refID string) error
	}
}

func (r *platformProjectReferences) Acquire(ctx context.Context, ref projectapi.AssetReference) error {
	if r == nil || r.assets == nil {
		return projectapi.ErrUnavailable
	}
	return r.assets.AcquireAssetReference(ctx, ref.OwnerUserID, ref.RefID, ref.ResourceID, ref.Kind, ref.AssetID, ref.VersionID)
}

func (r *platformProjectReferences) Release(ctx context.Context, ref projectapi.AssetReference) error {
	if r == nil || r.assets == nil {
		return projectapi.ErrUnavailable
	}
	return r.assets.ReleaseAssetReference(ctx, ref.OwnerUserID, ref.RefID)
}

// platformProjectOccupancyConservative reports every source as unknown. This is
// deliberate: no project may be physically deleted while its cross-domain
// occupancy cannot be proved clear, and Canvas is outside this milestone.
type platformProjectOccupancyConservative struct{}

func (platformProjectOccupancyConservative) Check(_ context.Context, projectID string) (projectapi.OccupancyReport, error) {
	return projectapi.OccupancyReport{Sources: []projectapi.SourceOccupancy{
		{Source: projectapi.SourceTask, State: projectapi.OccupancyUnknown, Detail: "no owner-scoped project task query is wired"},
		{Source: projectapi.SourcePendingDispatch, State: projectapi.OccupancyUnknown, Detail: "pending dispatch query is not wired"},
		{Source: projectapi.SourceRelated, State: projectapi.OccupancyUnknown, Detail: "related-domain occupancy is not wired"},
		{Source: projectapi.SourceCanvas, State: projectapi.OccupancyUnknown, Detail: "Canvas is outside this milestone"},
	}}, nil
}

// platformProjectAccess delegates the administrator decision to identity. The
// Project module only sees its own narrow AccessGate shape.
type platformProjectAccess struct {
	identity interface {
		Authorize(ctx context.Context, subject identityapi.Principal, request identityapi.AccessRequest) error
	}
}

func (g *platformProjectAccess) AllowAdmin(ctx context.Context, principal projectapi.Principal) error {
	if g == nil || g.identity == nil {
		return fmt.Errorf("%w: identity access gate is not wired", projectapi.ErrDenied)
	}
	if principal.Role != "admin" {
		return fmt.Errorf("%w: administrator role is required", projectapi.ErrDenied)
	}
	if err := g.identity.Authorize(ctx, identityPrincipalFromProject(principal), identityapi.AccessRequest{
		Kind: "settings", Capability: identityapi.Capability("admin"), Owners: []string{principal.UserID},
	}); err != nil {
		return fmt.Errorf("%w: %v", projectapi.ErrDenied, err)
	}
	return nil
}
