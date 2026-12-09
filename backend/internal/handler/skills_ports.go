package handler

import (
	"mime/multipart"

	"yingce/backend/internal/model"
	"yingce/backend/internal/skills"
)

// SkillsPort exposes the skill operations used by the public HTTP routes.
type SkillsPort interface {
	PreviewSkillUpload(string, *multipart.FileHeader) (*skills.SkillUploadPreview, error)
	InstallSkillUploadCollection(string, string, *multipart.FileHeader, skills.SkillInstallRequest) (*skills.SkillUploadInstallResult, error)
	InstallGitHubSkill(string, skills.SkillGitHubInstallRequest) (*skills.SkillItem, error)
	Skills(string, skills.SkillListRequest) (*skills.SkillList, error)
	SkillLibraryCategories(string, string) (*skills.SkillLibraryCategoryList, error)
	CreateSkillLibraryCategory(*model.User, skills.SkillLibraryCategoryMutationRequest) (*skills.SkillLibraryCategory, error)
	DeleteSkillLibraryCategory(*model.User, string) error
	SkillPresets() ([]skills.SkillPreset, error)
	SkillRecommendations(string) (*skills.SkillRecommendationList, error)
	InstallSkillRecommendations(string, string, skills.SkillRecommendationInstallRequest) (*skills.SkillRecommendationInstallResult, error)
	AddedSkills(string) ([]skills.AddedSkillReference, error)
	SkillDetail(string, string) (*skills.SkillItem, error)
	SetSkillLibraryCategory(string, string, string) (*skills.SkillItem, error)
	SkillPackageFiles(string, string) ([]skills.SkillPackageFileItem, error)
	EditSkillPackageFiles(string, string, skills.SkillPackageEditRequest) (*skills.SkillPackageEditResult, error)
	SkillPackageFile(string, string, string) (*skills.SkillPackageFileContent, error)
	SkillPackageRawFile(string, string, string) ([]byte, string, string, error)
	SkillPackageBundle(string, string) (*skills.SkillPackageBundle, error)
	SearchSkillPackage(string, string, string) ([]skills.SkillFileSearchResult, error)
	SyncGitHubSkill(string, string) (*skills.SkillItem, error)
	CreateSkill(string, skills.SkillMutationRequest) (*skills.SkillItem, error)
	UpdateSkill(string, string, skills.SkillMutationRequest) (*skills.SkillItem, error)
	DeleteBuiltinSkill(*model.User, string) error
	DeleteSkill(string, string) error
	SetSkillAdded(string, string, bool) (*skills.SkillItem, error)
	SetSkillLiked(string, string, bool) (*skills.SkillItem, error)
	SetSkillAgentMode(string, string, string) (*skills.SkillItem, error)
}

// AdminSkillsPort keeps administrator authorization and audit inside the domain.
type AdminSkillsPort interface {
	AdminSkills(*model.User, skills.AdminSkillListRequest) (*skills.AdminSkillList, error)
	AdminSkillDetail(*model.User, string) (*skills.AdminSkillItem, error)
	AdminUpdateSkillInfo(*model.User, string, skills.AdminSkillInfoRequest) (*skills.AdminSkillItem, error)
	AdminSetSkillEnabled(*model.User, string, bool) (*skills.AdminSkillItem, error)
	AdminDeleteSkill(*model.User, string) error
	AdminSkillPackageFiles(*model.User, string) ([]skills.SkillPackageFileItem, error)
	AdminSkillPackageFile(*model.User, string, string) (*skills.SkillPackageFileContent, error)
	AdminSkillPackageRawFile(*model.User, string, string) ([]byte, string, string, error)
	AdminEditSkillPackageFiles(*model.User, string, skills.SkillPackageEditRequest) (*skills.AdminSkillPackageEditResult, error)
}
