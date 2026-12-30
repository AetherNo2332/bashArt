// Package api is the only public contract of modules/project: the project head
// and its archive state, the project asset catalog organization (folders and
// pinned asset-version links), the append-only project history and the
// project-owned write gate other business domains use when they bind to a
// project. Project owns no drama work, shot, unit or candidate row.
package api

import (
	"context"
	"time"

	"bashart/backend/foundation/identity"
	canvasapi "bashart/backend/modules/canvas/api"
)

// Project statuses. Only active and archived are externally observable; the
// deletion barrier is a separate claim row that never changes the status.
const (
	StatusActive   = "active"
	StatusArchived = "archived"
)

// Write gate vocabulary. A claim is not a task lease: it only records that a
// project content write or dispatch is in flight so archive/delete cannot race
// an admitted write.
const (
	WriteKindContent  = "content"
	WriteKindDispatch = "dispatch"

	ClaimStateOpen      = "open"
	ClaimStateCommitted = "committed"
	ClaimStateAborted   = "aborted"
	ClaimStateExpired   = "expired"
)

// Occupancy vocabulary. Every required source must answer clear before a
// project can be physically deleted; unknown or missing is never clear.
const (
	OccupancyClear    = "clear"
	OccupancyOccupied = "occupied"
	OccupancyUnknown  = "unknown"

	SourceTask            = "task"
	SourcePendingDispatch = "pending_dispatch"
	SourceRelated         = "related"
	SourceCanvas          = "canvas"
)

// AssetReferenceKindProject is the Kind attached to every reference acquired
// by a project asset-version link.
const AssetReferenceKindProject = "project_asset"

// Limits and defaults.
const (
	MinPageSize              = 1
	DefaultPageSize          = 20
	MaxPageSize              = 100
	MaxNameLength            = 120
	MaxDescriptionLength     = 2000
	MaxCoverResourceIDLength = 100
	MaxCanvasIDLength        = 100
	MaxIdempotencyKeyLength  = 200
	MaxHistoryEntries        = 100
	// WriteLeaseTTL bounds one admitted cross-domain content write. A claim is
	// cleared by CommitWrite, AbortWrite, or expiry; expired claims never
	// authorize a commit.
	WriteLeaseTTL = 10 * time.Minute
)

// Principal is the resolved identity subject at the domain boundary. Its shape
// is declared once in foundation/identity; project never mints or widens it.
type Principal = identity.Principal

// Project is the project head. Description is free plain text;
// CoverResourceID references an assets capability resource by opaque id (no
// external URL is stored). Drama-specific head facts stay out of this generic
// subset.
type Project struct {
	ID              string    `json:"id"`
	OwnerUserID     string    `json:"owner_user_id"`
	Name            string    `json:"name"`
	Description     string    `json:"description,omitempty"`
	CoverResourceID string    `json:"cover_resource_id,omitempty"`
	Status          string    `json:"status"`
	Revision        int64     `json:"revision"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
	ArchivedAt      time.Time `json:"archived_at,omitempty"`
}

// Folder is one node of the project's own asset organization tree.
type Folder struct {
	ID          string    `json:"id"`
	ProjectID   string    `json:"project_id"`
	OwnerUserID string    `json:"owner_user_id"`
	ParentID    string    `json:"parent_id,omitempty"`
	Name        string    `json:"name"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// AssetLink pins one asset version to a project folder. AssetID,
// AssetVersionID, Version and ResourceID are the assets capability's identities
// returned by Pin; project never reads the assets tables.
type AssetLink struct {
	ID             string    `json:"id"`
	ProjectID      string    `json:"project_id"`
	OwnerUserID    string    `json:"owner_user_id"`
	FolderID       string    `json:"folder_id,omitempty"`
	AssetID        string    `json:"asset_id"`
	AssetVersionID string    `json:"asset_version_id"`
	Version        int32     `json:"version"`
	ResourceID     string    `json:"resource_id"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// CanvasSummary reuses the canvas capability's full read-side summary shape
// (X13 ④ read-side subset: no project-local projection; narrowing stays at the
// HTTP / frontend boundary). Contract edge project → canvas/api; canvas/api
// never imports project.
type CanvasSummary = canvasapi.CanvasSummary

// CanvasLink is one project-to-canvas binding row owned by the project domain.
// The link stores only the opaque canvas id; the summary facts are read live
// through the CanvasCatalog port.
type CanvasLink struct {
	ID          string    `json:"id"`
	ProjectID   string    `json:"project_id"`
	OwnerUserID string    `json:"owner_user_id"`
	CanvasID    string    `json:"canvas_id"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// LinkCanvasRequest binds one caller-owned canvas to the project.
type LinkCanvasRequest struct {
	CanvasID string `json:"canvas_id"`
}

// HistoryEntry is one append-only project event.
type HistoryEntry struct {
	ID          string            `json:"id"`
	ProjectID   string            `json:"project_id"`
	Revision    int64             `json:"revision"`
	ActorUserID string            `json:"actor_user_id"`
	Action      string            `json:"action"`
	TargetType  string            `json:"target_type,omitempty"`
	TargetID    string            `json:"target_id,omitempty"`
	Summary     string            `json:"summary,omitempty"`
	Metadata    map[string]string `json:"metadata,omitempty"`
	CreatedAt   time.Time         `json:"created_at"`
}

// CreateProjectRequest creates a project head. IdempotencyKey is required: the
// same owner and key with the same name replays the original project, while a
// different name is a conflict. Description and CoverResourceID are optional
// generic head facts; the cover references an assets resource id.
type CreateProjectRequest struct {
	Name            string `json:"name"`
	Description     string `json:"description,omitempty"`
	CoverResourceID string `json:"cover_resource_id,omitempty"`
	IdempotencyKey  string `json:"idempotency_key"`
}

// CreateProjectResult reports the created or replayed project.
type CreateProjectResult struct {
	Project  Project `json:"project"`
	Replayed bool    `json:"replayed"`
}

// ListQuery is the keyset page request. Cursor is opaque to callers.
type ListQuery struct {
	Limit  int    `json:"limit,omitempty"`
	Cursor string `json:"cursor,omitempty"`
}

// ProjectPage is one keyset page. NextCursor is empty when exhausted.
type ProjectPage struct {
	Items      []Project `json:"items"`
	NextCursor string    `json:"next_cursor,omitempty"`
}

// ProjectDetail is the project head with its own folders, asset links and the
// canvases bound to it. Canvases are live summaries resolved through the
// canvas catalog; unresolved (soft-deleted / unmatched) ids are dropped at the
// read boundary.
type ProjectDetail struct {
	Project    Project         `json:"project"`
	Folders    []Folder        `json:"folders"`
	AssetLinks []AssetLink     `json:"asset_links"`
	Canvases   []CanvasSummary `json:"canvases"`
}

// CreateFolderRequest creates a folder under ParentID (empty = root).
type CreateFolderRequest struct {
	ParentID string `json:"parent_id,omitempty"`
	Name     string `json:"name"`
}

// LinkAssetRequest pins an existing asset version owned by the caller into the
// project (optionally inside FolderID).
type LinkAssetRequest struct {
	FolderID string `json:"folder_id,omitempty"`
	AssetID  string `json:"asset_id"`
	Version  int32  `json:"version"`
}

// HistoryNote is a task-owned completion note appended through AppendHistory.
// It is allowed after archive and only appends a history row: it never changes
// project content, status or revision.
type HistoryNote struct {
	Action   string            `json:"action"`
	TargetID string            `json:"target_id,omitempty"`
	Summary  string            `json:"summary,omitempty"`
	Metadata map[string]string `json:"metadata,omitempty"`
}

// WriteIntent asks the project write gate to admit one cross-domain content
// write or dispatch. ExpectedRevision > 0 requires the current project revision
// to match; 0 accepts the current revision for a write whose caller holds no
// prior read snapshot.
type WriteIntent struct {
	ProjectID        string `json:"project_id"`
	Kind             string `json:"kind"`
	TargetID         string `json:"target_id,omitempty"`
	ExpectedRevision int64  `json:"expected_revision,omitempty"`
}

// WriteLease is the admitted write state. The caller writes and persists its
// own content first and calls CommitWrite only afterwards; the lease is bound
// to the revision produced by BeginWrite and expires at ExpiresAt. A failed
// CommitWrite (expired, aborted or archived) means the gate did not accept the
// write: the caller must compensate or roll back its own content. The gate
// never rolls back another domain's rows and never accepts a commit after
// archive.
type WriteLease struct {
	ID          string    `json:"id"`
	ProjectID   string    `json:"project_id"`
	OwnerUserID string    `json:"owner_user_id"`
	Kind        string    `json:"kind"`
	TargetID    string    `json:"target_id,omitempty"`
	Revision    int64     `json:"revision"`
	ExpiresAt   time.Time `json:"expires_at"`
}

// WriteReceipt is the committed write result: the new project revision.
type WriteReceipt struct {
	ClaimID     string    `json:"claim_id"`
	ProjectID   string    `json:"project_id"`
	OwnerUserID string    `json:"owner_user_id"`
	Revision    int64     `json:"revision"`
	CommittedAt time.Time `json:"committed_at"`
}

// AssetReference is one durable reference owned by the assets ledger. RefID is
// the project asset-link id, so releasing one link never touches another link
// that happens to point at the same resource.
type AssetReference struct {
	RefID       string `json:"ref_id"`
	OwnerUserID string `json:"owner_user_id"`
	ResourceID  string `json:"resource_id"`
	Kind        string `json:"kind"`
	AssetID     string `json:"asset_id"`
	VersionID   string `json:"version_id"`
}

// SourceOccupancy is one occupancy source's answer.
type SourceOccupancy struct {
	Source string `json:"source"`
	State  string `json:"state"`
	Count  int    `json:"count"`
	Detail string `json:"detail,omitempty"`
}

// OccupancyReport is the complete occupancy evidence for one project. A source
// missing from Sources is unknown, never clear.
type OccupancyReport struct {
	Sources []SourceOccupancy `json:"sources"`
}

// AdminSummary is the controlled administrative summary: counts derived only
// from project-owned tables. It has no canvas or drama linkage field.
type AdminSummary struct {
	Projects                 int64 `json:"projects"`
	ActiveProjects           int64 `json:"active_projects"`
	ArchivedProjects         int64 `json:"archived_projects"`
	Folders                  int64 `json:"folders"`
	AssetLinks               int64 `json:"asset_links"`
	HistoryEntries           int64 `json:"history_entries"`
	PendingReferenceReleases int64 `json:"pending_reference_releases"`
}

// EventRecord is the internal event payload the module builds for its store.
// The store owns assigning it to the project/revision inside the transaction.
// seam: project/store / store 构造的内部事件负载，不出 wire
type EventRecord struct {
	ID          string
	ActorUserID string
	Action      string
	Kind        string
	TargetType  string
	TargetID    string
	Summary     string
	Metadata    map[string]string
	At          time.Time
}

// Event kinds.
const (
	EventKindMutation = "mutation"
	EventKindHistory  = "history"
)

// ReleaseRecord is one durable asset-reference release row.
// seam: project/store / 持久化资产引用释放行，不出 wire
type ReleaseRecord struct {
	ID          string
	ProjectID   string
	OwnerUserID string
	RefID       string
	ResourceID  string
	AssetID     string
	VersionID   string
}

// Service is the project management contract consumed by the HTTP surface and
// the contract tests.
type Service interface {
	CreateProject(ctx context.Context, principal Principal, request CreateProjectRequest) (CreateProjectResult, error)
	ListProjects(ctx context.Context, principal Principal, query ListQuery) (ProjectPage, error)
	GetProject(ctx context.Context, principal Principal, projectID string) (ProjectDetail, error)
	RenameProject(ctx context.Context, principal Principal, projectID, name string, expectedRevision int64) (Project, error)
	ArchiveProject(ctx context.Context, principal Principal, projectID string, expectedRevision int64) (Project, error)
	DeleteProject(ctx context.Context, principal Principal, projectID string) error

	ListFolders(ctx context.Context, principal Principal, projectID string) ([]Folder, error)
	CreateFolder(ctx context.Context, principal Principal, projectID string, request CreateFolderRequest) (Folder, error)
	RenameFolder(ctx context.Context, principal Principal, projectID, folderID, name string) (Folder, error)
	MoveFolder(ctx context.Context, principal Principal, projectID, folderID, newParentID string) (Folder, error)
	DeleteFolder(ctx context.Context, principal Principal, projectID, folderID string) error

	ListAssetLinks(ctx context.Context, principal Principal, projectID string) ([]AssetLink, error)
	LinkAsset(ctx context.Context, principal Principal, projectID string, request LinkAssetRequest) (AssetLink, error)
	MoveAssetLink(ctx context.Context, principal Principal, projectID, linkID, folderID string) (AssetLink, error)
	UnlinkAsset(ctx context.Context, principal Principal, projectID, linkID string) (AssetLink, error)
	RetryPendingReleases(ctx context.Context, principal Principal, projectID string) (int, error)

	ListCanvasLinks(ctx context.Context, principal Principal, projectID string) ([]CanvasSummary, error)
	LinkCanvas(ctx context.Context, principal Principal, projectID string, request LinkCanvasRequest) (CanvasLink, error)
	UnlinkCanvas(ctx context.Context, principal Principal, projectID, canvasID string) (CanvasLink, error)

	History(ctx context.Context, principal Principal, projectID string, limit int) ([]HistoryEntry, error)
	AdminSummary(ctx context.Context, principal Principal) (AdminSummary, error)
}

// WriteGate is the project-owned write admission contract other business
// domains consume. It is the minimal gate over project state, not a general
// workflow, a task lease or a second transaction system.
//
// Lifecycle: BeginWrite succeeds → while the claim is open (until CommitWrite,
// AbortWrite or ExpiresAt) ArchiveProject and BeginDelete return ErrWriteBusy
// and the project head is unchanged. The caller persists its own content and
// only then calls CommitWrite. If the claim has expired, was aborted or the
// project is archived, CommitWrite returns ErrWriteExpired / ErrConflict /
// ErrArchived and the caller must compensate or roll back its own content: the
// gate records no commit and never rolls back another domain's tables. After
// archive every CommitWrite is refused (including a replay) and BeginWrite
// returns ErrArchived. AppendHistory stays available after archive and only
// appends a history row; it never changes content, status or revision.
type WriteGate interface {
	BeginWrite(ctx context.Context, principal Principal, intent WriteIntent) (WriteLease, error)
	CommitWrite(ctx context.Context, principal Principal, claimID string) (WriteReceipt, error)
	AbortWrite(ctx context.Context, principal Principal, claimID string) error
	// AppendHistory appends a task completion/billing history note. It is
	// allowed after archive and never changes content, status or revision.
	AppendHistory(ctx context.Context, principal Principal, projectID string, note HistoryNote) (HistoryEntry, error)
}

// ProjectFacts is the narrow read edge other domains use to resolve project
// ownership and the current business revision before deciding to bind.
type ProjectFacts interface {
	ReadProject(ctx context.Context, principal Principal, projectID string) (Project, error)
}
