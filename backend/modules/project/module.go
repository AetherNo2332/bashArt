package project

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"bashart/backend/modules/project/api"
)

// Module is the project aggregate: project head lifecycle, project asset
// catalog organization, history and the project-owned write gate. Its only
// state is the frozen set of narrow ports injected once in New.
type Module struct {
	store      api.Store
	assets     api.AssetCatalog
	references api.AssetReferences
	canvases   api.CanvasCatalog
	occupancy  api.Occupancy
	access     api.AccessGate
	audit      api.AuditSink
	now        func() time.Time
	newID      func() (string, error)
}

// New is the only constructor of modules/project.
func New(deps api.Deps) (*Module, error) {
	if deps.Store == nil || deps.Assets == nil || deps.References == nil || deps.Canvases == nil || deps.Occupancy == nil ||
		deps.Access == nil || deps.Audit == nil || deps.Now == nil || deps.NewID == nil {
		return nil, fmt.Errorf("%w: project Store, Assets, References, Canvases, Occupancy, Access, Audit, Now and NewID are required", api.ErrInvalid)
	}
	return &Module{store: deps.Store, assets: deps.Assets, references: deps.References,
		canvases: deps.Canvases, occupancy: deps.Occupancy, access: deps.Access, audit: deps.Audit, now: deps.Now, newID: deps.NewID}, nil
}

func requireUser(principal api.Principal) error {
	if strings.TrimSpace(principal.UserID) == "" || principal.OwnerKind != "user" {
		return fmt.Errorf("%w: a user principal is required", api.ErrDenied)
	}
	return nil
}

func cleanID(id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", fmt.Errorf("%w: id is required", api.ErrInvalid)
	}
	return id, nil
}

func cleanName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || utf8.RuneCountInString(name) > api.MaxNameLength {
		return "", fmt.Errorf("%w: name must be 1..%d characters", api.ErrInvalid, api.MaxNameLength)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", fmt.Errorf("%w: name contains control characters", api.ErrInvalid)
		}
	}
	return name, nil
}

func cleanDescription(raw string) (string, error) {
	description := strings.TrimSpace(raw)
	if utf8.RuneCountInString(description) > api.MaxDescriptionLength {
		return "", fmt.Errorf("%w: description must be at most %d characters", api.ErrInvalid, api.MaxDescriptionLength)
	}
	for _, r := range description {
		if unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' {
			return "", fmt.Errorf("%w: description contains control characters", api.ErrInvalid)
		}
	}
	return description, nil
}

func cleanCoverResourceID(raw string) (string, error) {
	cover := strings.TrimSpace(raw)
	if cover == "" {
		return "", nil
	}
	if utf8.RuneCountInString(cover) > api.MaxCoverResourceIDLength {
		return "", fmt.Errorf("%w: cover_resource_id must be at most %d characters", api.ErrInvalid, api.MaxCoverResourceIDLength)
	}
	if strings.ContainsAny(cover, " \t\r\n") {
		return "", fmt.Errorf("%w: cover_resource_id must be an opaque id", api.ErrInvalid)
	}
	return cover, nil
}

func nameFingerprint(name string) string {
	sum := sha256.Sum256([]byte(name))
	return hex.EncodeToString(sum[:])
}

func (m *Module) event(actor, action, kind, targetType, targetID, summary string, metadata map[string]string, at time.Time) (api.EventRecord, error) {
	id, err := m.newID()
	if err != nil {
		return api.EventRecord{}, fmt.Errorf("%w: mint event id: %v", api.ErrUnavailable, err)
	}
	return api.EventRecord{ID: id, ActorUserID: actor, Action: action, Kind: kind, TargetType: targetType,
		TargetID: targetID, Summary: summary, Metadata: metadata, At: at}, nil
}

// CreateProject creates one project head. A retried request with the same
// owner-scoped idempotency key and name returns the original project.
func (m *Module) CreateProject(ctx context.Context, principal api.Principal, request api.CreateProjectRequest) (api.CreateProjectResult, error) {
	if err := requireUser(principal); err != nil {
		return api.CreateProjectResult{}, err
	}
	name, err := cleanName(request.Name)
	if err != nil {
		return api.CreateProjectResult{}, err
	}
	description, err := cleanDescription(request.Description)
	if err != nil {
		return api.CreateProjectResult{}, err
	}
	cover, err := cleanCoverResourceID(request.CoverResourceID)
	if err != nil {
		return api.CreateProjectResult{}, err
	}
	key := strings.TrimSpace(request.IdempotencyKey)
	if key == "" || len(key) > api.MaxIdempotencyKeyLength {
		return api.CreateProjectResult{}, fmt.Errorf("%w: idempotency_key must be 1..%d characters", api.ErrInvalid, api.MaxIdempotencyKeyLength)
	}
	now := m.now().UTC()
	id, err := m.newID()
	if err != nil {
		return api.CreateProjectResult{}, fmt.Errorf("%w: mint project id: %v", api.ErrUnavailable, err)
	}
	ev, err := m.event(principal.UserID, "project.create", api.EventKindMutation, "project", id, "created project", nil, now)
	if err != nil {
		return api.CreateProjectResult{}, err
	}
	project := api.Project{ID: id, OwnerUserID: principal.UserID, Name: name, Description: description,
		CoverResourceID: cover, Status: api.StatusActive, Revision: 1, CreatedAt: now, UpdatedAt: now}
	saved, replayed, err := m.store.CreateProject(ctx, project, key, nameFingerprint(name), ev)
	if err != nil {
		return api.CreateProjectResult{}, err
	}
	return api.CreateProjectResult{Project: saved, Replayed: replayed}, nil
}

// ListProjects returns the caller's projects, newest first, with a stable
// keyset cursor. Another owner's projects are never enumerated.
func (m *Module) ListProjects(ctx context.Context, principal api.Principal, query api.ListQuery) (api.ProjectPage, error) {
	if err := requireUser(principal); err != nil {
		return api.ProjectPage{}, err
	}
	limit := query.Limit
	if limit <= 0 {
		limit = api.DefaultPageSize
	}
	if limit > api.MaxPageSize {
		limit = api.MaxPageSize
	}
	return m.store.ListProjects(ctx, principal.UserID, limit, strings.TrimSpace(query.Cursor))
}

// GetProject returns the project head with its folders and asset links. A
// foreign project is ErrNotFound and never confirmed to exist.
func (m *Module) GetProject(ctx context.Context, principal api.Principal, projectID string) (api.ProjectDetail, error) {
	if err := requireUser(principal); err != nil {
		return api.ProjectDetail{}, err
	}
	id, err := cleanID(projectID)
	if err != nil {
		return api.ProjectDetail{}, err
	}
	project, err := m.store.Project(ctx, principal.UserID, id)
	if err != nil {
		return api.ProjectDetail{}, err
	}
	folders, err := m.store.ListFolders(ctx, principal.UserID, id)
	if err != nil {
		return api.ProjectDetail{}, err
	}
	links, err := m.store.ListAssetLinks(ctx, principal.UserID, id)
	if err != nil {
		return api.ProjectDetail{}, err
	}
	canvasLinks, err := m.store.ListCanvasLinks(ctx, principal.UserID, id)
	if err != nil {
		return api.ProjectDetail{}, err
	}
	canvases, err := m.summariesByLinks(ctx, principal.UserID, canvasLinks)
	if err != nil {
		return api.ProjectDetail{}, err
	}
	return api.ProjectDetail{Project: project, Folders: folders, AssetLinks: links, Canvases: canvases}, nil
}

// summariesByLinks resolves the bound canvas ids to live summaries through the
// canvas catalog, preserving link order. Unresolved ids (soft-deleted /
// unmatched) are dropped at the read boundary and never written back to the
// link rows.
func (m *Module) summariesByLinks(ctx context.Context, ownerUserID string, links []api.CanvasLink) ([]api.CanvasSummary, error) {
	out := []api.CanvasSummary{}
	if len(links) == 0 {
		return out, nil
	}
	ids := make([]string, 0, len(links))
	for _, link := range links {
		ids = append(ids, link.CanvasID)
	}
	summaries, err := m.canvases.SummariesByIDs(ctx, ownerUserID, ids)
	if err != nil {
		return nil, fmt.Errorf("%w: canvas catalog unavailable: %v", api.ErrUnavailable, err)
	}
	byID := make(map[string]api.CanvasSummary, len(summaries))
	for _, summary := range summaries {
		byID[summary.ID] = summary
	}
	for _, link := range links {
		if summary, ok := byID[link.CanvasID]; ok {
			out = append(out, summary)
		}
	}
	return out, nil
}

// ReadProject is the narrow read edge for other domains: ownership and the
// current business revision only.
func (m *Module) ReadProject(ctx context.Context, principal api.Principal, projectID string) (api.Project, error) {
	if err := requireUser(principal); err != nil {
		return api.Project{}, err
	}
	id, err := cleanID(projectID)
	if err != nil {
		return api.Project{}, err
	}
	return m.store.Project(ctx, principal.UserID, id)
}

// RenameProject changes the name of an active project. An archived project
// refuses every content change.
func (m *Module) RenameProject(ctx context.Context, principal api.Principal, projectID, name string, expectedRevision int64) (api.Project, error) {
	if err := requireUser(principal); err != nil {
		return api.Project{}, err
	}
	id, err := cleanID(projectID)
	if err != nil {
		return api.Project{}, err
	}
	clean, err := cleanName(name)
	if err != nil {
		return api.Project{}, err
	}
	if expectedRevision < 0 {
		return api.Project{}, fmt.Errorf("%w: expected_revision must not be negative", api.ErrInvalid)
	}
	now := m.now().UTC()
	ev, err := m.event(principal.UserID, "project.rename", api.EventKindMutation, "project", id, "renamed project", map[string]string{"name": clean}, now)
	if err != nil {
		return api.Project{}, err
	}
	return m.store.RenameProject(ctx, principal.UserID, id, clean, expectedRevision, ev)
}

// ArchiveProject makes the project read-only for content and dispatch. It is
// refused while a live write claim is open; a second archive is idempotent.
func (m *Module) ArchiveProject(ctx context.Context, principal api.Principal, projectID string, expectedRevision int64) (api.Project, error) {
	if err := requireUser(principal); err != nil {
		return api.Project{}, err
	}
	id, err := cleanID(projectID)
	if err != nil {
		return api.Project{}, err
	}
	if expectedRevision < 0 {
		return api.Project{}, fmt.Errorf("%w: expected_revision must not be negative", api.ErrInvalid)
	}
	now := m.now().UTC()
	ev, err := m.event(principal.UserID, "project.archive", api.EventKindMutation, "project", id, "archived project", nil, now)
	if err != nil {
		return api.Project{}, err
	}
	return m.store.ArchiveProject(ctx, principal.UserID, id, expectedRevision, ev)
}

// DeleteProject physically deletes a project only after blocking new writes
// and proving that no in-flight write, task, pending dispatch, related content
// or canvas reference holds it. An unknown answer keeps the project.
func (m *Module) DeleteProject(ctx context.Context, principal api.Principal, projectID string) error {
	if err := requireUser(principal); err != nil {
		return err
	}
	id, err := cleanID(projectID)
	if err != nil {
		return err
	}
	now := m.now().UTC()
	claimID, err := m.newID()
	if err != nil {
		return fmt.Errorf("%w: mint delete claim: %v", api.ErrUnavailable, err)
	}
	if err := m.store.BeginDelete(ctx, principal.UserID, id, claimID, now); err != nil {
		return err
	}
	// A non-success path must hand the project back to normal use. The release
	// error is reported only when nothing more important failed.
	release := func() {
		_ = m.store.ReleaseDeleteClaim(ctx, id, claimID)
	}
	counts, err := m.store.ContentCounts(ctx, principal.UserID, id)
	if err != nil {
		release()
		return err
	}
	if counts.AssetLinks > 0 {
		release()
		return fmt.Errorf("%w: project still has %d asset links; unbind them first", api.ErrInUse, counts.AssetLinks)
	}
	if counts.CanvasLinks > 0 {
		release()
		return fmt.Errorf("%w: project still has %d canvas links; unbind them first", api.ErrInUse, counts.CanvasLinks)
	}
	if counts.PendingReleases > 0 {
		release()
		return fmt.Errorf("%w: project still has %d pending asset reference releases; retry them first", api.ErrInUse, counts.PendingReleases)
	}
	report, err := m.occupancy.Check(ctx, principal.UserID, id)
	if err != nil {
		release()
		return fmt.Errorf("%w: occupancy check failed: %v", api.ErrUndecidable, err)
	}
	occupied, undecidable := evaluateOccupancy(report)
	if len(occupied) > 0 {
		release()
		return fmt.Errorf("%w: occupied sources: %s", api.ErrInUse, strings.Join(occupied, ", "))
	}
	if len(undecidable) > 0 {
		release()
		return fmt.Errorf("%w: undecidable sources: %s", api.ErrUndecidable, strings.Join(undecidable, ", "))
	}
	if err := m.store.FinalizeDelete(ctx, principal.UserID, id, claimID, now); err != nil {
		if !errors.Is(err, api.ErrNotFound) {
			release()
		}
		return err
	}
	return nil
}

// requiredOccupancySources is the closed set every deletion must obtain a clear
// answer for. Missing is unknown, never zero.
func requiredOccupancySources() []string {
	return []string{api.SourceTask, api.SourcePendingDispatch, api.SourceRelated, api.SourceCanvas}
}

func evaluateOccupancy(report api.OccupancyReport) (occupied, undecidable []string) {
	bySource := make(map[string]api.SourceOccupancy, len(report.Sources))
	for _, source := range report.Sources {
		bySource[source.Source] = source
	}
	for _, required := range requiredOccupancySources() {
		source, ok := bySource[required]
		if !ok {
			undecidable = append(undecidable, required+"=missing")
			continue
		}
		switch source.State {
		case api.OccupancyClear:
			if source.Count > 0 {
				occupied = append(occupied, required)
			}
		case api.OccupancyOccupied:
			occupied = append(occupied, required)
		default:
			detail := source.State
			if detail == "" {
				detail = "empty"
			}
			undecidable = append(undecidable, required+"="+detail)
		}
	}
	return occupied, undecidable
}

// ListFolders returns the caller's project folder tree.
func (m *Module) ListFolders(ctx context.Context, principal api.Principal, projectID string) ([]api.Folder, error) {
	if err := requireUser(principal); err != nil {
		return nil, err
	}
	id, err := cleanID(projectID)
	if err != nil {
		return nil, err
	}
	return m.store.ListFolders(ctx, principal.UserID, id)
}

// CreateFolder adds a folder under ParentID of the same project.
func (m *Module) CreateFolder(ctx context.Context, principal api.Principal, projectID string, request api.CreateFolderRequest) (api.Folder, error) {
	if err := requireUser(principal); err != nil {
		return api.Folder{}, err
	}
	id, err := cleanID(projectID)
	if err != nil {
		return api.Folder{}, err
	}
	name, err := cleanName(request.Name)
	if err != nil {
		return api.Folder{}, err
	}
	folderID, err := m.newID()
	if err != nil {
		return api.Folder{}, fmt.Errorf("%w: mint folder id: %v", api.ErrUnavailable, err)
	}
	now := m.now().UTC()
	ev, err := m.event(principal.UserID, "folder.create", api.EventKindMutation, "project_folder", folderID, "created project folder",
		map[string]string{"parent_id": strings.TrimSpace(request.ParentID), "name": name}, now)
	if err != nil {
		return api.Folder{}, err
	}
	return m.store.CreateFolder(ctx, principal.UserID, id, folderID, strings.TrimSpace(request.ParentID), name, ev)
}

// RenameFolder renames a folder in the same project.
func (m *Module) RenameFolder(ctx context.Context, principal api.Principal, projectID, folderID, name string) (api.Folder, error) {
	if err := requireUser(principal); err != nil {
		return api.Folder{}, err
	}
	id, err := cleanID(projectID)
	if err != nil {
		return api.Folder{}, err
	}
	fid, err := cleanID(folderID)
	if err != nil {
		return api.Folder{}, err
	}
	clean, err := cleanName(name)
	if err != nil {
		return api.Folder{}, err
	}
	now := m.now().UTC()
	ev, err := m.event(principal.UserID, "folder.rename", api.EventKindMutation, "project_folder", fid, "renamed project folder", map[string]string{"name": clean}, now)
	if err != nil {
		return api.Folder{}, err
	}
	return m.store.RenameFolder(ctx, principal.UserID, id, fid, clean, ev)
}

// MoveFolder re-parents a folder inside the same project. A cross-project
// parent or a descendant parent is refused.
func (m *Module) MoveFolder(ctx context.Context, principal api.Principal, projectID, folderID, newParentID string) (api.Folder, error) {
	if err := requireUser(principal); err != nil {
		return api.Folder{}, err
	}
	id, err := cleanID(projectID)
	if err != nil {
		return api.Folder{}, err
	}
	fid, err := cleanID(folderID)
	if err != nil {
		return api.Folder{}, err
	}
	now := m.now().UTC()
	ev, err := m.event(principal.UserID, "folder.move", api.EventKindMutation, "project_folder", fid, "moved project folder",
		map[string]string{"parent_id": strings.TrimSpace(newParentID)}, now)
	if err != nil {
		return api.Folder{}, err
	}
	return m.store.MoveFolder(ctx, principal.UserID, id, fid, strings.TrimSpace(newParentID), ev)
}

// DeleteFolder removes an empty folder (no child folder and no asset link).
func (m *Module) DeleteFolder(ctx context.Context, principal api.Principal, projectID, folderID string) error {
	if err := requireUser(principal); err != nil {
		return err
	}
	id, err := cleanID(projectID)
	if err != nil {
		return err
	}
	fid, err := cleanID(folderID)
	if err != nil {
		return err
	}
	now := m.now().UTC()
	ev, err := m.event(principal.UserID, "folder.delete", api.EventKindMutation, "project_folder", fid, "deleted project folder", nil, now)
	if err != nil {
		return err
	}
	return m.store.DeleteFolder(ctx, principal.UserID, id, fid, ev)
}

// ListAssetLinks returns the project's asset-version links.
func (m *Module) ListAssetLinks(ctx context.Context, principal api.Principal, projectID string) ([]api.AssetLink, error) {
	if err := requireUser(principal); err != nil {
		return nil, err
	}
	id, err := cleanID(projectID)
	if err != nil {
		return nil, err
	}
	return m.store.ListAssetLinks(ctx, principal.UserID, id)
}

// LinkAsset pins one concrete asset version owned by the caller and links it to
// the project. The assets catalog Pin port validates ownership and version;
// the assets-owned reference ledger must accept the durable reference before
// the link exists. A wrong version, a foreign asset or a refused reference is
// rejected without creating a link.
func (m *Module) LinkAsset(ctx context.Context, principal api.Principal, projectID string, request api.LinkAssetRequest) (api.AssetLink, error) {
	if err := requireUser(principal); err != nil {
		return api.AssetLink{}, err
	}
	id, err := cleanID(projectID)
	if err != nil {
		return api.AssetLink{}, err
	}
	assetID := strings.TrimSpace(request.AssetID)
	if assetID == "" || request.Version <= 0 {
		return api.AssetLink{}, fmt.Errorf("%w: asset_id and a positive version are required", api.ErrInvalid)
	}
	folderID := strings.TrimSpace(request.FolderID)
	// Fail fast on a foreign/archived project; the store re-checks inside its
	// write transaction.
	project, err := m.store.Project(ctx, principal.UserID, id)
	if err != nil {
		return api.AssetLink{}, err
	}
	if project.Status != api.StatusActive {
		return api.AssetLink{}, api.ErrArchived
	}
	pinned, err := m.assets.Pin(ctx, principal.UserID, assetID, request.Version)
	if err != nil {
		return api.AssetLink{}, fmt.Errorf("%w: asset version is unavailable: %v", api.ErrInvalid, err)
	}
	if strings.TrimSpace(pinned.ID) == "" || strings.TrimSpace(pinned.ResourceID) == "" {
		return api.AssetLink{}, fmt.Errorf("%w: assets returned an incomplete version pin", api.ErrUnavailable)
	}
	linkID, err := m.newID()
	if err != nil {
		return api.AssetLink{}, fmt.Errorf("%w: mint asset link id: %v", api.ErrUnavailable, err)
	}
	now := m.now().UTC()
	ref := api.AssetReference{RefID: linkID, OwnerUserID: principal.UserID, ResourceID: pinned.ResourceID,
		Kind: api.AssetReferenceKindProject, AssetID: pinned.AssetID, VersionID: pinned.ID}
	if err := m.references.Acquire(ctx, ref); err != nil {
		return api.AssetLink{}, fmt.Errorf("%w: asset reference was refused: %v", api.ErrUnavailable, err)
	}
	link := api.AssetLink{ID: linkID, ProjectID: id, OwnerUserID: principal.UserID, FolderID: folderID,
		AssetID: pinned.AssetID, AssetVersionID: pinned.ID, Version: pinned.Version, ResourceID: pinned.ResourceID,
		CreatedAt: now, UpdatedAt: now}
	ev, err := m.event(principal.UserID, "asset.link", api.EventKindMutation, "project_asset_link", linkID, "linked asset version to project",
		map[string]string{"asset_id": pinned.AssetID, "asset_version_id": pinned.ID, "resource_id": pinned.ResourceID}, now)
	if err != nil {
		_ = m.references.Release(ctx, ref)
		return api.AssetLink{}, err
	}
	if err := m.store.InsertAssetLink(ctx, link, ev); err != nil {
		// The link was never committed; give the reference back. A failed
		// release only leaves a conservative block in the assets ledger.
		_ = m.references.Release(ctx, ref)
		return api.AssetLink{}, err
	}
	return link, nil
}

// MoveAssetLink moves a link to another folder of the same project. A folder
// belonging to another project is not visible here and is refused.
func (m *Module) MoveAssetLink(ctx context.Context, principal api.Principal, projectID, linkID, folderID string) (api.AssetLink, error) {
	if err := requireUser(principal); err != nil {
		return api.AssetLink{}, err
	}
	id, err := cleanID(projectID)
	if err != nil {
		return api.AssetLink{}, err
	}
	lid, err := cleanID(linkID)
	if err != nil {
		return api.AssetLink{}, err
	}
	now := m.now().UTC()
	ev, err := m.event(principal.UserID, "asset.move", api.EventKindMutation, "project_asset_link", lid, "moved project asset link",
		map[string]string{"folder_id": strings.TrimSpace(folderID)}, now)
	if err != nil {
		return api.AssetLink{}, err
	}
	return m.store.MoveAssetLink(ctx, principal.UserID, id, lid, strings.TrimSpace(folderID), ev)
}

// UnlinkAsset removes the project's binding to an asset version. It releases
// only this binding's reference id; it never deletes the asset/resource and
// never touches another link that points at the same resource. The release is
// written to a durable outbox in the same transaction as the unbind, then
// confirmed with the assets-owned ledger; a failed confirmation stays pending
// and is retried, keeping the assets deletion blocked rather than risking a
// dangling reference.
func (m *Module) UnlinkAsset(ctx context.Context, principal api.Principal, projectID, linkID string) (api.AssetLink, error) {
	if err := requireUser(principal); err != nil {
		return api.AssetLink{}, err
	}
	id, err := cleanID(projectID)
	if err != nil {
		return api.AssetLink{}, err
	}
	lid, err := cleanID(linkID)
	if err != nil {
		return api.AssetLink{}, err
	}
	now := m.now().UTC()
	ev, err := m.event(principal.UserID, "asset.unlink", api.EventKindMutation, "project_asset_link", lid, "unlinked asset version from project",
		map[string]string{"folder_id": ""}, now)
	if err != nil {
		return api.AssetLink{}, err
	}
	link, release, err := m.store.DeleteAssetLink(ctx, principal.UserID, id, lid, ev)
	if err != nil {
		return api.AssetLink{}, err
	}
	m.confirmRelease(ctx, release, now)
	return link, nil
}

// confirmRelease calls the assets-owned ledger and records confirmation. A
// failure leaves the durable outbox row pending for RetryPendingReleases.
func (m *Module) confirmRelease(ctx context.Context, release api.ReleaseRecord, now time.Time) bool {
	ref := api.AssetReference{RefID: release.RefID, OwnerUserID: release.OwnerUserID, ResourceID: release.ResourceID,
		Kind: api.AssetReferenceKindProject, AssetID: release.AssetID, VersionID: release.VersionID}
	if err := m.references.Release(ctx, ref); err != nil {
		return false
	}
	if err := m.store.MarkReferenceReleased(ctx, release.ID, now); err != nil {
		return false
	}
	return true
}

// RetryPendingReleases retries pending reference release rows of one project.
// It returns how many were confirmed; a failed call keeps the remaining rows
// pending and the project cannot be deleted until they are confirmed.
func (m *Module) RetryPendingReleases(ctx context.Context, principal api.Principal, projectID string) (int, error) {
	if err := requireUser(principal); err != nil {
		return 0, err
	}
	id, err := cleanID(projectID)
	if err != nil {
		return 0, err
	}
	if _, err := m.store.Project(ctx, principal.UserID, id); err != nil {
		return 0, err
	}
	pending, err := m.store.PendingReleases(ctx, id, 100)
	if err != nil {
		return 0, err
	}
	now := m.now().UTC()
	released := 0
	var firstErr error
	for _, release := range pending {
		if release.OwnerUserID != principal.UserID {
			continue
		}
		if m.confirmRelease(ctx, release, now) {
			released++
		} else if firstErr == nil {
			firstErr = fmt.Errorf("%w: asset reference release was not confirmed", api.ErrUnavailable)
		}
	}
	return released, firstErr
}

// ListCanvasLinks returns the caller's bound canvas summaries, in link order.
func (m *Module) ListCanvasLinks(ctx context.Context, principal api.Principal, projectID string) ([]api.CanvasSummary, error) {
	if err := requireUser(principal); err != nil {
		return nil, err
	}
	id, err := cleanID(projectID)
	if err != nil {
		return nil, err
	}
	links, err := m.store.ListCanvasLinks(ctx, principal.UserID, id)
	if err != nil {
		return nil, err
	}
	return m.summariesByLinks(ctx, principal.UserID, links)
}

// LinkCanvas binds one caller-owned canvas to the project. The project must be
// active; the catalog validates canvas ownership and existence, so a missing or
// foreign canvas is refused as ErrNotFound. A canvas already bound to another
// project conflicts.
func (m *Module) LinkCanvas(ctx context.Context, principal api.Principal, projectID string, request api.LinkCanvasRequest) (api.CanvasLink, error) {
	if err := requireUser(principal); err != nil {
		return api.CanvasLink{}, err
	}
	id, err := cleanID(projectID)
	if err != nil {
		return api.CanvasLink{}, err
	}
	canvasID := strings.TrimSpace(request.CanvasID)
	if canvasID == "" || utf8.RuneCountInString(canvasID) > api.MaxCanvasIDLength {
		return api.CanvasLink{}, fmt.Errorf("%w: canvas_id is required and must be at most %d characters", api.ErrInvalid, api.MaxCanvasIDLength)
	}
	project, err := m.store.Project(ctx, principal.UserID, id)
	if err != nil {
		return api.CanvasLink{}, err
	}
	if project.Status != api.StatusActive {
		return api.CanvasLink{}, api.ErrArchived
	}
	summaries, err := m.canvases.SummariesByIDs(ctx, principal.UserID, []string{canvasID})
	if err != nil {
		return api.CanvasLink{}, fmt.Errorf("%w: canvas catalog unavailable: %v", api.ErrUnavailable, err)
	}
	found := false
	for _, summary := range summaries {
		if summary.ID == canvasID {
			found = true
			break
		}
	}
	if !found {
		return api.CanvasLink{}, api.ErrNotFound
	}
	linkID, err := m.newID()
	if err != nil {
		return api.CanvasLink{}, fmt.Errorf("%w: mint canvas link id: %v", api.ErrUnavailable, err)
	}
	now := m.now().UTC()
	link := api.CanvasLink{ID: linkID, ProjectID: id, OwnerUserID: principal.UserID, CanvasID: canvasID,
		CreatedAt: now, UpdatedAt: now}
	ev, err := m.event(principal.UserID, "canvas.link", api.EventKindMutation, "project_canvas_link", linkID,
		"linked canvas to project", map[string]string{"canvas_id": canvasID}, now)
	if err != nil {
		return api.CanvasLink{}, err
	}
	if err := m.store.InsertCanvasLink(ctx, link, ev); err != nil {
		return api.CanvasLink{}, err
	}
	return link, nil
}

// UnlinkCanvas removes the binding between the project and one canvas. A missing
// binding or a foreign project is ErrNotFound.
func (m *Module) UnlinkCanvas(ctx context.Context, principal api.Principal, projectID, canvasID string) (api.CanvasLink, error) {
	if err := requireUser(principal); err != nil {
		return api.CanvasLink{}, err
	}
	id, err := cleanID(projectID)
	if err != nil {
		return api.CanvasLink{}, err
	}
	cid, err := cleanID(canvasID)
	if err != nil {
		return api.CanvasLink{}, err
	}
	now := m.now().UTC()
	ev, err := m.event(principal.UserID, "canvas.unlink", api.EventKindMutation, "project_canvas_link", cid,
		"unlinked canvas from project", map[string]string{"canvas_id": cid}, now)
	if err != nil {
		return api.CanvasLink{}, err
	}
	return m.store.DeleteCanvasLink(ctx, principal.UserID, id, cid, ev)
}

// History returns the project's append-only history, oldest first within the
// latest limit rows.
func (m *Module) History(ctx context.Context, principal api.Principal, projectID string, limit int) ([]api.HistoryEntry, error) {
	if err := requireUser(principal); err != nil {
		return nil, err
	}
	id, err := cleanID(projectID)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > api.MaxHistoryEntries {
		limit = api.MaxHistoryEntries
	}
	return m.store.ListHistory(ctx, principal.UserID, id, limit)
}

// AdminSummary is the controlled administrative summary. Access is decided by
// the identity-backed AccessGate; the read is recorded through the audit sink
// before any counts are returned.
func (m *Module) AdminSummary(ctx context.Context, principal api.Principal) (api.AdminSummary, error) {
	if err := requireUser(principal); err != nil {
		return api.AdminSummary{}, err
	}
	if err := m.access.AllowAdmin(ctx, principal); err != nil {
		return api.AdminSummary{}, fmt.Errorf("%w: %v", api.ErrDenied, err)
	}
	summary, err := m.store.AdminSummary(ctx)
	if err != nil {
		return api.AdminSummary{}, err
	}
	if err := m.audit.Record(ctx, principal.UserID, "project.admin.summary", "project_admin_summary", "",
		"read project administrative summary", nil); err != nil {
		return api.AdminSummary{}, fmt.Errorf("%w: audit record failed: %v", api.ErrUnavailable, err)
	}
	return summary, nil
}

// BeginWrite admits one cross-domain content write or dispatch against an
// active project. ExpectedRevision > 0 requires the current revision. Success
// advances the business revision and opens a claim; Archive and BeginDelete
// refuse while the claim is open.
func (m *Module) BeginWrite(ctx context.Context, principal api.Principal, intent api.WriteIntent) (api.WriteLease, error) {
	if err := requireUser(principal); err != nil {
		return api.WriteLease{}, err
	}
	projectID, err := cleanID(intent.ProjectID)
	if err != nil {
		return api.WriteLease{}, err
	}
	if intent.Kind != api.WriteKindContent && intent.Kind != api.WriteKindDispatch {
		return api.WriteLease{}, fmt.Errorf("%w: kind must be content or dispatch", api.ErrInvalid)
	}
	if intent.ExpectedRevision < 0 {
		return api.WriteLease{}, fmt.Errorf("%w: expected_revision must not be negative", api.ErrInvalid)
	}
	claimID, err := m.newID()
	if err != nil {
		return api.WriteLease{}, fmt.Errorf("%w: mint write claim: %v", api.ErrUnavailable, err)
	}
	return m.store.BeginWrite(ctx, principal.UserID, projectID, intent.ExpectedRevision, intent.Kind,
		strings.TrimSpace(intent.TargetID), claimID, m.now().UTC(), api.WriteLeaseTTL)
}

// CommitWrite closes an admitted write after the caller durably committed its
// own content. It is refused after archive, after expiry or after abort.
func (m *Module) CommitWrite(ctx context.Context, principal api.Principal, claimID string) (api.WriteReceipt, error) {
	if err := requireUser(principal); err != nil {
		return api.WriteReceipt{}, err
	}
	id, err := cleanID(claimID)
	if err != nil {
		return api.WriteReceipt{}, err
	}
	now := m.now().UTC()
	ev, err := m.event(principal.UserID, "project.write.commit", api.EventKindMutation, "project_write_claim", id, "committed project write", nil, now)
	if err != nil {
		return api.WriteReceipt{}, err
	}
	return m.store.CommitWrite(ctx, principal.UserID, id, ev)
}

// AbortWrite releases an open claim when the caller's content write did not
// commit. It never changes project content; an already closed claim is a no-op.
func (m *Module) AbortWrite(ctx context.Context, principal api.Principal, claimID string) error {
	if err := requireUser(principal); err != nil {
		return err
	}
	id, err := cleanID(claimID)
	if err != nil {
		return err
	}
	ev, err := m.event(principal.UserID, "project.write.abort", api.EventKindHistory, "project_write_claim", id, "aborted project write", nil, m.now().UTC())
	if err != nil {
		return err
	}
	// Abort uses the history kind on purpose: it is a cleanup record and must
	// not advance the business revision.
	return m.store.AbortWrite(ctx, principal.UserID, id, ev)
}

// AppendHistory appends a task completion/billing history note. It works after
// archive and only appends a history row: content, status and revision stay
// untouched.
func (m *Module) AppendHistory(ctx context.Context, principal api.Principal, projectID string, note api.HistoryNote) (api.HistoryEntry, error) {
	if err := requireUser(principal); err != nil {
		return api.HistoryEntry{}, err
	}
	id, err := cleanID(projectID)
	if err != nil {
		return api.HistoryEntry{}, err
	}
	action := strings.TrimSpace(note.Action)
	if action == "" || utf8.RuneCountInString(action) > 120 {
		return api.HistoryEntry{}, fmt.Errorf("%w: history action must be 1..120 characters", api.ErrInvalid)
	}
	summary := strings.TrimSpace(note.Summary)
	if utf8.RuneCountInString(summary) > 2000 {
		return api.HistoryEntry{}, fmt.Errorf("%w: history summary is too long", api.ErrInvalid)
	}
	if len(note.Metadata) > 50 {
		return api.HistoryEntry{}, fmt.Errorf("%w: history metadata has too many entries", api.ErrInvalid)
	}
	now := m.now().UTC()
	ev, err := m.event(principal.UserID, action, api.EventKindHistory, "project_history", strings.TrimSpace(note.TargetID), summary, note.Metadata, now)
	if err != nil {
		return api.HistoryEntry{}, err
	}
	return m.store.AppendHistory(ctx, principal.UserID, id, ev)
}

var (
	_ api.Service      = (*Module)(nil)
	_ api.WriteGate    = (*Module)(nil)
	_ api.ProjectFacts = (*Module)(nil)
)
