// Package skills is the composition root of the skills capability. It wires
// the skill, curation and defaults invariant subpackages behind one Module.
package skills

import (
	"context"

	"bashart/backend/capability/skills/api"
	"bashart/backend/capability/skills/curation"
	"bashart/backend/capability/skills/defaults"
	"bashart/backend/capability/skills/skill"
	"bashart/backend/foundation/identity"
)

// Module is the root facade implementing all four skills capability contracts.
type Module struct {
	skill    *skill.T
	curation *curation.T
	defaults *defaults.T
}

var (
	_ api.SkillCatalog    = (*Module)(nil)
	_ api.SkillAdmin      = (*Module)(nil)
	_ api.CurationService = (*Module)(nil)
	_ api.DefaultsService = (*Module)(nil)
)

// New validates injected ports and constructs the three invariant subpackages.
func New(deps api.Deps) (*Module, error) {
	sk, err := skill.New(skill.Deps{
		Store:           deps.Store,
		Clock:           deps.Clock,
		IDGen:           deps.IDGen,
		Audit:           deps.Audit,
		Authorizer:      deps.Authorizer,
		Remote:          deps.RemoteFetcher,
		Extractor:       deps.PackageExtractor,
		AuthorDirectory: deps.AuthorDirectory,
	})
	if err != nil {
		return nil, err
	}
	cur, err := curation.New(curation.Deps{
		Store:      deps.Store,
		Clock:      deps.Clock,
		IDGen:      deps.IDGen,
		Audit:      deps.Audit,
		Authorizer: deps.Authorizer,
	})
	if err != nil {
		return nil, err
	}
	def, err := defaults.New(defaults.Deps{
		Store:      deps.Store,
		Clock:      deps.Clock,
		Audit:      deps.Audit,
		Authorizer: deps.Authorizer,
	})
	if err != nil {
		return nil, err
	}
	return &Module{skill: sk, curation: cur, defaults: def}, nil
}

// ListSkills returns a filtered user catalog page with filter-independent counts.
func (m *Module) ListSkills(ctx context.Context, principal identity.Principal, query api.ListSkillsQuery) (api.SkillListPage, error) {
	return m.skill.List(ctx, principal, query)
}

// GetSkill returns one visible skill with version history and current files.
func (m *Module) GetSkill(ctx context.Context, principal identity.Principal, id string) (api.SkillDetail, error) {
	return m.skill.Get(ctx, principal, id)
}

// CreateSkill creates a skill with its initial version and package files.
func (m *Module) CreateSkill(ctx context.Context, principal identity.Principal, in api.CreateSkillInput) (api.SkillDetail, error) {
	return m.skill.Create(ctx, principal, in)
}

// UpdateSkill updates metadata for a skill owned by principal (or admin).
func (m *Module) UpdateSkill(ctx context.Context, principal identity.Principal, id string, in api.UpdateSkillInput) (api.SkillDetail, error) {
	return m.skill.Update(ctx, principal, id, in)
}

// UpdateMySkillStatus transitions an owner's own user-scoped skill between
// draft and published.
func (m *Module) UpdateMySkillStatus(ctx context.Context, principal identity.Principal, id string, in api.UpdateSkillStatusInput) (api.SkillSummary, error) {
	return m.skill.UpdateMyStatus(ctx, principal, id, in)
}

// DeleteSkill removes a skill owned by principal (or admin).
func (m *Module) DeleteSkill(ctx context.Context, principal identity.Principal, id string) error {
	return m.skill.Delete(ctx, principal, id)
}

// InstallSkill installs a skill from markdown, blank starter, or a wired remote fetcher.
func (m *Module) InstallSkill(ctx context.Context, principal identity.Principal, in api.InstallSkillInput) (api.SkillDetail, error) {
	return m.skill.Install(ctx, principal, in)
}

// InstallSkillZip installs a skill from an uploaded local ZIP archive.
func (m *Module) InstallSkillZip(ctx context.Context, principal identity.Principal, in api.InstallSkillZipInput) (api.SkillDetail, error) {
	return m.skill.InstallZip(ctx, principal, in)
}

// InspectSkillZipBundle discovers the skill roots of an uploaded ZIP archive.
func (m *Module) InspectSkillZipBundle(ctx context.Context, principal identity.Principal, in api.InspectSkillZipBundleInput) (api.SkillZipBundlePreview, error) {
	return m.skill.InspectZipBundle(ctx, principal, in)
}

// InstallSkillZipBundle installs the selected skill roots of an uploaded ZIP archive.
func (m *Module) InstallSkillZipBundle(ctx context.Context, principal identity.Principal, in api.InstallSkillZipBundleInput) (api.InstallSkillZipBundleResult, error) {
	return m.skill.InstallZipBundle(ctx, principal, in)
}

// MarkFavorite toggles the caller's favorite state for a visible skill.
func (m *Module) MarkFavorite(ctx context.Context, principal identity.Principal, id string, favorite bool) (api.UserSkillState, error) {
	return m.skill.MarkFavorite(ctx, principal, id, favorite)
}

// MarkAdded toggles the caller's added state for a visible skill.
func (m *Module) MarkAdded(ctx context.Context, principal identity.Principal, id string, added bool) (api.UserSkillState, error) {
	return m.skill.MarkAdded(ctx, principal, id, added)
}

// ListCategories lists the caller's personal skill library categories.
func (m *Module) ListCategories(ctx context.Context, principal identity.Principal) ([]api.SkillLibraryCategory, error) {
	return m.skill.ListCategories(ctx, principal)
}

// AssignLibraryCategory assigns the caller's personal library category for one
// visible skill (empty category id clears it).
func (m *Module) AssignLibraryCategory(ctx context.Context, principal identity.Principal, id string, categoryID string) (api.UserSkillState, error) {
	return m.skill.AssignLibraryCategory(ctx, principal, id, categoryID)
}

// CreateCategory creates a personal library category for the caller.
func (m *Module) CreateCategory(ctx context.Context, principal identity.Principal, in api.CreateCategoryInput) (api.SkillLibraryCategory, error) {
	return m.skill.CreateCategory(ctx, principal, in)
}

// DeleteCategory removes one personal library category owned by the caller.
func (m *Module) DeleteCategory(ctx context.Context, principal identity.Principal, id string) error {
	return m.skill.DeleteCategory(ctx, principal, id)
}

// ReadSkillFiles returns the current version and files for a visible skill.
func (m *Module) ReadSkillFiles(ctx context.Context, principal identity.Principal, id string) (api.SaveSkillFilesResult, error) {
	return m.skill.ReadFiles(ctx, principal, id)
}

// ReadSkillVersionFiles returns one historical immutable version's file snapshot.
func (m *Module) ReadSkillVersionFiles(ctx context.Context, principal identity.Principal, skillID, versionID string) (api.SaveSkillFilesResult, error) {
	return m.skill.ReadVersionFiles(ctx, principal, skillID, versionID)
}

// SaveSkillFiles saves a new version guarded by base_version_id CAS.
func (m *Module) SaveSkillFiles(ctx context.Context, principal identity.Principal, id string, in api.SaveSkillFilesInput) (api.SaveSkillFilesResult, error) {
	return m.skill.SaveFiles(ctx, principal, id, in)
}

// ResolveSkills returns effective enabled skills with primary instruction text.
func (m *Module) ResolveSkills(ctx context.Context, principal identity.Principal, scope string) (api.ResolvedSkillsSnapshot, error) {
	return m.skill.Resolve(ctx, principal, scope)
}

// AdminListSkills returns one page of skills across all scopes and statuses.
func (m *Module) AdminListSkills(ctx context.Context, principal identity.Principal, query api.AdminSkillQuery) (api.AdminSkillPage, error) {
	return m.skill.AdminList(ctx, principal, query)
}

// AdminGetSkill returns full detail for any skill (admin only).
func (m *Module) AdminGetSkill(ctx context.Context, principal identity.Principal, id string) (api.SkillDetail, error) {
	return m.skill.AdminGet(ctx, principal, id)
}

// AdminUpdateSkill updates metadata for any skill (admin only).
func (m *Module) AdminUpdateSkill(ctx context.Context, principal identity.Principal, id string, in api.UpdateSkillInput) (api.SkillDetail, error) {
	return m.skill.AdminUpdate(ctx, principal, id, in)
}

// AdminUpdateSkillStatus transitions a skill's lifecycle status (admin only).
func (m *Module) AdminUpdateSkillStatus(ctx context.Context, principal identity.Principal, id string, in api.UpdateSkillStatusInput) (api.SkillSummary, error) {
	return m.skill.AdminUpdateStatus(ctx, principal, id, in)
}

// AdminDeleteSkill deletes any skill (admin only).
func (m *Module) AdminDeleteSkill(ctx context.Context, principal identity.Principal, id string) error {
	return m.skill.AdminDelete(ctx, principal, id)
}

// AdminReadSkillFiles returns current files for any skill (admin only).
func (m *Module) AdminReadSkillFiles(ctx context.Context, principal identity.Principal, id string) (api.SaveSkillFilesResult, error) {
	return m.skill.AdminReadFiles(ctx, principal, id)
}

// AdminSaveSkillFiles replaces package files under base_version_id CAS (admin only).
func (m *Module) AdminSaveSkillFiles(ctx context.Context, principal identity.Principal, id string, in api.SaveSkillFilesInput) (api.SaveSkillFilesResult, error) {
	return m.skill.AdminSaveFiles(ctx, principal, id, in)
}

// GetCuration returns the marketplace curation tree.
func (m *Module) GetCuration(ctx context.Context) (api.CurationSnapshot, error) {
	return m.curation.Get(ctx)
}

// GetAdminCuration returns the marketplace curation tree after admin authorization.
func (m *Module) GetAdminCuration(ctx context.Context, principal identity.Principal) (api.CurationSnapshot, error) {
	return m.curation.AdminGet(ctx, principal)
}

// UpdateCuration replaces the curation tree under expected_revision CAS.
func (m *Module) UpdateCuration(ctx context.Context, principal identity.Principal, in api.UpdateCurationInput) (api.CurationSnapshot, error) {
	return m.curation.Update(ctx, principal, in)
}

// GetAgentSkillDefaults returns configured defaults and context estimate for one scope.
func (m *Module) GetAgentSkillDefaults(ctx context.Context, principal identity.Principal, scope string) (api.AgentSkillDefaultsSnapshot, error) {
	return m.defaults.Get(ctx, principal, scope)
}

// UpdateAgentSkillDefaults replaces one scope's default list under expected_revision CAS.
func (m *Module) UpdateAgentSkillDefaults(ctx context.Context, principal identity.Principal, in api.UpdateAgentSkillDefaultsInput) (api.AgentSkillDefaultsSnapshot, error) {
	return m.defaults.Update(ctx, principal, in)
}
