package assembly

import (
	"context"
	"fmt"
	"strings"

	assetsapi "bashart/backend/capability/assets/api"
	"bashart/backend/capability/identity"
	identityapi "bashart/backend/capability/identity/api"
	"bashart/backend/capability/task"
	taskapi "bashart/backend/capability/task/api"
	canvasapi "bashart/backend/modules/canvas/api"
	"bashart/backend/modules/drama"
	dramaapi "bashart/backend/modules/drama/api"
	projectapi "bashart/backend/modules/project/api"
)

// platformProjectCanvases adapts Project's narrow canvas read catalog onto the
// canvas Lifecycle read face. The account principal is minted through identity;
// ownership filtering and missing/foreign/soft-deleted omissions stay in the
// canvas module.
type platformProjectCanvases struct {
	identity identitySubjectReader
	canvas   interface {
		SummariesByIDs(ctx context.Context, p identityapi.Principal, ids []string) ([]canvasapi.CanvasSummary, error)
	}
}

func (a *platformProjectCanvases) SummariesByIDs(ctx context.Context, ownerUserID string, canvasIDs []string) ([]canvasapi.CanvasSummary, error) {
	if a == nil || a.canvas == nil {
		return nil, projectapi.ErrUnavailable
	}
	principal, err := platformIdentitySubject(ctx, a.identity, ownerUserID)
	if err != nil {
		return nil, err
	}
	return a.canvas.SummariesByIDs(ctx, principal, canvasIDs)
}

var _ projectapi.CanvasCatalog = (*platformProjectCanvases)(nil)

// platformProjectAssets adapts the assets-owned version pin lookup to Project's
// narrow read port. Business validation and error classification remain in the
// Project module; assets confirms ownership and the concrete version.
type platformProjectAssets struct {
	assets interface {
		Pin(ctx context.Context, ownerUserID, assetID string, version int32) (assetsapi.AssetVersion, error)
	}
}

func (a *platformProjectAssets) Pin(ctx context.Context, ownerUserID, assetID string, version int32) (assetsapi.AssetVersion, error) {
	if a == nil || a.assets == nil {
		return assetsapi.AssetVersion{}, projectapi.ErrUnavailable
	}
	versionPin, err := a.assets.Pin(ctx, ownerUserID, assetID, version)
	if err != nil {
		return assetsapi.AssetVersion{}, err
	}
	return versionPin, nil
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

// platformProjectOccupancy answers the sources that can be proven today from
// their owning APIs. A task targeted at the project is a real in-flight answer;
// Drama works bound to the project are the real related-content answer. Pending
// dispatch and Canvas still have no proof port in this milestone and remain
// unknown, so deletion continues to fail closed rather than guessing clear.
type platformProjectOccupancy struct {
	identity *identity.Module
	tasks    *task.Module
	drama    *drama.Module
}

func (o *platformProjectOccupancy) Check(ctx context.Context, ownerUserID, projectID string) (projectapi.OccupancyReport, error) {
	taskSource := projectapi.SourceOccupancy{
		Source: projectapi.SourceTask, State: projectapi.OccupancyUnknown,
		Detail: "owner-scoped task occupancy could not be resolved",
	}
	relatedSource := projectapi.SourceOccupancy{
		Source: projectapi.SourceRelated, State: projectapi.OccupancyUnknown,
		Detail: "related-domain occupancy could not be resolved",
	}
	pendingSource := projectapi.SourceOccupancy{
		Source: projectapi.SourcePendingDispatch, State: projectapi.OccupancyUnknown,
		Detail: "pending dispatch intents have no proof port in this milestone",
	}
	canvasSource := projectapi.SourceOccupancy{
		Source: projectapi.SourceCanvas, State: projectapi.OccupancyUnknown,
		Detail: "Canvas is outside this milestone",
	}
	report := projectapi.OccupancyReport{Sources: []projectapi.SourceOccupancy{taskSource, pendingSource, relatedSource, canvasSource}}
	if o == nil || ownerUserID == "" || projectID == "" {
		return report, nil
	}
	if o.identity != nil && o.tasks != nil {
		subject, err := platformIdentitySubject(ctx, o.identity, ownerUserID)
		if err == nil {
			snapshots, queryErr := o.tasks.InFlight(ctx, taskPrincipalFromIdentity(subject), taskapi.Target{Kind: "project", ID: projectID})
			if queryErr == nil {
				running, queued := 0, 0
				for i := range snapshots {
					if strings.EqualFold(strings.TrimSpace(snapshots[i].Execution.Status), "queued") {
						queued++
					} else {
						running++
					}
				}
				if running == 0 {
					taskSource.State, taskSource.Count, taskSource.Detail = projectapi.OccupancyClear, 0, "no running task targets this project"
				} else {
					taskSource.State, taskSource.Count, taskSource.Detail = projectapi.OccupancyOccupied, running, "running tasks target this project"
				}
				if queued == 0 {
					pendingSource.State, pendingSource.Count, pendingSource.Detail = projectapi.OccupancyClear, 0, "no queued Task is waiting for dispatch"
				} else {
					pendingSource.State, pendingSource.Count, pendingSource.Detail = projectapi.OccupancyOccupied, queued, "queued Tasks await dispatch"
				}
				report.Sources[0] = taskSource
				report.Sources[1] = pendingSource
			}
		}
	}
	if o.drama != nil {
		works, err := o.drama.ListWorks(ctx, dramaapi.Caller{UserID: ownerUserID})
		if err == nil {
			count := 0
			for i := range works {
				if works[i].ProjectID == projectID {
					count++
				}
			}
			if count == 0 {
				relatedSource.State, relatedSource.Count, relatedSource.Detail = projectapi.OccupancyClear, 0, "no Drama work is bound to this project"
			} else {
				relatedSource.State, relatedSource.Count, relatedSource.Detail = projectapi.OccupancyOccupied, count, "Drama works are bound to this project"
			}
			report.Sources[2] = relatedSource
		}
	}
	return report, nil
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
