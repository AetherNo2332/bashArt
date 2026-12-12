package application

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/workbench"
)

func (s *Service) userAssetsPage(userID string, page int, pageSize int, filter assets.UserAssetPageFilter) (assets.UserAssetPage, error) {
	if err := s.ready(); err != nil {
		return assets.UserAssetPage{}, err
	}
	page, pageSize = workbench.NormalizePage(page, pageSize, assets.MaxAssetPageSize)
	assetsPage, total, err := s.store.UserAssetsPage(userID, page, pageSize, filter)
	if err != nil {
		return assets.UserAssetPage{}, err
	}
	rawAssets := make([]json.RawMessage, 0, len(assetsPage))
	for _, asset := range assetsPage {
		payload := s.projection.ListPayload(asset)
		if len(payload) == 0 {
			continue
		}
		if asset.Kind == "entity" && asset.Category == model.AssetCategoryCharacter {
			payload = s.projection.CharacterPayload(userID, asset, payload)
		}
		rawAssets = append(rawAssets, payload)
	}
	kindRows, categoryRows, folderRows, err := s.store.UserAssetFacets(userID, filter.Status)
	if err != nil {
		return assets.UserAssetPage{}, err
	}
	hasMore := assets.PageHasMore(total, page, pageSize)
	return assets.UserAssetPage{
		Assets: rawAssets, KindCounts: assetFacetMap(kindRows), CategoryCounts: assetFacetMap(categoryRows), FolderCounts: assetFacetMap(folderRows),
		Page: page, PageSize: pageSize, Total: total, HasMore: hasMore,
	}, nil
}

func assetFacetMap(rows []Facet) map[string]int64 {
	result := make(map[string]int64, len(rows))
	for _, row := range rows {
		result[row.Key] = row.Count
	}
	return result
}

func (s *Service) AssetFolders(userID string) ([]model.AssetFolder, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.store.AssetFolders(userID)
}

func (s *Service) CreateAssetFolder(userID string, req assets.CreateAssetFolderRequest) (model.AssetFolder, error) {
	if err := s.ready(); err != nil {
		return model.AssetFolder{}, err
	}
	name, nameKey, err := assets.NormalizeAssetFolderName(req.Name)
	if err != nil {
		return model.AssetFolder{}, err
	}
	exists, err := s.store.AssetFolderNameExists(userID, nameKey, "")
	if err != nil {
		return model.AssetFolder{}, err
	}
	if exists {
		return model.AssetFolder{}, kernel.BadAuthRequest("已存在同名素材分类")
	}
	position, err := s.store.NextAssetFolderPosition(userID)
	if err != nil {
		return model.AssetFolder{}, err
	}
	now := time.Now().UTC()
	folder := model.AssetFolder{ID: kernel.NewID(), UserID: userID, Name: name, NameKey: nameKey, Position: position, CreatedAt: now, UpdatedAt: now}
	if err := s.store.CreateAssetFolder(&folder); err != nil {
		return model.AssetFolder{}, err
	}
	return folder, nil
}

func (s *Service) UpdateAssetFolder(userID string, folderID string, req assets.UpdateAssetFolderRequest) (model.AssetFolder, error) {
	if err := s.ready(); err != nil {
		return model.AssetFolder{}, err
	}
	folder, err := s.store.AssetFolderForUser(userID, strings.TrimSpace(folderID))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return model.AssetFolder{}, kernel.BadAuthRequest("素材分类不存在")
		}
		return model.AssetFolder{}, err
	}
	name, nameKey, err := assets.NormalizeAssetFolderName(req.Name)
	if err != nil {
		return model.AssetFolder{}, err
	}
	exists, err := s.store.AssetFolderNameExists(userID, nameKey, folder.ID)
	if err != nil {
		return model.AssetFolder{}, err
	}
	if exists {
		return model.AssetFolder{}, kernel.BadAuthRequest("已存在同名素材分类")
	}
	folder.Name = name
	folder.NameKey = nameKey
	folder.UpdatedAt = time.Now().UTC()
	if err := s.store.UpdateAssetFolder(folder); err != nil {
		return model.AssetFolder{}, err
	}
	return *folder, nil
}

func (s *Service) DeleteAssetFolder(userID string, folderID string) error {
	if err := s.ready(); err != nil {
		return err
	}
	s.locker.Lock()
	defer s.locker.Unlock()
	err := s.store.DeleteAssetFolder(userID, strings.TrimSpace(folderID))
	if errors.Is(err, ErrNotFound) {
		return kernel.BadAuthRequest("素材分类不存在")
	}
	return err
}

func (s *Service) MoveUserAssetsToFolder(userID string, req assets.MoveUserAssetsRequest) error {
	if err := s.ready(); err != nil {
		return err
	}
	ids := assets.UniqueNonemptyStrings(req.AssetIDs)
	if len(ids) == 0 {
		return kernel.BadAuthRequest("请选择要移动的素材")
	}
	if len(ids) > 200 {
		return kernel.BadAuthRequest("一次最多移动 200 个素材")
	}
	s.locker.Lock()
	defer s.locker.Unlock()
	folderID := strings.TrimSpace(req.FolderID)
	if folderID != "" {
		if _, err := s.store.AssetFolderForUser(userID, folderID); err != nil {
			if errors.Is(err, ErrNotFound) {
				return kernel.BadAuthRequest("目标素材分类不存在")
			}
			return err
		}
	}
	if err := s.store.MoveUserAssetsToFolder(userID, ids, folderID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return kernel.BadAuthRequest("部分素材不存在或不属于当前用户")
		}
		return err
	}
	return nil
}

func (s *Service) UserAssetsPageRaw(user string, page, size int, filter assets.UserAssetPageFilter) (json.RawMessage, error) {
	value, err := s.userAssetsPage(user, page, size, filter)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
