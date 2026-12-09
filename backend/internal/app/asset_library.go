package app

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
	projectapplication "yingce/backend/internal/project/application"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

type UserAssetPage = assets.UserAssetPage

type UserAssetPageFilter = assets.UserAssetPageFilter

type CreateAssetFolderRequest = assets.CreateAssetFolderRequest

type UpdateAssetFolderRequest = assets.UpdateAssetFolderRequest

type MoveUserAssetsRequest = assets.MoveUserAssetsRequest

func (s *Service) UserAssetsPage(userID string, page int, pageSize int, filter UserAssetPageFilter) (UserAssetPage, error) {
	page, pageSize = projectapplication.NormalizeProjectPage(page, pageSize, assets.MaxAssetPageSize)
	repoFilter := repository.UserAssetPageFilter{
		Kind: filter.Kind, Category: filter.Category, FolderID: filter.FolderID,
		Uncategorized: filter.Uncategorized, Status: filter.Status, Query: filter.Query,
	}
	assetsPage, total, err := s.repo.UserAssetsPage(userID, page, pageSize, repoFilter)
	if err != nil {
		return UserAssetPage{}, err
	}
	rawAssets := make([]json.RawMessage, 0, len(assetsPage))
	for _, asset := range assetsPage {
		payload := clientAssetListPayload(asset)
		if len(payload) == 0 {
			continue
		}
		if asset.Kind == "entity" && asset.Category == model.AssetCategoryCharacter {
			payload = s.characterAssetListPayload(userID, asset, payload)
		}
		rawAssets = append(rawAssets, payload)
	}
	kindRows, categoryRows, folderRows, err := s.repo.UserAssetFacets(userID, filter.Status)
	if err != nil {
		return UserAssetPage{}, err
	}
	hasMore := assets.PageHasMore(total, page, pageSize)
	return UserAssetPage{
		Assets: rawAssets, KindCounts: assetFacetMap(kindRows), CategoryCounts: assetFacetMap(categoryRows), FolderCounts: assetFacetMap(folderRows),
		Page: page, PageSize: pageSize, Total: total, HasMore: hasMore,
	}, nil
}

// characterAssetListPayload 给素材库里的角色卡补上当前版本的形象与声音。
// 角色资产的 payload 只存设定，形象/声音在版本表里；不补的话列表卡片和档案只能显示空图标。
// 只下发 resource: 存储键，展示时由前端换取授权地址，不经后端中转字节。
func (s *Service) characterAssetListPayload(userID string, asset model.Asset, raw json.RawMessage) json.RawMessage {
	card, err := s.ProjectRuntime.CharacterCard(userID, &asset)
	if err != nil {
		return raw
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil || payload == nil {
		return raw
	}
	data, _ := payload["data"].(map[string]any)
	if data == nil {
		data = map[string]any{}
	}
	data["definition"] = card.Definition
	data["version"] = card.Version
	data["visualStatus"], data["voiceStatus"] = card.VisualStatus, card.VoiceStatus
	if cover := characterCoverResourceID(card); cover != "" {
		data["coverStorageKey"] = "resource:" + cover
	}
	if card.Voice != nil {
		data["voiceName"] = card.Voice.Profile.Name
		if card.Voice.Profile.SampleResourceID != "" {
			data["voiceSampleStorageKey"] = "resource:" + card.Voice.Profile.SampleResourceID
		}
	}
	payload["data"] = data
	encoded, err := json.Marshal(payload)
	if err != nil {
		return raw
	}
	return encoded
}

func characterCoverResourceID(card projectapplication.CharacterCardSummary) string {
	for _, role := range []string{"turnaround_sheet", "primary", "front"} {
		for _, representation := range card.Representations {
			if representation.Role == role && representation.ResourceID != "" {
				return representation.ResourceID
			}
		}
	}
	return ""
}

func assetFacetMap(rows []repository.UserAssetFacetRow) map[string]int64 {
	result := make(map[string]int64, len(rows))
	for _, row := range rows {
		result[row.Key] = row.Count
	}
	return result
}

func (s *Service) AssetFolders(userID string) ([]model.AssetFolder, error) {
	return s.repo.AssetFolders(userID)
}

func (s *Service) CreateAssetFolder(userID string, req CreateAssetFolderRequest) (model.AssetFolder, error) {
	name, nameKey, err := normalizeAssetFolderName(req.Name)
	if err != nil {
		return model.AssetFolder{}, err
	}
	exists, err := s.repo.AssetFolderNameExists(userID, nameKey, "")
	if err != nil {
		return model.AssetFolder{}, err
	}
	if exists {
		return model.AssetFolder{}, BadAuthRequest("已存在同名素材分类")
	}
	position, err := s.repo.NextAssetFolderPosition(userID)
	if err != nil {
		return model.AssetFolder{}, err
	}
	now := time.Now().UTC()
	folder := model.AssetFolder{ID: newID(), UserID: userID, Name: name, NameKey: nameKey, Position: position, CreatedAt: now, UpdatedAt: now}
	if err := s.repo.CreateAssetFolder(&folder); err != nil {
		return model.AssetFolder{}, err
	}
	return folder, nil
}

func (s *Service) UpdateAssetFolder(userID string, folderID string, req UpdateAssetFolderRequest) (model.AssetFolder, error) {
	folder, err := s.repo.AssetFolderForUser(userID, strings.TrimSpace(folderID))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return model.AssetFolder{}, BadAuthRequest("素材分类不存在")
		}
		return model.AssetFolder{}, err
	}
	name, nameKey, err := normalizeAssetFolderName(req.Name)
	if err != nil {
		return model.AssetFolder{}, err
	}
	exists, err := s.repo.AssetFolderNameExists(userID, nameKey, folder.ID)
	if err != nil {
		return model.AssetFolder{}, err
	}
	if exists {
		return model.AssetFolder{}, BadAuthRequest("已存在同名素材分类")
	}
	folder.Name = name
	folder.NameKey = nameKey
	folder.UpdatedAt = time.Now().UTC()
	if err := s.repo.UpdateAssetFolder(folder); err != nil {
		return model.AssetFolder{}, err
	}
	return *folder, nil
}

func (s *Service) DeleteAssetFolder(userID string, folderID string) error {
	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	err := s.repo.DeleteAssetFolder(userID, strings.TrimSpace(folderID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return BadAuthRequest("素材分类不存在")
	}
	return err
}

func (s *Service) MoveUserAssetsToFolder(userID string, req MoveUserAssetsRequest) error {
	ids := uniqueNonemptyStrings(req.AssetIDs)
	if len(ids) == 0 {
		return BadAuthRequest("请选择要移动的素材")
	}
	if len(ids) > 200 {
		return BadAuthRequest("一次最多移动 200 个素材")
	}
	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	folderID := strings.TrimSpace(req.FolderID)
	if folderID != "" {
		if _, err := s.repo.AssetFolderForUser(userID, folderID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return BadAuthRequest("目标素材分类不存在")
			}
			return err
		}
	}
	if err := s.repo.MoveUserAssetsToFolder(userID, ids, folderID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return BadAuthRequest("部分素材不存在或不属于当前用户")
		}
		return err
	}
	return nil
}

func normalizeAssetFolderName(value string) (string, string, error) {
	return assets.NormalizeAssetFolderName(value)
}

func uniqueNonemptyStrings(values []string) []string {
	return assets.UniqueNonemptyStrings(values)
}

var (
	clientAssetPayload         = canvas.ClientAssetPayload
	clientAssetListPayload     = canvas.ClientAssetListPayload
	validateSyncedPayload      = canvas.ValidateSyncedPayload
	containsInlineMediaDataURL = canvas.ContainsInlineMediaDataURL
	assetFromJSON              = canvas.AssetFromJSON
)
