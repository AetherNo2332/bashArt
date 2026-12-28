package api

import (
	"context"
	"time"

	assetsapi "bashart/backend/capability/assets/api"
	canvasapi "bashart/backend/modules/canvas/api"
)

// Store is the project-owned persistence port. Every transaction, conditional
// update and optimistic revision check lives behind this port; the SQL
// implementation is modules/project/store and only touches project tables.
type Store interface {
	CreateProject(ctx context.Context, project Project, createKey, fingerprint string, event EventRecord) (Project, bool, error)
	Project(ctx context.Context, ownerUserID, projectID string) (Project, error)
	ListProjects(ctx context.Context, ownerUserID string, limit int, cursor string) (ProjectPage, error)
	RenameProject(ctx context.Context, ownerUserID, projectID, name string, expectedRevision int64, event EventRecord) (Project, error)
	ArchiveProject(ctx context.Context, ownerUserID, projectID string, expectedRevision int64, event EventRecord) (Project, error)

	// Deletion barrier: BeginDelete claims the project and blocks new writes
	// and archives; ReleaseDeleteClaim gives the claim back when occupancy is
	// occupied or undecidable; FinalizeDelete physically removes the project
	// only when its claim still matches and no association is held.
	BeginDelete(ctx context.Context, ownerUserID, projectID, claimID string, now time.Time) error
	ReleaseDeleteClaim(ctx context.Context, projectID, claimID string) error
	FinalizeDelete(ctx context.Context, ownerUserID, projectID, claimID string, now time.Time) error
	ContentCounts(ctx context.Context, ownerUserID, projectID string) (ContentCounts, error)

	// Write gate over the project's own state.
	BeginWrite(ctx context.Context, ownerUserID, projectID string, expectedRevision int64, kind, targetID, claimID string, now time.Time, ttl time.Duration) (WriteLease, error)
	CommitWrite(ctx context.Context, ownerUserID, claimID string, event EventRecord) (WriteReceipt, error)
	AbortWrite(ctx context.Context, ownerUserID, claimID string, event EventRecord) error

	ListFolders(ctx context.Context, ownerUserID, projectID string) ([]Folder, error)
	CreateFolder(ctx context.Context, ownerUserID, projectID, folderID, parentID, name string, event EventRecord) (Folder, error)
	RenameFolder(ctx context.Context, ownerUserID, projectID, folderID, name string, event EventRecord) (Folder, error)
	MoveFolder(ctx context.Context, ownerUserID, projectID, folderID, newParentID string, event EventRecord) (Folder, error)
	DeleteFolder(ctx context.Context, ownerUserID, projectID, folderID string, event EventRecord) error

	ListAssetLinks(ctx context.Context, ownerUserID, projectID string) ([]AssetLink, error)
	InsertAssetLink(ctx context.Context, link AssetLink, event EventRecord) error
	MoveAssetLink(ctx context.Context, ownerUserID, projectID, linkID, folderID string, event EventRecord) (AssetLink, error)
	DeleteAssetLink(ctx context.Context, ownerUserID, projectID, linkID string, event EventRecord) (AssetLink, ReleaseRecord, error)

	ListCanvasLinks(ctx context.Context, ownerUserID, projectID string) ([]CanvasLink, error)
	InsertCanvasLink(ctx context.Context, link CanvasLink, event EventRecord) error
	DeleteCanvasLink(ctx context.Context, ownerUserID, projectID, canvasID string, event EventRecord) (CanvasLink, error)

	ListHistory(ctx context.Context, ownerUserID, projectID string, limit int) ([]HistoryEntry, error)
	AppendHistory(ctx context.Context, ownerUserID, projectID string, event EventRecord) (HistoryEntry, error)

	AdminSummary(ctx context.Context) (AdminSummary, error)

	PendingReleases(ctx context.Context, projectID string, limit int) ([]ReleaseRecord, error)
	MarkReferenceReleased(ctx context.Context, releaseID string, at time.Time) error
}

// ContentCounts is the project's own association picture used before deletion.
// Asset links, canvas links and a pending reference release keep the project
// alive; empty folders are removed with the project.
type ContentCounts struct {
	Folders         int `json:"folders"`
	AssetLinks      int `json:"asset_links"`
	CanvasLinks     int `json:"canvas_links"`
	PendingReleases int `json:"pending_releases"`
	HistoryEntries  int `json:"history_entries"`
}

// AssetCatalog is the assets-owned version pin port. Assets verifies ownership
// and that the concrete version exists; project never reads assets tables.
// The port returns the owner's full AssetVersion shape (X13 ④ read-side
// subset: no project-local projection; field narrowing stays at the HTTP /
// frontend boundary).
type AssetCatalog interface {
	Pin(ctx context.Context, ownerUserID, assetID string, version int32) (assetsapi.AssetVersion, error)
}

// AssetReferences is the assets-owned durable reference ledger requested from
// A04. Acquire must atomically refuse a missing, foreign or already deleted
// resource; Release removes only RefID (never the resource and never another
// reference). The production implementation belongs to capability/assets;
// project only declares the port and holds no reference count of its own.
type AssetReferences interface {
	Acquire(ctx context.Context, ref AssetReference) error
	Release(ctx context.Context, ref AssetReference) error
}

// CanvasCatalog is the narrow canvas read port: resolve a set of caller-owned
// canvas ids to their summaries. Missing, foreign or soft-deleted ids are simply
// absent from the returned set; project never reads the canvas tables and never
// projects a second summary copy.
type CanvasCatalog interface {
	SummariesByIDs(ctx context.Context, ownerUserID string, canvasIDs []string) ([]canvasapi.CanvasSummary, error)
}

// Occupancy is the narrow proof port for deletion. The assembly aggregates the
// owning domains' answers: task in-flight tasks, pending dispatch intents,
// related content owned by other domains, and canvas references. Every required
// source (task, pending_dispatch, related, canvas) must be present and clear;
// anything else is undecidable. The project supplies its trusted ownerUserID from
// the authenticated delete principal so the assembly can query each owning
// domain without reading another domain's table. There is no empty
// implementation: when a source cannot answer it reports unknown (or the
// assembly returns an error) and the project is kept.
type Occupancy interface {
	Check(ctx context.Context, ownerUserID, projectID string) (OccupancyReport, error)
}

// AccessGate is the administrator decision seam. Assembly adapts identity's
// TargetAuthorizer; project never grows its own admin gate.
type AccessGate interface {
	AllowAdmin(ctx context.Context, principal Principal) error
}

// AuditSink is the administrative audit projection used by the controlled
// summary surface. Assembly adapts capability/audit. Domain mutations are
// recorded in project_events inside their own transaction.
type AuditSink interface {
	Record(ctx context.Context, actor, action, targetType, targetID, summary string, metadata map[string]string) error
}

// Deps is the complete dependency statement of modules/project. Every external
// capability is a narrow port; nothing here is implemented by the project
// domain except its own Store.
type Deps struct {
	Store      Store
	Assets     AssetCatalog
	References AssetReferences
	Canvases   CanvasCatalog
	Occupancy  Occupancy
	Access     AccessGate
	Audit      AuditSink
	Now        func() time.Time
	NewID      func() (string, error)
}
