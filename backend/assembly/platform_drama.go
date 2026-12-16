package assembly

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"

	assetsapi "bashart/backend/capability/assets/api"
	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/identity"
	identityapi "bashart/backend/capability/identity/api"
	"bashart/backend/capability/task"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/sqltext"
	dramaapi "bashart/backend/modules/drama/api"
	projectapi "bashart/backend/modules/project/api"
)

// platformDramaAccess authorizes Drama's single action axis through identity.
// Read/analyze need read; every mutation, production, confirmation or export
// needs write. Identity rechecks live account state and ownership.
type platformDramaAccess struct {
	identity *identity.Module
}

func (a *platformDramaAccess) Authorize(ctx context.Context, caller dramaapi.Caller, action string, target dramaapi.AuthTarget) error {
	if a == nil || a.identity == nil {
		return fmt.Errorf("%w: identity is not wired", dramaapi.ErrDenied)
	}
	if strings.TrimSpace(caller.UserID) == "" || strings.TrimSpace(target.OwnerUserID) == "" ||
		target.OwnerUserID != caller.UserID {
		return fmt.Errorf("%w: the work is not owned by the caller", dramaapi.ErrDenied)
	}
	subject, err := platformIdentitySubject(ctx, a.identity, caller.UserID)
	if err != nil {
		return fmt.Errorf("%w: %v", dramaapi.ErrDenied, err)
	}
	capability := identityapi.Capability("write")
	if action == dramaapi.ActionRead || action == dramaapi.ActionAnalyze {
		capability = identityapi.Capability("read")
	}
	if err := a.identity.Authorize(ctx, subject, identityapi.AccessRequest{
		Kind: "drama", Capability: capability, Owners: []string{target.OwnerUserID},
	}); err != nil {
		return fmt.Errorf("%w: %v", dramaapi.ErrDenied, err)
	}
	return nil
}

// platformDramaProjects adapts modules/project's write lease gate to Drama's
// narrow port. The caller is re-resolved from identity at each Begin/Commit/
// Abort so a stale or cross-account caller cannot reuse another user's lease.
type platformDramaProjects struct {
	identity *identity.Module
	gate     projectapi.WriteGate
}

func (g *platformDramaProjects) principal(ctx context.Context, caller dramaapi.Caller) (projectapi.Principal, error) {
	if g == nil || g.identity == nil || g.gate == nil {
		return projectapi.Principal{}, fmt.Errorf("%w: project write gate is not wired", dramaapi.ErrUnavailable)
	}
	subject, err := platformIdentitySubject(ctx, g.identity, caller.UserID)
	if err != nil {
		return projectapi.Principal{}, fmt.Errorf("%w: %v", dramaapi.ErrDenied, err)
	}
	return projectPrincipalFromIdentity(subject), nil
}

func mapDramaProjectGateError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, projectapi.ErrDenied):
		return fmt.Errorf("%w: %v", dramaapi.ErrDenied, err)
	case errors.Is(err, projectapi.ErrNotFound):
		return fmt.Errorf("%w: %v", dramaapi.ErrNotFound, err)
	case errors.Is(err, projectapi.ErrArchived), errors.Is(err, projectapi.ErrWriteBusy),
		errors.Is(err, projectapi.ErrWriteExpired), errors.Is(err, projectapi.ErrRevisionConflict),
		errors.Is(err, projectapi.ErrConflict):
		return fmt.Errorf("%w: %v", dramaapi.ErrConflict, err)
	case errors.Is(err, projectapi.ErrInvalid):
		return fmt.Errorf("%w: %v", dramaapi.ErrInvalid, err)
	default:
		return fmt.Errorf("%w: %v", dramaapi.ErrUnavailable, err)
	}
}

func (g *platformDramaProjects) BeginWrite(ctx context.Context, caller dramaapi.Caller, projectID, workID, action string) (dramaapi.ProjectWriteLease, error) {
	principal, err := g.principal(ctx, caller)
	if err != nil {
		return dramaapi.ProjectWriteLease{}, err
	}
	kind := projectapi.WriteKindContent
	if action == dramaapi.ActionProduce {
		kind = projectapi.WriteKindDispatch
	}
	lease, err := g.gate.BeginWrite(ctx, principal, projectapi.WriteIntent{
		ProjectID: strings.TrimSpace(projectID), Kind: kind, TargetID: strings.TrimSpace(workID),
	})
	if err != nil {
		return dramaapi.ProjectWriteLease{}, mapDramaProjectGateError(err)
	}
	return dramaapi.ProjectWriteLease{
		ID: lease.ID, ProjectID: lease.ProjectID, Kind: lease.Kind, TargetID: lease.TargetID,
		Revision: lease.Revision, ExpiresAt: lease.ExpiresAt,
	}, nil
}

func (g *platformDramaProjects) CommitWrite(ctx context.Context, caller dramaapi.Caller, leaseID string) error {
	principal, err := g.principal(ctx, caller)
	if err != nil {
		return err
	}
	_, err = g.gate.CommitWrite(ctx, principal, leaseID)
	return mapDramaProjectGateError(err)
}

func (g *platformDramaProjects) AbortWrite(ctx context.Context, caller dramaapi.Caller, leaseID string) error {
	principal, err := g.principal(ctx, caller)
	if err != nil {
		return err
	}
	return mapDramaProjectGateError(g.gate.AbortWrite(ctx, principal, leaseID))
}

// platformDramaTasks adapts Drama's provider-neutral task port to the one
// capability/task control plane and the ordinary generation worker.
type platformDramaTasks struct {
	identity  *identity.Module
	tasks     *task.Module
	models    platformLogicalModelCatalog
	preferred map[string]string
	db        *sql.DB
	dialect   string
	catalog   interface {
		Create(ctx context.Context, ownerUserID, folderID, name, kind string) (assetsapi.Asset, error)
		AddVersion(ctx context.Context, ownerUserID, assetID, resourceID string) (assetsapi.AssetVersion, error)
		Resource(ctx context.Context, userID, resourceID string) (assetsapi.Resource, error)
	}
	outputMu sync.Mutex
}

func mapDramaTaskError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, taskapi.ErrDenied):
		return fmt.Errorf("%w: %v", dramaapi.ErrDenied, err)
	case errors.Is(err, taskapi.ErrNotFound):
		return fmt.Errorf("%w: %v", dramaapi.ErrNotFound, err)
	case errors.Is(err, taskapi.ErrConflict):
		return fmt.Errorf("%w: %v", dramaapi.ErrConflict, err)
	case errors.Is(err, taskapi.ErrChargeLimitExceeded), errors.Is(err, billingapi.ErrInsufficientCredits):
		return fmt.Errorf("%w: %v", dramaapi.ErrInsufficientBalance, err)
	case errors.Is(err, taskapi.ErrInvalid), errors.Is(err, taskapi.ErrFingerprintMismatch):
		return fmt.Errorf("%w: %v", dramaapi.ErrInvalid, err)
	default:
		return fmt.Errorf("%w: %v", dramaapi.ErrUnavailable, err)
	}
}

func (t *platformDramaTasks) principal(ctx context.Context, caller dramaapi.Caller) (taskapi.Principal, error) {
	if t == nil || t.identity == nil || t.tasks == nil {
		return taskapi.Principal{}, fmt.Errorf("%w: drama task adapter is not wired", dramaapi.ErrUnavailable)
	}
	subject, err := platformIdentitySubject(ctx, t.identity, caller.UserID)
	if err != nil {
		return taskapi.Principal{}, fmt.Errorf("%w: %v", dramaapi.ErrDenied, err)
	}
	return taskPrincipalFromIdentity(subject), nil
}

// dramaGenerationOptions removes Drama's own bookkeeping keys before handing
// parameters to the generation capability. Those keys belong in Task metadata,
// not in a model capability option schema.
func dramaGenerationOptions(in map[string]any) map[string]any {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]any, len(in))
	for key, value := range in {
		switch key {
		case "drama_job_id", "mode":
			continue
		default:
			out[key] = value
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (t *platformDramaTasks) intent(ctx context.Context, submission dramaapi.TaskSubmission) (taskapi.Intent, error) {
	capability := strings.ToLower(strings.TrimSpace(submission.Capability))
	if capability == "" {
		return taskapi.Intent{}, fmt.Errorf("%w: task capability is required", dramaapi.ErrInvalid)
	}
	if capability == "render" {
		return taskapi.Intent{}, fmt.Errorf("%w: the real render executor is not wired", dramaapi.ErrUnavailable)
	}
	preferred := ""
	if t.preferred != nil {
		preferred = t.preferred[capability]
		// The explicit TaskSubmission model wins over the platform default.
		if strings.TrimSpace(submission.Model) != "" {
			preferred = submission.Model
		}
	}
	modelID, err := platformChooseModel(ctx, t.models, preferred, capability)
	if err != nil {
		return taskapi.Intent{}, fmt.Errorf("%w: %v", dramaapi.ErrUnavailable, err)
	}
	references := make([]taskapi.Reference, 0, len(submission.References))
	for _, ref := range submission.References {
		references = append(references, taskapi.Reference{
			ResourceID: ref.ResourceID, Kind: ref.Kind, Role: ref.Role,
		})
	}
	operation := strings.TrimSpace(submission.Operation)
	if operation == "" {
		operation = capability
	}
	return taskapi.Intent{
		Capability: capability, Operation: operation, Model: modelID, Prompt: submission.Prompt,
		Width: submission.Width, Height: submission.Height, Resolution: submission.Resolution,
		References: references, Options: dramaGenerationOptions(submission.Options),
		MaxChargeMicrocredits: submission.MaxChargeMicrocredits,
	}, nil
}

func (t *platformDramaTasks) target(caller dramaapi.Caller) taskapi.Target {
	return taskapi.Target{Kind: "drama", ID: caller.UserID}
}

func (t *platformDramaTasks) Submit(ctx context.Context, caller dramaapi.Caller, submission dramaapi.TaskSubmission) (dramaapi.TaskHandle, error) {
	principal, err := t.principal(ctx, caller)
	if err != nil {
		return dramaapi.TaskHandle{}, err
	}
	intent, err := t.intent(ctx, submission)
	if err != nil {
		return dramaapi.TaskHandle{}, err
	}
	metadata := map[string]string{
		"drama_job_id": submission.JobID, "drama_work_id": submission.WorkID,
		"drama_episode_id": submission.EpisodeID, "drama_shot_id": submission.ShotID,
		"drama_kind": submission.Kind,
	}
	handle, err := t.tasks.SubmitForPrincipal(ctx, principal, taskapi.Submission{
		Target: t.target(caller), ConsumerKind: "drama", Application: "drama",
		// The durable delivery sink can reconcile a whole work from its id;
		// the concrete job/episode/shot ids are retained in task metadata.
		BusinessRef: submission.WorkID, IdempotencyKey: submission.IdempotencyKey,
		OperationID: submission.JobID, Metadata: metadata, Intent: intent,
	})
	if err != nil {
		return dramaapi.TaskHandle{}, mapDramaTaskError(err)
	}
	return dramaapi.TaskHandle{TaskID: handle.TaskID, OrderID: handle.OrderID, Status: handle.Status}, nil
}

func (t *platformDramaTasks) Quote(ctx context.Context, caller dramaapi.Caller, submission dramaapi.TaskSubmission) (int64, error) {
	principal, err := t.principal(ctx, caller)
	if err != nil {
		return 0, err
	}
	intent, err := t.intent(ctx, submission)
	if err != nil {
		return 0, err
	}
	quote, err := t.tasks.QuoteTask(ctx, principal, t.target(caller), intent)
	if err != nil {
		return 0, mapDramaTaskError(err)
	}
	return quote.AmountMicrocredits, nil
}

func (t *platformDramaTasks) Snapshot(ctx context.Context, caller dramaapi.Caller, taskID string) (dramaapi.TaskView, error) {
	principal, err := t.principal(ctx, caller)
	if err != nil {
		return dramaapi.TaskView{}, err
	}
	snapshot, err := t.tasks.Snapshot(ctx, principal, taskID)
	if err != nil {
		return dramaapi.TaskView{}, mapDramaTaskError(err)
	}
	resources := make([]dramaapi.TaskResource, 0, len(snapshot.Resources))
	for _, resource := range snapshot.Resources {
		out := dramaapi.TaskResource{
			ID: resource.ID, Kind: resource.Kind, Role: resource.Role, Name: resource.Name,
			ResourceID: resource.ID,
		}
		if platformDramaMediaKind(resource.Kind) && strings.TrimSpace(resource.ID) != "" {
			// Task rows carry resource ids only. The consumer adapter attaches
			// the generated media to the assets catalog so Drama can record a
			// real, readable clip without reading assets tables itself.
			if version, duration, linkErr := t.attachGeneratedAsset(ctx, caller.UserID, resource.ID, resource.Kind); linkErr == nil {
				out.AssetID = version.AssetID
				out.AssetVersion = int(version.Version)
				out.ResourceID = version.ResourceID
				out.DurationMillis = duration
			}
		}
		resources = append(resources, out)
	}
	return dramaapi.TaskView{
		TaskID: snapshot.ID, OrderID: snapshot.Billing.OrderID,
		Status: snapshot.Execution.Status, BillingStatus: snapshot.Billing.Status,
		ResultJSON: string(snapshot.Result), TailFramePending: false, Resources: resources,
	}, nil
}

func platformDramaMediaKind(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "image", "video", "audio":
		return true
	default:
		return false
	}
}

// attachGeneratedAsset is idempotent: an existing resource-to-asset-version
// link is reused; only a genuinely unlinked generated resource is registered
// through the assets capability's public write ports. The process mutex avoids
// two local reconcile calls creating duplicate links for the same resource.
func (t *platformDramaTasks) attachGeneratedAsset(ctx context.Context, ownerUserID, resourceID, kind string) (assetsapi.AssetVersion, int64, error) {
	if t == nil || t.db == nil || t.catalog == nil || strings.TrimSpace(ownerUserID) == "" || strings.TrimSpace(resourceID) == "" {
		return assetsapi.AssetVersion{}, 0, errors.New("generated asset linkage is not wired")
	}
	t.outputMu.Lock()
	defer t.outputMu.Unlock()
	query := sqltext.Rebind(`SELECT av.asset_id, av.version, av.id, av.resource_id, av.created_at
FROM asset_versions av JOIN assets a ON a.id = av.asset_id
WHERE av.resource_id = ? AND a.owner_user_id = ?
ORDER BY av.created_at ASC, av.id ASC LIMIT 1`, t.dialect)
	var assetID, versionID, linkedResource string
	var versionNumber int32
	var createdAt string
	err := t.db.QueryRowContext(ctx, query, resourceID, ownerUserID).Scan(&assetID, &versionNumber, &versionID, &linkedResource, &createdAt)
	var version assetsapi.AssetVersion
	if errors.Is(err, sql.ErrNoRows) {
		asset, createErr := t.catalog.Create(ctx, ownerUserID, "", "Task output "+resourceID, kind)
		if createErr != nil {
			return assetsapi.AssetVersion{}, 0, createErr
		}
		created, addErr := t.catalog.AddVersion(ctx, ownerUserID, asset.ID, resourceID)
		if addErr != nil {
			return assetsapi.AssetVersion{}, 0, addErr
		}
		version = created
	} else if err != nil {
		return assetsapi.AssetVersion{}, 0, err
	} else {
		version = assetsapi.AssetVersion{ID: versionID, AssetID: assetID, Version: versionNumber, ResourceID: linkedResource}
	}
	resource, err := t.catalog.Resource(ctx, ownerUserID, resourceID)
	if err != nil {
		return assetsapi.AssetVersion{}, 0, err
	}
	return version, resource.DurationMillis, nil
}

// platformDramaBilling projects the single billing ledger read-only for Drama.
type platformDramaBilling struct {
	billing interface {
		Order(ctx context.Context, orderID string) (billingapi.Order, error)
	}
}

func (b *platformDramaBilling) Order(ctx context.Context, orderID string) (dramaapi.BillingOrder, error) {
	if b == nil || b.billing == nil {
		return dramaapi.BillingOrder{}, fmt.Errorf("%w: billing is not wired", dramaapi.ErrUnavailable)
	}
	order, err := b.billing.Order(ctx, orderID)
	if err != nil {
		if errors.Is(err, billingapi.ErrNotFound) {
			return dramaapi.BillingOrder{}, fmt.Errorf("%w: %v", dramaapi.ErrNotFound, err)
		}
		return dramaapi.BillingOrder{}, fmt.Errorf("%w: %v", dramaapi.ErrUnavailable, err)
	}
	reserved, err := bigToInt64(order.ReservedMicrocredits)
	if err != nil {
		return dramaapi.BillingOrder{}, fmt.Errorf("%w: %v", dramaapi.ErrUnavailable, err)
	}
	actual, err := bigToInt64(order.ActualMicrocredits)
	if err != nil {
		return dramaapi.BillingOrder{}, fmt.Errorf("%w: %v", dramaapi.ErrUnavailable, err)
	}
	refunded, err := bigToInt64(order.RefundedMicrocredits)
	if err != nil {
		return dramaapi.BillingOrder{}, fmt.Errorf("%w: %v", dramaapi.ErrUnavailable, err)
	}
	return dramaapi.BillingOrder{
		OrderID: order.ID, Status: order.Status, AmountMicrocredits: reserved,
		ActualMicrocredits: actual, RefundedMicrocredits: refunded,
	}, nil
}

// platformDramaWallet reads the same account balance billing owns.
type platformDramaWallet struct {
	billing interface {
		Account(ctx context.Context, userID string) (billingapi.Account, error)
	}
}

func (w *platformDramaWallet) Available(ctx context.Context, userID string) (int64, error) {
	if w == nil || w.billing == nil {
		return 0, fmt.Errorf("%w: billing is not wired", dramaapi.ErrUnavailable)
	}
	account, err := w.billing.Account(ctx, userID)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", dramaapi.ErrUnavailable, err)
	}
	available, err := bigToInt64(account.AvailableMicrocredits)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", dramaapi.ErrUnavailable, err)
	}
	return available, nil
}

// platformDramaAssets pins a concrete asset version for Drama's write gate.
type platformDramaAssets struct {
	assets interface {
		Pin(ctx context.Context, ownerUserID, assetID string, version int32) (assetsapi.AssetVersion, error)
	}
}

func (a *platformDramaAssets) Pin(ctx context.Context, ownerUserID, assetID string, version int) (dramaapi.AssetVersion, error) {
	if a == nil || a.assets == nil {
		return dramaapi.AssetVersion{}, fmt.Errorf("%w: assets is not wired", dramaapi.ErrUnavailable)
	}
	if version <= 0 || version > int(^uint32(0)>>1) {
		return dramaapi.AssetVersion{}, fmt.Errorf("%w: invalid asset version", dramaapi.ErrInvalid)
	}
	pinned, err := a.assets.Pin(ctx, ownerUserID, assetID, int32(version))
	if err != nil {
		if errors.Is(err, assetsapi.ErrNotFound) || errors.Is(err, assetsapi.ErrInvalidInput) {
			return dramaapi.AssetVersion{}, fmt.Errorf("%w: %v", dramaapi.ErrInvalid, err)
		}
		return dramaapi.AssetVersion{}, fmt.Errorf("%w: %v", dramaapi.ErrUnavailable, err)
	}
	return dramaapi.AssetVersion{
		AssetID: pinned.AssetID, Version: int(pinned.Version),
		AssetVersionID: pinned.ID, ResourceID: pinned.ResourceID,
	}, nil
}

// platformDramaMedia checks the stored resource row through assets. A readable
// verdict requires a non-empty stored resource kind and bytes; Canvas is not
// involved. It never invents a media probe.
type platformDramaMedia struct {
	assets interface {
		Resource(ctx context.Context, userID, resourceID string) (assetsapi.Resource, error)
	}
}

func (m *platformDramaMedia) Readable(ctx context.Context, ownerUserID, resourceID string) (dramaapi.MediaProbe, error) {
	if m == nil || m.assets == nil {
		return dramaapi.MediaProbe{}, fmt.Errorf("%w: assets is not wired", dramaapi.ErrUnavailable)
	}
	resource, err := m.assets.Resource(ctx, ownerUserID, resourceID)
	if err != nil {
		return dramaapi.MediaProbe{}, err
	}
	readable := strings.TrimSpace(resource.Kind) != "" && resource.StoredBytes > 0
	reason := ""
	if !readable {
		reason = "resource has no readable stored media bytes"
	}
	return dramaapi.MediaProbe{
		Readable: readable, Bytes: resource.StoredBytes,
		DurationMillis: resource.DurationMillis, Reason: reason,
	}, nil
}

// platformDramaPackagerUnavailable is fail-closed until a real archive executor
// is injected. It never fabricates an export or import success.
type platformDramaPackagerUnavailable struct{}

func (platformDramaPackagerUnavailable) Export(context.Context, dramaapi.ExportRequest) (dramaapi.ExportResult, error) {
	return dramaapi.ExportResult{}, fmt.Errorf("%w: export packager is not implemented", dramaapi.ErrUnavailable)
}

func (platformDramaPackagerUnavailable) Import(context.Context, dramaapi.ImportRequest) (dramaapi.ImportExecution, error) {
	return dramaapi.ImportExecution{}, fmt.Errorf("%w: import unpackager is not implemented", dramaapi.ErrUnavailable)
}

// platformDramaRendererUnavailable is fail-closed until a real final-cut
// renderer is injected. It never fabricates a completed final cut.
type platformDramaRendererUnavailable struct{}

func (platformDramaRendererUnavailable) Render(context.Context, dramaapi.RenderRequest) (dramaapi.RenderResult, error) {
	return dramaapi.RenderResult{}, fmt.Errorf("%w: final-cut renderer is not implemented", dramaapi.ErrUnavailable)
}
