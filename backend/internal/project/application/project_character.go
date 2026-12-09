package application

import (
	"encoding/json"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	projectmod "yingce/backend/internal/project"
)

type CreateProjectCharacterRequest struct {
	Name       string          `json:"name"`
	Definition json.RawMessage `json:"definition"`
}

type CreateCharacterRequest struct {
	Name            string                         `json:"name"`
	Definition      json.RawMessage                `json:"definition"`
	ImageResourceID string                         `json:"imageResourceId"`
	Representations []CharacterRepresentationInput `json:"representations,omitempty"`
	AudioResourceID string                         `json:"audioResourceId"`
	VoiceName       string                         `json:"voiceName"`
	Instructions    string                         `json:"instructions"`
}

type CharacterAssetSummary struct {
	Asset     ProjectAssetSummary  `json:"asset"`
	Character CharacterCardSummary `json:"character"`
}

type UpdateProjectCharacterRequest struct {
	Name       string          `json:"name"`
	Definition json.RawMessage `json:"definition"`
}

type CharacterRepresentationInput struct {
	Role       string          `json:"role"`
	ResourceID string          `json:"resourceId"`
	Metadata   json.RawMessage `json:"metadata"`
}

type ReplaceCharacterRepresentationsRequest struct {
	Representations []CharacterRepresentationInput `json:"representations"`
}

type BindCharacterVoiceRequest struct {
	VoiceProfileID   string `json:"voiceProfileId"`
	SampleResourceID string `json:"sampleResourceId"`
	VoiceName        string `json:"voiceName"`
	Instructions     string `json:"instructions"`
}

type CharacterRepresentationSummary struct {
	ID             string `json:"id"`
	ResourceID     string `json:"resourceId"`
	MediaType      string `json:"mediaType"`
	Role           string `json:"role"`
	SourceNodeID   string `json:"sourceNodeId,omitempty"`
	SourceCanvasID string `json:"sourceCanvasId,omitempty"`
	ReusedFromRole string `json:"reusedFromRole,omitempty"`
}

type VoiceProfileSummary struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Provider         string   `json:"provider"`
	VoiceKey         string   `json:"voiceKey"`
	Language         string   `json:"language"`
	Timbre           string   `json:"timbre"`
	SampleResourceID string   `json:"sampleResourceId,omitempty"`
	CompatibleModels []string `json:"compatibleModels"`
	Status           string   `json:"status"`
}

type CharacterVoiceSummary struct {
	Profile      VoiceProfileSummary `json:"profile"`
	Instructions string              `json:"instructions"`
}

type characterTurnaroundTaskInput struct {
	Metadata struct {
		Operation        string `json:"operation"`
		CharacterAssetID string `json:"characterAssetId"`
	} `json:"metadata"`
}

type characterTurnaroundTaskResult struct {
	Images []struct {
		ResourceID string `json:"resourceId"`
	} `json:"images"`
}

type CharacterCardSummary struct {
	VersionID       string                           `json:"versionId"`
	Version         int                              `json:"version"`
	Definition      json.RawMessage                  `json:"definition"`
	Representations []CharacterRepresentationSummary `json:"representations"`
	Voice           *CharacterVoiceSummary           `json:"voice,omitempty"`
	VisualStatus    string                           `json:"visualStatus"`
	VoiceStatus     string                           `json:"voiceStatus"`
}

type ProjectCharacterDetail struct {
	Asset     ProjectAssetSummary  `json:"asset"`
	Character CharacterCardSummary `json:"character"`
}

var builtinVoiceNames = []string{"alloy", "ash", "ballad", "coral", "echo", "fable", "nova", "onyx", "sage", "shimmer", "verse", "marin", "cedar"}

func (s *Runtime) ListVoiceProfiles(userID string) ([]VoiceProfileSummary, error) {
	now := time.Now()
	profiles := make([]model.VoiceProfile, 0, len(builtinVoiceNames))
	for _, key := range builtinVoiceNames {
		profiles = append(profiles, model.VoiceProfile{
			ID: kernel.NewID(), UserID: userID, Name: strings.ToUpper(key[:1]) + key[1:], Provider: "openai_compatible", VoiceKey: key,
			Language: "多语言", CompatibleModelsJSON: "[]", Status: "active", CreatedAt: now, UpdatedAt: now,
		})
	}
	if err := s.store.EnsureVoiceProfiles(profiles); err != nil {
		return nil, err
	}
	stored, err := s.store.VoiceProfiles(userID)
	if err != nil {
		return nil, err
	}
	result := make([]VoiceProfileSummary, 0, len(stored))
	for _, profile := range stored {
		result = append(result, voiceProfileSummary(profile))
	}
	return result, nil
}

type CharacterListPage struct {
	Characters []CharacterAssetSummary `json:"characters"`
	Page       int                     `json:"page"`
	PageSize   int                     `json:"pageSize"`
	Total      int64                   `json:"total"`
	HasMore    bool                    `json:"hasMore"`
}

func (s *Runtime) ListCharacters(userID string, query string, page int, pageSize int, ids []string) (CharacterListPage, error) {
	var assets []model.Asset
	var total int64
	var err error
	if len(ids) > 0 {
		assets, err = s.store.UserCharacterAssetsByIDs(userID, ids)
		total = int64(len(assets))
		page, pageSize = 1, len(assets)
	} else {
		assets, total, err = s.store.UserCharacterAssetsPage(userID, query, page, pageSize)
		pageSize = normalizeCharacterPageSize(pageSize)
		if page < 1 {
			page = 1
		}
	}
	if err != nil {
		return CharacterListPage{}, err
	}
	result := make([]CharacterAssetSummary, 0, len(assets))
	for index := range assets {
		detail, detailErr := s.characterAssetDetail(userID, &assets[index])
		if detailErr != nil {
			return CharacterListPage{}, detailErr
		}
		result = append(result, detail)
	}
	if pageSize < 1 {
		pageSize = len(result)
	}
	return CharacterListPage{Characters: result, Page: page, PageSize: pageSize, Total: total, HasMore: int64(page*pageSize) < total}, nil
}

func normalizeCharacterPageSize(pageSize int) int {
	if pageSize < 1 || pageSize > 48 {
		return 12
	}
	return pageSize
}

func (s *Runtime) Character(userID string, assetID string) (CharacterAssetSummary, error) {
	asset, err := s.store.UserCharacterAsset(userID, strings.TrimSpace(assetID))
	if err != nil {
		return CharacterAssetSummary{}, err
	}
	return s.characterAssetDetail(userID, asset)
}

func (s *Runtime) CreateCharacter(userID string, req CreateCharacterRequest) (CharacterAssetSummary, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return CharacterAssetSummary{}, kernel.BadAuthRequest("角色名称不能为空")
	}
	definition, err := normalizedCharacterDefinition(req.Definition)
	if err != nil {
		return CharacterAssetSummary{}, kernel.BadAuthRequest(err.Error())
	}
	now := time.Now()
	assetID, versionID := kernel.NewID(), kernel.NewID()
	payload, err := projectmod.CharacterAssetPayload(assetID, versionID, name, definition, now, now)
	if err != nil {
		return CharacterAssetSummary{}, err
	}
	asset := model.Asset{ID: assetID, UserID: userID, Kind: "entity", Category: model.AssetCategoryCharacter, Status: model.AssetVersionStatusConfirmed, PrimaryVersionID: versionID, Title: name, PayloadJSON: payload, CreatedAt: now, UpdatedAt: now}
	version := model.AssetVersion{ID: versionID, AssetID: assetID, Version: 1, Status: model.AssetVersionStatusConfirmed, DefinitionJSON: string(definition), CreatedAt: now, UpdatedAt: now}
	if req.ImageResourceID != "" && len(req.Representations) > 0 {
		return CharacterAssetSummary{}, kernel.BadAuthRequest("imageResourceId 与 representations 不能同时提供")
	}
	var representations []model.AssetRepresentation
	if len(req.Representations) > 0 {
		representations, err = s.characterRepresentationsForInputs(userID, req.Representations, kernel.NewID(), now)
	} else {
		representations, err = s.characterRepresentationsForResources(userID, kernel.NewID(), req.ImageResourceID, now)
	}
	if err != nil {
		return CharacterAssetSummary{}, err
	}
	voice, err := s.characterVoiceForResource(userID, req.AudioResourceID, req.VoiceName, req.Instructions, now)
	if err != nil {
		return CharacterAssetSummary{}, err
	}
	// 形象与声音绑定挂在首个版本上；漏设版本 ID 会让新卡读回来显示"形象缺失 / 声音未绑定"。
	for index := range representations {
		representations[index].AssetVersionID = versionID
	}
	if voice != nil {
		voice.AssetVersionID = versionID
	}
	if err := s.store.CreateUserCharacter(&asset, &version, representations, voice); err != nil {
		return CharacterAssetSummary{}, err
	}
	return s.characterAssetDetail(userID, &asset)
}

func (s *Runtime) UpdateCharacter(userID string, assetID string, req UpdateProjectCharacterRequest) (CharacterAssetSummary, error) {
	asset, err := s.store.UserCharacterAsset(userID, strings.TrimSpace(assetID))
	if err != nil {
		return CharacterAssetSummary{}, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return CharacterAssetSummary{}, kernel.BadAuthRequest("角色名称不能为空")
	}
	definition, err := normalizedCharacterDefinition(req.Definition)
	if err != nil {
		return CharacterAssetSummary{}, kernel.BadAuthRequest(err.Error())
	}
	if _, err := s.createNextCharacterVersion("", asset, name, string(definition), nil, nil, false); err != nil {
		return CharacterAssetSummary{}, err
	}
	return s.Character(userID, asset.ID)
}

func (s *Runtime) ReplaceCharacterRepresentations(userID string, assetID string, req ReplaceCharacterRepresentationsRequest) (CharacterAssetSummary, error) {
	asset, err := s.store.UserCharacterAsset(userID, strings.TrimSpace(assetID))
	if err != nil {
		return CharacterAssetSummary{}, err
	}
	representations, err := s.characterRepresentationsForInputs(userID, req.Representations, kernel.NewID(), time.Now())
	if err != nil {
		return CharacterAssetSummary{}, err
	}
	if _, err := s.createNextCharacterVersion("", asset, asset.Title, "", representations, nil, false); err != nil {
		return CharacterAssetSummary{}, err
	}
	return s.Character(userID, asset.ID)
}

func (s *Runtime) BindCharacterVoice(userID string, assetID string, req BindCharacterVoiceRequest) (CharacterAssetSummary, error) {
	asset, err := s.store.UserCharacterAsset(userID, strings.TrimSpace(assetID))
	if err != nil {
		return CharacterAssetSummary{}, err
	}
	voice, err := s.characterVoiceForResource(userID, req.SampleResourceID, req.VoiceName, req.Instructions, time.Now())
	if err != nil {
		return CharacterAssetSummary{}, err
	}
	if voice == nil {
		voice, err = s.characterVoiceForProfile(userID, req.VoiceProfileID, req.Instructions, time.Now())
		if err != nil {
			return CharacterAssetSummary{}, err
		}
	}
	if _, err := s.createNextCharacterVersion("", asset, asset.Title, "", nil, voice, false); err != nil {
		return CharacterAssetSummary{}, err
	}
	return s.Character(userID, asset.ID)
}

func (s *Runtime) UnbindCharacterVoice(userID string, assetID string) (CharacterAssetSummary, error) {
	asset, err := s.store.UserCharacterAsset(userID, strings.TrimSpace(assetID))
	if err != nil {
		return CharacterAssetSummary{}, err
	}
	if _, err := s.createNextCharacterVersion("", asset, asset.Title, "", nil, nil, true); err != nil {
		return CharacterAssetSummary{}, err
	}
	return s.Character(userID, asset.ID)
}

func (s *Runtime) CreateProjectCharacter(userID string, projectID string, req CreateProjectCharacterRequest) (ProjectCharacterDetail, error) {
	if _, err := s.store.ProjectForUser(userID, projectID); err != nil {
		return ProjectCharacterDetail{}, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return ProjectCharacterDetail{}, kernel.BadAuthRequest("角色名称不能为空")
	}
	definition, err := normalizedCharacterDefinition(req.Definition)
	if err != nil {
		return ProjectCharacterDetail{}, kernel.BadAuthRequest(err.Error())
	}
	now := time.Now()
	assetID := kernel.NewID()
	versionID := kernel.NewID()
	payload, err := projectmod.CharacterAssetPayload(assetID, versionID, name, definition, now, now)
	if err != nil {
		return ProjectCharacterDetail{}, err
	}
	asset := model.Asset{ID: assetID, UserID: userID, Kind: "entity", Category: model.AssetCategoryCharacter, Status: model.AssetVersionStatusConfirmed, PrimaryVersionID: versionID, Title: name, PayloadJSON: payload, CreatedAt: now, UpdatedAt: now}
	version := model.AssetVersion{ID: versionID, AssetID: assetID, Version: 1, Status: model.AssetVersionStatusConfirmed, DefinitionJSON: string(definition), CreatedAt: now, UpdatedAt: now}
	folderID, err := s.resolveProjectAssetFolderID(projectID, nil)
	if err != nil {
		return ProjectCharacterDetail{}, err
	}
	position, err := s.store.NextProjectAssetPosition(projectID, folderID)
	if err != nil {
		return ProjectCharacterDetail{}, err
	}
	link := model.ProjectAssetLink{ID: kernel.NewID(), ProjectID: projectID, AssetID: assetID, FolderID: folderID, Position: position, CreatedAt: now}
	if err := s.store.CreateProjectCharacter(projectID, &asset, &version, &link); err != nil {
		return ProjectCharacterDetail{}, err
	}
	return s.projectCharacterDetail(userID, projectID, &asset)
}

func (s *Runtime) ProjectCharacter(userID string, projectID string, assetID string) (ProjectCharacterDetail, error) {
	asset, err := s.store.ProjectCharacterAsset(userID, projectID, strings.TrimSpace(assetID))
	if err != nil || asset == nil {
		if err != nil {
			return ProjectCharacterDetail{}, err
		}
		return ProjectCharacterDetail{}, kernel.BadAuthRequest("角色资产不可用")
	}
	return s.projectCharacterDetail(userID, projectID, asset)
}
