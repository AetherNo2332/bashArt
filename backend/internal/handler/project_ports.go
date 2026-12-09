package handler

import (
	"encoding/json"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/model"
	projectmod "yingce/backend/internal/project"
	"yingce/backend/internal/service"
)

type RouteRegistrar func(*gin.RouterGroup)

type ProjectCorePort interface {
	ListProjects(string) ([]service.ProjectSummary, error)
	ListProjectsPage(string, int, int) (service.ProjectListPage, error)
	CreateProject(string, service.CreateProjectRequest) (model.Project, error)
	ProjectDetailRaw(string, string) (json.RawMessage, error)
	ProjectCore(string, string) (service.ProjectCore, error)
	ProjectOverview(string, string) (service.ProjectOverview, error)
	UpdateProject(string, string, service.UpdateProjectRequest) (model.Project, error)
	DeleteProject(string, string) error
}

type ProjectAssetPort interface {
	BindProjectAssetImageRaw(string, string, string, service.BindProjectAssetImageRequest) (json.RawMessage, error)
	ProjectAssetsPageRaw(string, string, int, int, string, string, string, *string, string) (json.RawMessage, error)
	FilterProjectAssetsRaw(string, string, service.ProjectAssetFilter) (json.RawMessage, error)
	ProjectAssetFolders(string, string) ([]model.ProjectAssetFolder, error)
	CreateProjectAssetFolder(string, string, projectmod.CreateAssetFolderInput) (model.ProjectAssetFolder, error)
	UpdateProjectAssetFolder(string, string, string, projectmod.UpdateAssetFolderInput) (model.ProjectAssetFolder, error)
	DeleteProjectAssetFolder(string, string, string) error
	CreateProjectCharacterRaw(string, string, json.RawMessage) (json.RawMessage, error)
	ProjectCharacterRaw(string, string, string) (json.RawMessage, error)
	UpdateProjectCharacterRaw(string, string, string, json.RawMessage) (json.RawMessage, error)
	ReplaceProjectCharacterRepresentationsRaw(string, string, string, json.RawMessage) (json.RawMessage, error)
	BindProjectCharacterVoiceRaw(string, string, string, service.BindCharacterVoiceRequest) (json.RawMessage, error)
	UnbindProjectCharacterVoiceRaw(string, string, string) (json.RawMessage, error)
	LinkProjectAssetRaw(string, string, service.LinkProjectAssetRequest) (json.RawMessage, error)
	UnlinkProjectAsset(string, string, string) error
	UpdateProjectAssetRaw(string, string, string, service.UpdateProjectAssetRequest) (json.RawMessage, error)
	CreateProjectAssetVersion(string, string, string, service.CreateAssetVersionRequest) (model.AssetVersion, error)
}

type CharacterLibraryPort interface {
	ListVoiceProfiles(string) ([]service.VoiceProfileSummary, error)
	ListCharactersRaw(string, string, int, int, []string) (json.RawMessage, error)
	CreateCharacterRaw(string, json.RawMessage) (json.RawMessage, error)
	CharacterRaw(string, string) (json.RawMessage, error)
	UpdateCharacterRaw(string, string, json.RawMessage) (json.RawMessage, error)
	ReplaceCharacterRepresentationsRaw(string, string, json.RawMessage) (json.RawMessage, error)
	BindCharacterVoiceRaw(string, string, service.BindCharacterVoiceRequest) (json.RawMessage, error)
	UnbindCharacterVoiceRaw(string, string) (json.RawMessage, error)
}

type ProjectPorts struct {
	Identity  CurrentUserReader
	Core      ProjectCorePort
	Assets    ProjectAssetPort
	Units     RouteRegistrar
	Workflows RouteRegistrar
	Drama     RouteRegistrar
}

type LibraryPorts struct {
	Identity CurrentUserReader
	Library  CharacterLibraryPort
}
