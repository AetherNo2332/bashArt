package skills

import "bashart/backend/capability/skills/api"

// Facade aliases the capability's public DTOs and vocabulary.
type (
	SkillSummary                  = api.SkillSummary
	SkillVersion                  = api.SkillVersion
	SkillPackageFile              = api.SkillPackageFile
	SkillFileInput                = api.SkillFileInput
	SkillDetail                   = api.SkillDetail
	SkillCounts                   = api.SkillCounts
	ListSkillsQuery               = api.ListSkillsQuery
	SkillListPage                 = api.SkillListPage
	AdminSkillQuery               = api.AdminSkillQuery
	AdminSkillPage                = api.AdminSkillPage
	CreateSkillInput              = api.CreateSkillInput
	UpdateSkillInput              = api.UpdateSkillInput
	UpdateSkillStatusInput        = api.UpdateSkillStatusInput
	InstallSkillInput             = api.InstallSkillInput
	InstallSkillZipInput          = api.InstallSkillZipInput
	SaveSkillFilesInput           = api.SaveSkillFilesInput
	SaveSkillFilesResult          = api.SaveSkillFilesResult
	SkillLibraryCategory          = api.SkillLibraryCategory
	CreateCategoryInput           = api.CreateCategoryInput
	UserSkillState                = api.UserSkillState
	ResolvedSkill                 = api.ResolvedSkill
	ResolvedSkillsSnapshot        = api.ResolvedSkillsSnapshot
	CurationRoot                  = api.CurationRoot
	CurationCategory              = api.CurationCategory
	CurationAssignment            = api.CurationAssignment
	CurationSnapshot              = api.CurationSnapshot
	UpdateCurationInput           = api.UpdateCurationInput
	AgentSkillDefault             = api.AgentSkillDefault
	AgentSkillDefaultInput        = api.AgentSkillDefaultInput
	AgentSkillDefaultsSnapshot    = api.AgentSkillDefaultsSnapshot
	UpdateAgentSkillDefaultsInput = api.UpdateAgentSkillDefaultsInput
	RemoteFetchRequest            = api.RemoteFetchRequest
	RemoteSkillPackage            = api.RemoteSkillPackage
)

const (
	AuthzKind             = api.AuthzKind
	SkillScopeSystem      = api.SkillScopeSystem
	SkillScopeMarketplace = api.SkillScopeMarketplace
	SkillScopeUser        = api.SkillScopeUser
	StatusDraft           = api.StatusDraft
	StatusPublished       = api.StatusPublished
	StatusDisabled        = api.StatusDisabled
	QueryScopeMarketplace = api.QueryScopeMarketplace
	QueryScopeMine        = api.QueryScopeMine
	QueryScopeCreated     = api.QueryScopeCreated
	QueryScopeFavorites   = api.QueryScopeFavorites
	QueryScopeAdded       = api.QueryScopeAdded
	DefaultScopeGlobal    = api.DefaultScopeGlobal
	DefaultScopeCanvas    = api.DefaultScopeCanvas
	DefaultScopeDrama     = api.DefaultScopeDrama
	DefaultScopePlatform  = api.DefaultScopePlatform
	DefaultScopeHome      = api.DefaultScopeHome
	InstallSourceMarkdown = api.InstallSourceMarkdown
	InstallSourceBlank    = api.InstallSourceBlank
	InstallSourceGitHub   = api.InstallSourceGitHub
	InstallSourceZIP      = api.InstallSourceZIP
	DefaultPageSize       = api.DefaultPageSize
	MaxPageSize           = api.MaxPageSize
	MaxUploadedZipBytes   = api.MaxUploadedZipBytes
	ResolvedSourceDefault = api.ResolvedSourceDefault
	ResolvedSourceUser    = api.ResolvedSourceUser
)
