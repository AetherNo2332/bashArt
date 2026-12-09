package handler

import (
	"encoding/json"
	libraryapp "yingce/backend/internal/assets/library/application"
	pluginapp "yingce/backend/internal/plugincenter/application"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
	projectapp "yingce/backend/internal/project/application"
	"yingce/backend/internal/service"
	taskapp "yingce/backend/internal/task/application"
	timelineapp "yingce/backend/internal/timeline/application"
)

// Tests exercise the same service entry points through the new JSON boundary.
// No authorization, catalog, billing or mutation rules are reproduced here.
type boundaryTestAdapter struct{ *service.Service }

func (a boundaryTestAdapter) CreateProject(userID string, req service.CreateProjectRequest) (model.Project, error) {
	if a.Service == nil || a.ProjectRuntime == nil {
		return model.Project{}, projectapp.ErrUnavailable
	}
	return a.ProjectRuntime.CreateProject(userID, req)
}

var (
	_ SystemProxyPort      = boundaryTestAdapter{}
	_ TaskWritePort        = boundaryTestAdapter{}
	_ PluginManagementPort = boundaryTestAdapter{}
	_ ProjectCorePort      = boundaryTestAdapter{}
	_ ProjectAssetPort     = boundaryTestAdapter{}
	_ CharacterLibraryPort = boundaryTestAdapter{}
	_ PluginAccessPort     = (*service.Service)(nil)
	_ EaglePort            = (*step16TestEagleRuntime)(nil)
)

func boundaryTestJSON[T any](value T, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (a boundaryTestAdapter) SystemChannelModel(channelID, modelKey string) (*SystemProxyModel, error) {
	value, err := a.Service.SystemChannelModel(channelID, modelKey)
	if err != nil || value == nil {
		return nil, err
	}
	return &SystemProxyModel{Protocol: value.Protocol, Capability: value.Capability, BillingMode: value.BillingMode}, nil
}

func (a boundaryTestAdapter) SubmitTaskRaw(userID string, raw json.RawMessage, traceID, requestID string) (*model.Task, error) {
	if a.Service == nil || a.Service.TaskApplication == nil {
		return nil, taskapp.ErrUnavailable
	}
	var request taskapp.TaskIntent
	if err := json.Unmarshal(raw, &request); err != nil {
		return nil, err
	}
	request.TraceID, request.RequestID = traceID, requestID
	return a.Service.TaskApplication.SubmitTask(userID, request, taskapp.SubmissionAuthority{})
}

func (a boundaryTestAdapter) AdminTextReplayStats(actor *model.User) (json.RawMessage, error) {
	return boundaryTestJSON(a.Service.AdminTextReplayStats(actor))
}

func (a boundaryTestAdapter) CreateTimelineRenderTaskRaw(userID string, raw json.RawMessage) (*model.Task, error) {
	if a.Service == nil {
		return nil, timelineapp.ErrUnavailable
	}
	var request timelineapp.TimelineRenderCreateRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		return nil, err
	}
	return a.Service.TimelineApplication.CreateTimelineRenderTask(userID, request)
}

func (a boundaryTestAdapter) PluginsRaw() (json.RawMessage, error) {
	if a.Service == nil {
		return nil, pluginapp.ErrUnavailable
	}
	return a.Service.PluginApplication.PluginsRaw()
}

func (a boundaryTestAdapter) PluginsForUserRaw(actor *model.User) (json.RawMessage, error) {
	if a.Service == nil {
		return nil, pluginapp.ErrUnavailable
	}
	return a.Service.PluginApplication.PluginsForUserRaw(actor)
}

func (a boundaryTestAdapter) PluginProviderCatalogRaw(scope, capability string, includeUnavailable bool) (json.RawMessage, error) {
	if a.Service == nil {
		return nil, pluginapp.ErrUnavailable
	}
	return a.Service.PluginApplication.PluginProviderCatalogRaw(scope, capability, includeUnavailable)
}

func (a boundaryTestAdapter) InstallPluginForAdminRaw(actor *model.User, data []byte, fileName string) (json.RawMessage, error) {
	if a.Service == nil {
		return nil, pluginapp.ErrUnavailable
	}
	return a.Service.PluginApplication.InstallPluginForAdminRaw(actor, data, fileName)
}

func (a boundaryTestAdapter) ProjectDetailRaw(userID, id string) (json.RawMessage, error) {
	return boundaryTestJSON(a.Service.ProjectDetail(userID, id))
}

func (a boundaryTestAdapter) BindProjectAssetImageRaw(userID, projectID, assetID string, request service.BindProjectAssetImageRequest) (json.RawMessage, error) {
	return boundaryTestJSON(a.Service.BindProjectAssetImage(userID, projectID, assetID, request))
}

func (a boundaryTestAdapter) ProjectAssetsPageRaw(userID, projectID string, page, pageSize int, category, mediaType, status string, folderID *string, query string) (json.RawMessage, error) {
	return boundaryTestJSON(a.Service.ProjectAssetsPage(userID, projectID, page, pageSize, category, mediaType, status, folderID, query))
}

func (a boundaryTestAdapter) FilterProjectAssetsRaw(userID, projectID string, filter service.ProjectAssetFilter) (json.RawMessage, error) {
	return boundaryTestJSON(a.Service.FilterProjectAssets(userID, projectID, filter))
}

func (a boundaryTestAdapter) CreateProjectCharacterRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	var request service.CreateProjectCharacterRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		return nil, err
	}
	return boundaryTestJSON(a.Service.CreateProjectCharacter(userID, projectID, request))
}

func (a boundaryTestAdapter) ProjectCharacterRaw(userID, projectID, assetID string) (json.RawMessage, error) {
	return boundaryTestJSON(a.Service.ProjectCharacter(userID, projectID, assetID))
}

func (a boundaryTestAdapter) UpdateProjectCharacterRaw(userID, projectID, assetID string, raw json.RawMessage) (json.RawMessage, error) {
	var request service.UpdateProjectCharacterRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		return nil, err
	}
	return boundaryTestJSON(a.Service.UpdateProjectCharacter(userID, projectID, assetID, request))
}

func (a boundaryTestAdapter) ReplaceProjectCharacterRepresentationsRaw(userID, projectID, assetID string, raw json.RawMessage) (json.RawMessage, error) {
	var request service.ReplaceCharacterRepresentationsRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		return nil, err
	}
	return boundaryTestJSON(a.Service.ReplaceProjectCharacterRepresentations(userID, projectID, assetID, request))
}

func (a boundaryTestAdapter) BindProjectCharacterVoiceRaw(userID, projectID, assetID string, request service.BindCharacterVoiceRequest) (json.RawMessage, error) {
	return boundaryTestJSON(a.Service.BindProjectCharacterVoice(userID, projectID, assetID, request))
}

func (a boundaryTestAdapter) UnbindProjectCharacterVoiceRaw(userID, projectID, assetID string) (json.RawMessage, error) {
	return boundaryTestJSON(a.Service.UnbindProjectCharacterVoice(userID, projectID, assetID))
}

func (a boundaryTestAdapter) LinkProjectAssetRaw(userID, projectID string, request service.LinkProjectAssetRequest) (json.RawMessage, error) {
	return boundaryTestJSON(a.Service.LinkProjectAsset(userID, projectID, request))
}

func (a boundaryTestAdapter) UpdateProjectAssetRaw(userID, projectID, assetID string, request service.UpdateProjectAssetRequest) (json.RawMessage, error) {
	return boundaryTestJSON(a.Service.UpdateProjectAsset(userID, projectID, assetID, request))
}

func (a boundaryTestAdapter) ListCharactersRaw(userID, query string, page, pageSize int, ids []string) (json.RawMessage, error) {
	return boundaryTestJSON(a.Service.ListCharacters(userID, query, page, pageSize, ids))
}

func (a boundaryTestAdapter) CreateCharacterRaw(userID string, raw json.RawMessage) (json.RawMessage, error) {
	var request service.CreateCharacterRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		return nil, err
	}
	return boundaryTestJSON(a.Service.CreateCharacter(userID, request))
}

func (a boundaryTestAdapter) CharacterRaw(userID, assetID string) (json.RawMessage, error) {
	return boundaryTestJSON(a.Service.Character(userID, assetID))
}

func (a boundaryTestAdapter) UpdateCharacterRaw(userID, assetID string, raw json.RawMessage) (json.RawMessage, error) {
	var request service.UpdateProjectCharacterRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		return nil, err
	}
	return boundaryTestJSON(a.Service.UpdateCharacter(userID, assetID, request))
}

func (a boundaryTestAdapter) ReplaceCharacterRepresentationsRaw(userID, assetID string, raw json.RawMessage) (json.RawMessage, error) {
	var request service.ReplaceCharacterRepresentationsRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		return nil, err
	}
	return boundaryTestJSON(a.Service.ReplaceCharacterRepresentations(userID, assetID, request))
}

func (a boundaryTestAdapter) BindCharacterVoiceRaw(userID, assetID string, request service.BindCharacterVoiceRequest) (json.RawMessage, error) {
	return boundaryTestJSON(a.Service.BindCharacterVoice(userID, assetID, request))
}

func (a boundaryTestAdapter) UnbindCharacterVoiceRaw(userID, assetID string) (json.RawMessage, error) {
	return boundaryTestJSON(a.Service.UnbindCharacterVoice(userID, assetID))
}

func testTaskWritePorts(svc *service.Service) TaskWritePorts {
	return TaskWritePorts{Identity: svc, Tasks: boundaryTestAdapter{Service: svc}}
}

func testAdminRoutes(svc *service.Service) []RouteRegistrar {
	return []RouteRegistrar{
		func(r *gin.RouterGroup) { registerAdminUserRoutes(r, testStep14HTTPPorts(svc).Users) },
		func(r *gin.RouterGroup) { registerAdminUserGroupRoutes(r, testStep14HTTPPorts(svc).UserGroups) },
		func(r *gin.RouterGroup) { registerAdminChannelRoutes(r, testStep14HTTPPorts(svc).Channels) },
		func(r *gin.RouterGroup) { registerAdminSettingRoutes(r, testStep14HTTPPorts(svc).Settings) },
		func(r *gin.RouterGroup) { registerAdminAPILogRoutes(r, testStep14HTTPPorts(svc).APILogs) },
		func(r *gin.RouterGroup) { registerAdminLoginLogRoutes(r, testStep14HTTPPorts(svc).LoginLogs) },
		func(r *gin.RouterGroup) { registerEmailRoutes(r, testStep14HTTPPorts(svc).Email) },
	}
}

func (a boundaryTestAdapter) UserAssetsPage(user string, page, size int, filter assets.UserAssetPageFilter) (assets.UserAssetPage, error) {
	if a.Service == nil {
		return assets.UserAssetPage{}, libraryapp.ErrUnavailable
	}
	raw, err := a.Service.LibraryApplication.UserAssetsPageRaw(user, page, size, filter)
	if err != nil {
		return assets.UserAssetPage{}, err
	}
	var result assets.UserAssetPage
	err = json.Unmarshal(raw, &result)
	return result, err
}
