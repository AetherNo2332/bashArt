package main

import (
	"encoding/json"
	"yingce/backend/internal/assets"
	libraryapp "yingce/backend/internal/assets/library/application"
	"yingce/backend/internal/handler"
	pluginapp "yingce/backend/internal/plugincenter/application"
	projectapp "yingce/backend/internal/project/application"
	timelineapp "yingce/backend/internal/timeline/application"

	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
	taskapp "yingce/backend/internal/task/application"
)

// handlerBoundaryAdapter converts transport JSON at the composition root.
// Service entry points retain authorization, billing and mutation ownership.
type handlerBoundaryAdapter struct{ *service.Service }

var (
	_ handler.SystemProxyPort      = handlerBoundaryAdapter{}
	_ handler.TaskWritePort        = handlerBoundaryAdapter{}
	_ handler.PluginManagementPort = handlerBoundaryAdapter{}
	_ handler.UserAssetLibraryPort = handlerBoundaryAdapter{}
	_ handler.ProjectCorePort      = handlerBoundaryAdapter{}
	_ handler.ProjectAssetPort     = handlerBoundaryAdapter{}
	_ handler.CharacterLibraryPort = handlerBoundaryAdapter{}
	_ handler.PluginAccessPort     = (*service.Service)(nil)
	_ handler.EaglePort            = (*step16EagleRuntime)(nil)
)

func handlerBoundaryJSON[T any](value T, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (a handlerBoundaryAdapter) SystemChannelModel(channelID, modelKey string) (*handler.SystemProxyModel, error) {
	value, err := a.Service.SystemChannelModel(channelID, modelKey)
	if err != nil || value == nil {
		return nil, err
	}
	return &handler.SystemProxyModel{Protocol: value.Protocol, Capability: value.Capability, BillingMode: value.BillingMode}, nil
}

func (a handlerBoundaryAdapter) SubmitTaskRaw(userID string, raw json.RawMessage, traceID, requestID string) (*model.Task, error) {
	if a.Service == nil || a.Service.TaskApplication == nil {
		return nil, taskapp.ErrUnavailable
	}
	var request taskapp.TaskIntent
	if err := decodeStep16TaskWire(raw, &request); err != nil {
		return nil, err
	}
	request.TraceID, request.RequestID = traceID, requestID
	return a.Service.TaskApplication.SubmitTask(userID, request, taskapp.SubmissionAuthority{})
}

func (a handlerBoundaryAdapter) AdminTextReplayStats(actor *model.User) (json.RawMessage, error) {
	return handlerBoundaryJSON(a.Service.AdminTextReplayStats(actor))
}

func (a handlerBoundaryAdapter) CreateTimelineRenderTaskRaw(userID string, raw json.RawMessage) (*model.Task, error) {
	if a.Service == nil {
		return nil, timelineapp.ErrUnavailable
	}
	var request timelineapp.TimelineRenderCreateRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		return nil, err
	}
	return a.Service.TimelineApplication.CreateTimelineRenderTask(userID, request)
}

func (a handlerBoundaryAdapter) PluginsRaw() (json.RawMessage, error) {
	if a.Service == nil {
		return nil, pluginapp.ErrUnavailable
	}
	return a.Service.PluginApplication.PluginsRaw()
}

func (a handlerBoundaryAdapter) PluginsForUserRaw(actor *model.User) (json.RawMessage, error) {
	if a.Service == nil {
		return nil, pluginapp.ErrUnavailable
	}
	return a.Service.PluginApplication.PluginsForUserRaw(actor)
}

func (a handlerBoundaryAdapter) PluginProviderCatalogRaw(scope, capability string, includeUnavailable bool) (json.RawMessage, error) {
	if a.Service == nil {
		return nil, pluginapp.ErrUnavailable
	}
	return a.Service.PluginApplication.PluginProviderCatalogRaw(scope, capability, includeUnavailable)
}

func (a handlerBoundaryAdapter) InstallPluginForAdminRaw(actor *model.User, data []byte, fileName string) (json.RawMessage, error) {
	if a.Service == nil {
		return nil, pluginapp.ErrUnavailable
	}
	return a.Service.PluginApplication.InstallPluginForAdminRaw(actor, data, fileName)
}

func (a handlerBoundaryAdapter) ProjectDetailRaw(userID, id string) (json.RawMessage, error) {
	return handlerBoundaryJSON(a.Service.ProjectDetail(userID, id))
}

func (a handlerBoundaryAdapter) BindProjectAssetImageRaw(userID, projectID, assetID string, request service.BindProjectAssetImageRequest) (json.RawMessage, error) {
	return handlerBoundaryJSON(a.Service.BindProjectAssetImage(userID, projectID, assetID, request))
}

func (a handlerBoundaryAdapter) ProjectAssetsPageRaw(userID, projectID string, page, pageSize int, category, mediaType, status string, folderID *string, query string) (json.RawMessage, error) {
	return handlerBoundaryJSON(a.Service.ProjectAssetsPage(userID, projectID, page, pageSize, category, mediaType, status, folderID, query))
}

func (a handlerBoundaryAdapter) FilterProjectAssetsRaw(userID, projectID string, filter service.ProjectAssetFilter) (json.RawMessage, error) {
	return handlerBoundaryJSON(a.Service.FilterProjectAssets(userID, projectID, filter))
}

func (a handlerBoundaryAdapter) CreateProjectCharacterRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	var request service.CreateProjectCharacterRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		return nil, err
	}
	return handlerBoundaryJSON(a.Service.CreateProjectCharacter(userID, projectID, request))
}

func (a handlerBoundaryAdapter) ProjectCharacterRaw(userID, projectID, assetID string) (json.RawMessage, error) {
	return handlerBoundaryJSON(a.Service.ProjectCharacter(userID, projectID, assetID))
}

func (a handlerBoundaryAdapter) UpdateProjectCharacterRaw(userID, projectID, assetID string, raw json.RawMessage) (json.RawMessage, error) {
	var request service.UpdateProjectCharacterRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		return nil, err
	}
	return handlerBoundaryJSON(a.Service.UpdateProjectCharacter(userID, projectID, assetID, request))
}

func (a handlerBoundaryAdapter) ReplaceProjectCharacterRepresentationsRaw(userID, projectID, assetID string, raw json.RawMessage) (json.RawMessage, error) {
	var request service.ReplaceCharacterRepresentationsRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		return nil, err
	}
	return handlerBoundaryJSON(a.Service.ReplaceProjectCharacterRepresentations(userID, projectID, assetID, request))
}

func (a handlerBoundaryAdapter) BindProjectCharacterVoiceRaw(userID, projectID, assetID string, request service.BindCharacterVoiceRequest) (json.RawMessage, error) {
	return handlerBoundaryJSON(a.Service.BindProjectCharacterVoice(userID, projectID, assetID, request))
}

func (a handlerBoundaryAdapter) UnbindProjectCharacterVoiceRaw(userID, projectID, assetID string) (json.RawMessage, error) {
	return handlerBoundaryJSON(a.Service.UnbindProjectCharacterVoice(userID, projectID, assetID))
}

func (a handlerBoundaryAdapter) LinkProjectAssetRaw(userID, projectID string, request service.LinkProjectAssetRequest) (json.RawMessage, error) {
	return handlerBoundaryJSON(a.Service.LinkProjectAsset(userID, projectID, request))
}

func (a handlerBoundaryAdapter) UpdateProjectAssetRaw(userID, projectID, assetID string, request service.UpdateProjectAssetRequest) (json.RawMessage, error) {
	return handlerBoundaryJSON(a.Service.UpdateProjectAsset(userID, projectID, assetID, request))
}

func (a handlerBoundaryAdapter) ListCharactersRaw(userID, query string, page, pageSize int, ids []string) (json.RawMessage, error) {
	return handlerBoundaryJSON(a.Service.ListCharacters(userID, query, page, pageSize, ids))
}

func (a handlerBoundaryAdapter) CreateCharacterRaw(userID string, raw json.RawMessage) (json.RawMessage, error) {
	var request service.CreateCharacterRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		return nil, err
	}
	return handlerBoundaryJSON(a.Service.CreateCharacter(userID, request))
}

func (a handlerBoundaryAdapter) CharacterRaw(userID, assetID string) (json.RawMessage, error) {
	return handlerBoundaryJSON(a.Service.Character(userID, assetID))
}

func (a handlerBoundaryAdapter) UpdateCharacterRaw(userID, assetID string, raw json.RawMessage) (json.RawMessage, error) {
	var request service.UpdateProjectCharacterRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		return nil, err
	}
	return handlerBoundaryJSON(a.Service.UpdateCharacter(userID, assetID, request))
}

func (a handlerBoundaryAdapter) ReplaceCharacterRepresentationsRaw(userID, assetID string, raw json.RawMessage) (json.RawMessage, error) {
	var request service.ReplaceCharacterRepresentationsRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		return nil, err
	}
	return handlerBoundaryJSON(a.Service.ReplaceCharacterRepresentations(userID, assetID, request))
}

func (a handlerBoundaryAdapter) BindCharacterVoiceRaw(userID, assetID string, request service.BindCharacterVoiceRequest) (json.RawMessage, error) {
	return handlerBoundaryJSON(a.Service.BindCharacterVoice(userID, assetID, request))
}

func (a handlerBoundaryAdapter) UnbindCharacterVoiceRaw(userID, assetID string) (json.RawMessage, error) {
	return handlerBoundaryJSON(a.Service.UnbindCharacterVoice(userID, assetID))
}

func (a handlerBoundaryAdapter) CreateProject(userID string, req service.CreateProjectRequest) (model.Project, error) {
	if a.Service == nil || a.ProjectRuntime == nil {
		return model.Project{}, projectapp.ErrUnavailable
	}
	return a.ProjectRuntime.CreateProject(userID, req)
}

// This transport's existing typed port is decoded only here; the domain exports Raw.
func (a handlerBoundaryAdapter) UserAssetsPage(user string, page, size int, filter assets.UserAssetPageFilter) (assets.UserAssetPage, error) {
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
