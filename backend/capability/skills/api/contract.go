// Package api is the sole public contract of capability/skills: skill catalog
// and package management, two-level marketplace curation, and agent skill
// defaults. It exports only interfaces, DTO value types, constants and error
// sentinels.
package api

import (
	"context"
	"time"

	"bashart/backend/foundation/identity"
)

// AuthzKind is the target kind passed to Authorizer.Authorize.
const AuthzKind = "skill"

// Skill ownership/visibility scopes stored on the skills table.
const (
	SkillScopeSystem      = "system"
	SkillScopeMarketplace = "marketplace"
	SkillScopeUser        = "user"
)

// Skill lifecycle statuses.
const (
	StatusDraft     = "draft"
	StatusPublished = "published"
	StatusDisabled  = "disabled"
)

// Query scopes accepted by ListSkills.
const (
	QueryScopeMarketplace = "marketplace"
	QueryScopeMine        = "mine"
	QueryScopeCreated     = "created"
	QueryScopeFavorites   = "favorites"
	QueryScopeAdded       = "added"
)

// Agent skill default scopes.
const (
	DefaultScopeGlobal   = "global"
	DefaultScopeCanvas   = "canvas"
	DefaultScopeDrama    = "drama"
	DefaultScopePlatform = "platform"
	DefaultScopeHome     = "home"
)

// Install source vocabulary.
const (
	InstallSourceMarkdown = "markdown"
	InstallSourceBlank    = "blank"
	InstallSourceGitHub   = "github"
	InstallSourceZIP      = "zip"
)

// Pagination and upload bounds.
const (
	DefaultPageSize     = 20
	MaxPageSize         = 100
	MaxUploadedZipBytes = 10 << 20

	// MaxFilesPerSkill is the single source of truth for the number of files
	// one skill package may contain. Every save, upload and archive extraction
	// path enforces this same ceiling.
	MaxFilesPerSkill = 256
	// MaxFileBytes bounds one file of a skill package.
	MaxFileBytes = 1 << 20
	// MaxTotalPackageBytes bounds the combined size of one skill package.
	MaxTotalPackageBytes = 8 << 20
)

// Resolved skill origin markers.
const (
	ResolvedSourceDefault = "default"
	ResolvedSourceUser    = "user"
)

// SkillSummary is the catalog projection of one skill paired with the caller's
// personal library state when queried on the user axis.
type SkillSummary struct {
	ID                string    `json:"id"`
	Slug              string    `json:"slug"`
	OwnerUserID       string    `json:"owner_user_id"`
	AuthorName        string    `json:"author_name,omitempty"`
	Scope             string    `json:"scope"`
	Name              string    `json:"name"`
	Summary           string    `json:"summary"`
	Status            string    `json:"status"`
	Tags              []string  `json:"tags"`
	IconResourceID    string    `json:"icon_resource_id,omitempty"`
	CategoryID        string    `json:"category_id,omitempty"`
	CurrentVersionID  string    `json:"current_version_id"`
	VersionLabel      string    `json:"version_label"`
	FileCount         int       `json:"file_count"`
	TotalBytes        int64     `json:"total_bytes"`
	Revision          int64     `json:"revision"`
	IsFavorite        bool      `json:"is_favorite"`
	IsAdded           bool      `json:"is_added"`
	LibraryCategoryID string    `json:"library_category_id,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// SkillVersion is one immutable snapshot header of a skill's package files.
type SkillVersion struct {
	ID           string    `json:"id"`
	SkillID      string    `json:"skill_id"`
	VersionLabel string    `json:"version_label"`
	Summary      string    `json:"summary"`
	CreatedBy    string    `json:"created_by"`
	CreatedAt    time.Time `json:"created_at"`
}

// SkillPackageFile is one file belonging to a specific skill version.
type SkillPackageFile struct {
	ID        string    `json:"id"`
	SkillID   string    `json:"skill_id"`
	VersionID string    `json:"version_id"`
	Path      string    `json:"path"`
	Content   string    `json:"content"`
	MimeType  string    `json:"mime_type"`
	SizeBytes int64     `json:"size_bytes"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// SkillFileInput is one file submitted during creation, install or save.
type SkillFileInput struct {
	Path     string `json:"path"`
	Content  string `json:"content"`
	MimeType string `json:"mime_type,omitempty"`
}

// SkillDetail pairs a skill summary with its version history and current files.
type SkillDetail struct {
	SkillSummary
	Versions []SkillVersion     `json:"versions"`
	Files    []SkillPackageFile `json:"files"`
}

// SkillCounts reports scope counts independently of active search or category filters.
type SkillCounts struct {
	Marketplace int64 `json:"marketplace"`
	Mine        int64 `json:"mine"`
	Created     int64 `json:"created"`
	Favorites   int64 `json:"favorites"`
	Added       int64 `json:"added"`
}

// ListSkillsQuery filters and pages the user skill catalog.
type ListSkillsQuery struct {
	Scope      string
	Keyword    string
	CategoryID string
	Page       int
	PageSize   int
}

// SkillListPage is one user catalog page plus filter-independent counts.
type SkillListPage struct {
	Items    []SkillSummary `json:"items"`
	Counts   SkillCounts    `json:"counts"`
	Total    int64          `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"page_size"`
}

// AdminSkillQuery filters and pages the administrator skill listing.
type AdminSkillQuery struct {
	Keyword  string
	Status   string
	Scope    string
	Tag      string
	Page     int
	PageSize int
}

// AdminSkillPage is one administrator skill page.
type AdminSkillPage struct {
	Items    []SkillSummary `json:"items"`
	Total    int64          `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"page_size"`
}

// CreateSkillInput creates a skill together with its initial version and files.
type CreateSkillInput struct {
	Slug           string           `json:"slug,omitempty"`
	Scope          string           `json:"scope,omitempty"`
	Name           string           `json:"name"`
	Summary        string           `json:"summary,omitempty"`
	Status         string           `json:"status,omitempty"`
	Tags           []string         `json:"tags,omitempty"`
	IconResourceID string           `json:"icon_resource_id,omitempty"`
	CategoryID     string           `json:"category_id,omitempty"`
	VersionLabel   string           `json:"version_label,omitempty"`
	Files          []SkillFileInput `json:"files,omitempty"`
}

// UpdateSkillInput is a partial metadata update. Nil fields stay unchanged.
// ExpectedRevision > 0 enforces compare-and-swap against the stored revision.
type UpdateSkillInput struct {
	Name             *string   `json:"name,omitempty"`
	Summary          *string   `json:"summary,omitempty"`
	Tags             *[]string `json:"tags,omitempty"`
	IconResourceID   *string   `json:"icon_resource_id,omitempty"`
	CategoryID       *string   `json:"category_id,omitempty"`
	ExpectedRevision int64     `json:"expected_revision,omitempty"`
}

// UpdateSkillStatusInput transitions a skill's publication status.
type UpdateSkillStatusInput struct {
	Status           string `json:"status"`
	ExpectedRevision int64  `json:"expected_revision,omitempty"`
}

// InstallSkillInput installs a skill from markdown, blank starter, github or zip.
type InstallSkillInput struct {
	Source         string           `json:"source"`
	Name           string           `json:"name,omitempty"`
	Summary        string           `json:"summary,omitempty"`
	Slug           string           `json:"slug,omitempty"`
	Content        string           `json:"content,omitempty"`
	URL            string           `json:"url,omitempty"`
	Ref            string           `json:"ref,omitempty"`
	Path           string           `json:"path,omitempty"`
	Tags           []string         `json:"tags,omitempty"`
	IconResourceID string           `json:"icon_resource_id,omitempty"`
	CategoryID     string           `json:"category_id,omitempty"`
	Files          []SkillFileInput `json:"files,omitempty"`
}

// ZIPExtractOptions controls extraction into one stored skill.
type ZIPExtractOptions struct {
	Filename   string
	Subdir     string
	Collection bool
}

// InstallSkillZipInput installs a skill from an uploaded local ZIP archive.
type InstallSkillZipInput struct {
	Collection bool
	Archive    []byte
	Filename   string
	Name       string
	Summary    string
	Slug       string
	Path       string
	Tags       []string
	CategoryID string
}

// SkillZipBundleItem is one candidate skill root discovered in an uploaded
// ZIP archive. It is the preview row for that root.
type SkillZipBundleItem struct {
	Path       string `json:"path"`
	Name       string `json:"name"`
	Slug       string `json:"slug"`
	Summary    string `json:"summary"`
	FileCount  int    `json:"file_count"`
	TotalBytes int64  `json:"total_bytes"`
	Valid      bool   `json:"valid"`
	Error      string `json:"error,omitempty"`
}

// SkillZipBundlePreview is the inspect result for one uploaded archive. An
// archive with more than one candidate root is a multi-skill bundle; a single
// candidate is still previewed here so the caller can classify the archive.
type SkillZipBundlePreview struct {
	Items []SkillZipBundleItem `json:"items"`
}

// InspectSkillZipBundleInput is one uploaded local ZIP archive to inspect.
type InspectSkillZipBundleInput struct {
	Archive  []byte
	Filename string
	Path     string
}

// InstallSkillZipBundleInput installs a selected subset of the skill roots of
// one uploaded archive. Every selected root is created as its own skill with
// the same atomic single-skill failure semantics as InstallSkillZip.
type InstallSkillZipBundleInput struct {
	Archive    []byte
	Filename   string
	Path       string
	Paths      []string
	Tags       []string
	CategoryID string
}

// SkillZipBundleInstallItem is the real outcome of importing one selected
// skill root. Success is true only when that root was created in full.
type SkillZipBundleInstallItem struct {
	SkillZipBundleItem
	SkillID string `json:"skill_id,omitempty"`
	Success bool   `json:"success"`
}

// InstallSkillZipBundleResult reports independent per-skill outcomes. A
// failure of one selected root never rolls back another root that succeeded.
type InstallSkillZipBundleResult struct {
	Items     []SkillZipBundleInstallItem `json:"items"`
	Succeeded int                         `json:"succeeded"`
	Failed    int                         `json:"failed"`
}

// SaveSkillFilesInput replaces a skill's package files by creating a new version
// guarded by BaseVersionID optimistic concurrency.
type SaveSkillFilesInput struct {
	BaseVersionID string           `json:"base_version_id"`
	VersionLabel  string           `json:"version_label,omitempty"`
	Summary       string           `json:"summary,omitempty"`
	Files         []SkillFileInput `json:"files"`
}

// SaveSkillFilesResult is returned by both ReadSkillFiles and SaveSkillFiles.
type SaveSkillFilesResult struct {
	SkillID      string             `json:"skill_id"`
	VersionID    string             `json:"version_id"`
	VersionLabel string             `json:"version_label"`
	Revision     int64              `json:"revision"`
	FileCount    int                `json:"file_count"`
	TotalBytes   int64              `json:"total_bytes"`
	Files        []SkillPackageFile `json:"files"`
}

// SkillLibraryCategory is one personal library folder owned by a user.
type SkillLibraryCategory struct {
	ID        string    `json:"id"`
	UserID    string    `json:"user_id"`
	Name      string    `json:"name"`
	SortOrder int       `json:"sort_order"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// CreateCategoryInput creates one personal library category.
type CreateCategoryInput struct {
	Name      string `json:"name"`
	SortOrder int    `json:"sort_order,omitempty"`
}

// UserSkillState records one user's personal relationship with one skill.
type UserSkillState struct {
	UserID            string    `json:"user_id"`
	SkillID           string    `json:"skill_id"`
	IsFavorite        bool      `json:"is_favorite"`
	IsAdded           bool      `json:"is_added"`
	LibraryCategoryID string    `json:"library_category_id,omitempty"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// ResolvedSkill is one effective skill projected for Agent runtime snapshot injection.
type ResolvedSkill struct {
	SkillID      string `json:"skill_id"`
	Slug         string `json:"slug"`
	Name         string `json:"name"`
	Summary      string `json:"summary"`
	CategoryID   string `json:"category_id,omitempty"`
	Scope        string `json:"scope"`
	Source       string `json:"source"`
	VersionID    string `json:"version_id"`
	VersionLabel string `json:"version_label"`
	EntryPath    string `json:"entry_path"`
	Instructions string `json:"instructions"`
	// Files lists the readable text files of this resolved version in
	// lexicographic order, bounded by MaxFilesPerSkill. It is a hint for the
	// model to address skill.file.read paths, never file content.
	Files           []string `json:"files,omitempty"`
	Bytes           int64    `json:"bytes"`
	EstimatedTokens int64    `json:"estimated_tokens"`
	SortOrder       int      `json:"sort_order"`
}

// ResolvedSkillsSnapshot aggregates the effective enabled skills for a user and scope.
type ResolvedSkillsSnapshot struct {
	Scope           string          `json:"scope"`
	Items           []ResolvedSkill `json:"items"`
	TotalBytes      int64           `json:"total_bytes"`
	EstimatedTokens int64           `json:"estimated_tokens"`
}

// CurationRoot is one top-level marketplace curation root node.
type CurationRoot struct {
	ID        string `json:"id"`
	RootTag   string `json:"root_tag"`
	Label     string `json:"label"`
	Icon      string `json:"icon,omitempty"`
	SortOrder int    `json:"sort_order"`
	Enabled   bool   `json:"enabled"`
}

// CurationCategory is one second-level category under a curation root.
type CurationCategory struct {
	ID        string `json:"id"`
	RootTag   string `json:"root_tag"`
	Name      string `json:"name"`
	SortOrder int    `json:"sort_order"`
	Enabled   bool   `json:"enabled"`
}

// CurationAssignment maps one skill into a curation root and category.
type CurationAssignment struct {
	SkillID    string `json:"skill_id"`
	RootTag    string `json:"root_tag"`
	CategoryID string `json:"category_id"`
}

// CurationSnapshot is the full curation tree plus its CAS revision.
type CurationSnapshot struct {
	Revision    int64                `json:"revision"`
	Roots       []CurationRoot       `json:"roots"`
	Categories  []CurationCategory   `json:"categories"`
	Assignments []CurationAssignment `json:"assignments"`
	UpdatedBy   string               `json:"updated_by,omitempty"`
	UpdatedAt   time.Time            `json:"updated_at,omitempty"`
}

// UpdateCurationInput replaces the curation tree under optimistic revision CAS.
type UpdateCurationInput struct {
	ExpectedRevision int64                `json:"expected_revision"`
	Roots            []CurationRoot       `json:"roots"`
	Categories       []CurationCategory   `json:"categories"`
	Assignments      []CurationAssignment `json:"assignments"`
}

// AgentSkillDefault is one default skill entry configured for global, canvas or drama.
// When the referenced skill or version no longer exists, the row is preserved with Dangling=true.
type AgentSkillDefault struct {
	Scope           string    `json:"scope"`
	SkillID         string    `json:"skill_id"`
	VersionID       string    `json:"version_id,omitempty"`
	SortOrder       int       `json:"sort_order"`
	Enabled         bool      `json:"enabled"`
	Revision        int64     `json:"revision"`
	UpdatedBy       string    `json:"updated_by,omitempty"`
	UpdatedAt       time.Time `json:"updated_at,omitempty"`
	SkillName       string    `json:"skill_name,omitempty"`
	SkillStatus     string    `json:"skill_status,omitempty"`
	FileCount       int       `json:"file_count"`
	TotalBytes      int64     `json:"total_bytes"`
	EstimatedTokens int64     `json:"estimated_tokens"`
	Dangling        bool      `json:"dangling"`
}

// AgentSkillDefaultInput is one item submitted to UpdateAgentSkillDefaults.
type AgentSkillDefaultInput struct {
	SkillID   string `json:"skill_id"`
	VersionID string `json:"version_id,omitempty"`
	SortOrder int    `json:"sort_order"`
	Enabled   bool   `json:"enabled"`
}

// AgentSkillDefaultsSnapshot aggregates the configured defaults for one scope.
type AgentSkillDefaultsSnapshot struct {
	Scope           string              `json:"scope"`
	Revision        int64               `json:"revision"`
	Items           []AgentSkillDefault `json:"items"`
	TotalBytes      int64               `json:"total_bytes"`
	EstimatedTokens int64               `json:"estimated_tokens"`
	DanglingCount   int                 `json:"dangling_count"`
	UpdatedBy       string              `json:"updated_by,omitempty"`
	UpdatedAt       time.Time           `json:"updated_at,omitempty"`
}

// UpdateAgentSkillDefaultsInput replaces one scope's default list under CAS.
type UpdateAgentSkillDefaultsInput struct {
	Scope            string                   `json:"scope"`
	ExpectedRevision int64                    `json:"expected_revision"`
	Items            []AgentSkillDefaultInput `json:"items"`
}

// RemoteFetchRequest describes a remote skill package fetch (github or zip).
type RemoteFetchRequest struct {
	Source string `json:"source"`
	URL    string `json:"url"`
	Ref    string `json:"ref,omitempty"`
	Path   string `json:"path,omitempty"`
}

// RemoteSkillPackage is the normalized payload returned by an injected RemoteFetcher.
type RemoteSkillPackage struct {
	Name         string           `json:"name"`
	Summary      string           `json:"summary,omitempty"`
	Slug         string           `json:"slug,omitempty"`
	VersionLabel string           `json:"version_label,omitempty"`
	Tags         []string         `json:"tags,omitempty"`
	Files        []SkillFileInput `json:"files"`
}

// ZipBundlePackage is one skill root parsed out of an uploaded ZIP archive.
// Path is the candidate root inside the archive. Error is non-empty when the
// root is a valid archive entry but its package cannot be installed (for
// example a single-skill size or file-count limit is exceeded); the other
// candidates of the same archive remain inspectable and installable.
type ZipBundlePackage struct {
	Path    string
	Package RemoteSkillPackage
	Error   string
}

// SkillCatalog is the authenticated user axis of capability/skills.
type SkillCatalog interface {
	ListSkills(ctx context.Context, principal identity.Principal, query ListSkillsQuery) (SkillListPage, error)
	GetSkill(ctx context.Context, principal identity.Principal, id string) (SkillDetail, error)
	CreateSkill(ctx context.Context, principal identity.Principal, in CreateSkillInput) (SkillDetail, error)
	UpdateSkill(ctx context.Context, principal identity.Principal, id string, in UpdateSkillInput) (SkillDetail, error)
	UpdateMySkillStatus(ctx context.Context, principal identity.Principal, id string, in UpdateSkillStatusInput) (SkillSummary, error)
	DeleteSkill(ctx context.Context, principal identity.Principal, id string) error
	InstallSkill(ctx context.Context, principal identity.Principal, in InstallSkillInput) (SkillDetail, error)
	InstallSkillZip(ctx context.Context, principal identity.Principal, in InstallSkillZipInput) (SkillDetail, error)
	InspectSkillZipBundle(ctx context.Context, principal identity.Principal, in InspectSkillZipBundleInput) (SkillZipBundlePreview, error)
	InstallSkillZipBundle(ctx context.Context, principal identity.Principal, in InstallSkillZipBundleInput) (InstallSkillZipBundleResult, error)
	MarkFavorite(ctx context.Context, principal identity.Principal, id string, favorite bool) (UserSkillState, error)
	MarkAdded(ctx context.Context, principal identity.Principal, id string, added bool) (UserSkillState, error)
	AssignLibraryCategory(ctx context.Context, principal identity.Principal, id string, categoryID string) (UserSkillState, error)
	ListCategories(ctx context.Context, principal identity.Principal) ([]SkillLibraryCategory, error)
	CreateCategory(ctx context.Context, principal identity.Principal, in CreateCategoryInput) (SkillLibraryCategory, error)
	DeleteCategory(ctx context.Context, principal identity.Principal, id string) error
	ReadSkillFiles(ctx context.Context, principal identity.Principal, id string) (SaveSkillFilesResult, error)
	ReadSkillVersionFiles(ctx context.Context, principal identity.Principal, skillID, versionID string) (SaveSkillFilesResult, error)
	SaveSkillFiles(ctx context.Context, principal identity.Principal, id string, in SaveSkillFilesInput) (SaveSkillFilesResult, error)
	ResolveSkills(ctx context.Context, principal identity.Principal, scope string) (ResolvedSkillsSnapshot, error)
}

// SkillAdmin is the administrator skill catalog and file-editing axis.
type SkillAdmin interface {
	AdminListSkills(ctx context.Context, principal identity.Principal, query AdminSkillQuery) (AdminSkillPage, error)
	AdminGetSkill(ctx context.Context, principal identity.Principal, id string) (SkillDetail, error)
	AdminUpdateSkill(ctx context.Context, principal identity.Principal, id string, in UpdateSkillInput) (SkillDetail, error)
	AdminUpdateSkillStatus(ctx context.Context, principal identity.Principal, id string, in UpdateSkillStatusInput) (SkillSummary, error)
	AdminDeleteSkill(ctx context.Context, principal identity.Principal, id string) error
	AdminReadSkillFiles(ctx context.Context, principal identity.Principal, id string) (SaveSkillFilesResult, error)
	AdminSaveSkillFiles(ctx context.Context, principal identity.Principal, id string, in SaveSkillFilesInput) (SaveSkillFilesResult, error)
}

// CurationService is the marketplace curation read and admin CAS write axis.
type CurationService interface {
	GetCuration(ctx context.Context) (CurationSnapshot, error)
	GetAdminCuration(ctx context.Context, principal identity.Principal) (CurationSnapshot, error)
	UpdateCuration(ctx context.Context, principal identity.Principal, in UpdateCurationInput) (CurationSnapshot, error)
}

// DefaultsService is the agent skill defaults admin CAS axis.
type DefaultsService interface {
	GetAgentSkillDefaults(ctx context.Context, principal identity.Principal, scope string) (AgentSkillDefaultsSnapshot, error)
	UpdateAgentSkillDefaults(ctx context.Context, principal identity.Principal, in UpdateAgentSkillDefaultsInput) (AgentSkillDefaultsSnapshot, error)
}
