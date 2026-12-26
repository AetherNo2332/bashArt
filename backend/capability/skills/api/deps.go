package api

import (
	"context"
	"time"

	"bashart/backend/foundation/audit"
	"bashart/backend/foundation/identity"
	"bashart/backend/foundation/tx"
)

// SkillStore is the persistence seam for skills, versions, files, personal
// library categories and per-user skill states.
type SkillStore interface {
	CreateSkill(ctx context.Context, skill SkillSummary, version SkillVersion, files []SkillPackageFile, then func(tx.Tx) error) (SkillDetail, error)
	GetSkill(ctx context.Context, id, callerUserID string) (SkillDetail, bool, error)
	GetSkillSummary(ctx context.Context, id string) (SkillSummary, bool, error)
	UpdateSkill(ctx context.Context, skill SkillSummary, expectedRevision int64, then func(tx.Tx) error) (SkillSummary, error)
	UpdateSkillStatus(ctx context.Context, id, status string, expectedRevision int64, updatedAt time.Time, then func(tx.Tx) error) (SkillSummary, error)
	DeleteSkill(ctx context.Context, id string, then func(tx.Tx) error) error
	ListSkills(ctx context.Context, callerUserID string, query ListSkillsQuery) ([]SkillSummary, int64, SkillCounts, error)
	AdminListSkills(ctx context.Context, query AdminSkillQuery) ([]SkillSummary, int64, error)
	ReadSkillFiles(ctx context.Context, skillID, versionID string) ([]SkillPackageFile, error)
	SaveSkillFiles(ctx context.Context, skillID, baseVersionID string, version SkillVersion, files []SkillPackageFile, updatedAt time.Time, then func(tx.Tx) error) (SaveSkillFilesResult, error)
	UpsertUserState(ctx context.Context, userID, skillID string, favorite, added *bool, updatedAt time.Time) (UserSkillState, error)
	AssignLibraryCategory(ctx context.Context, userID, skillID, categoryID string, updatedAt time.Time) (UserSkillState, error)
	ListCategories(ctx context.Context, userID string) ([]SkillLibraryCategory, error)
	CreateCategory(ctx context.Context, cat SkillLibraryCategory) (SkillLibraryCategory, error)
	DeleteCategory(ctx context.Context, userID, id string) error
	ListEnabledDefaults(ctx context.Context, scopes []string) ([]AgentSkillDefault, error)
	ListAddedSkillIDs(ctx context.Context, userID string) ([]string, error)
}

// CurationStore is the persistence seam for the two-level curation tree.
type CurationStore interface {
	GetCuration(ctx context.Context) (CurationSnapshot, error)
	SaveCuration(ctx context.Context, actor string, in UpdateCurationInput, updatedAt time.Time, then func(tx.Tx) error) (CurationSnapshot, error)
}

// DefaultsStore is the persistence seam for skill_agent_defaults.
type DefaultsStore interface {
	GetAgentSkillDefaults(ctx context.Context, scope string) (AgentSkillDefaultsSnapshot, error)
	SaveAgentSkillDefaults(ctx context.Context, actor string, scope string, expectedRevision int64, items []AgentSkillDefaultInput, updatedAt time.Time, then func(tx.Tx) error) (AgentSkillDefaultsSnapshot, error)
}

// Store is the unified persistence port satisfied by capability/skills/store.
type Store interface {
	SkillStore
	CurationStore
	DefaultsStore
}

// Clock provides deterministic UTC instants. foundation/clock.Clock satisfies it.
type Clock interface {
	Now() time.Time
}

// IDGen mints opaque identifiers for skills, versions, files and categories.
type IDGen interface {
	NewID() (string, error)
}

// Audit appends one governance record inside the caller's write transaction.
type Audit = audit.Sink

// Authorizer enforces fail-closed authorization and ownership decisions.
// Signature matches capability/identity.Module.Authorize verbatim.
type Authorizer interface {
	Authorize(ctx context.Context, principal identity.Principal, request identity.AccessRequest) error
}

// RemoteFetcher retrieves remote skill packages (e.g. GitHub or ZIP URLs).
// When nil, remote install sources fail closed with ErrUnsupported.
type RemoteFetcher interface {
	FetchSkill(ctx context.Context, req RemoteFetchRequest) (RemoteSkillPackage, error)
}

// PackageExtractor parses an uploaded local ZIP archive into normalized skill
// files. ExtractZIP handles the single-skill archive path; ExtractZIPBundle
// discovers every skill root so a multi-skill archive can be previewed and
// installed item by item. When nil, local ZIP uploads fail closed with
// ErrUnsupported.
type PackageExtractor interface {
	ExtractZIP(archive []byte, filename, subdir string, collection bool) (RemoteSkillPackage, error)
	ExtractZIPBundle(archive []byte, filename, subdir string) ([]ZipBundlePackage, error)
}

// AuthorDirectory resolves owner account ids to display names for skill
// summaries in one batch. It is optional: nil or a failed lookup degrades to
// empty author_name without failing catalog reads.
type AuthorDirectory interface {
	DisplayNames(ctx context.Context, userIDs []string) (map[string]string, error)
}

// Deps is the complete dependency statement of capability/skills.
type Deps struct {
	Store            Store
	Clock            Clock
	IDGen            IDGen
	Audit            Audit
	Authorizer       Authorizer
	RemoteFetcher    RemoteFetcher
	PackageExtractor PackageExtractor
	AuthorDirectory  AuthorDirectory
}
