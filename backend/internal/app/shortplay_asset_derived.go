package app

import (
	"errors"
	"net/http"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/shortplay"

	"gorm.io/gorm"
)

// W05 衍生形象（造型）的写入：derived_from != 0 的行只在这里处理，
// 基础资产的写入仍在 shortplay_assets.go，两类身份规则不塞进同一个函数。
//
// 纯规则与行组装已下沉到 internal/shortplay/asset_derived.go；本文件只做父行读取、
// 兄弟行查询、CAS 重试与错误映射。

func (s *Service) createShortplayDerivedAsset(shortplayID string, req shortplay.UpsertAssetRequest) (shortplay.AssetSummary, error) {
	parent, err := s.shortplayParentForVariant(shortplayID, req.DerivedFrom)
	if err != nil {
		return shortplay.AssetSummary{}, err
	}
	siblings, err := s.repo.ShortplayAssetsByParent(shortplayID, parent.ID)
	if err != nil {
		return shortplay.AssetSummary{}, err
	}
	rows, err := s.repo.ShortplayAssets(shortplayID)
	if err != nil {
		return shortplay.AssetSummary{}, err
	}
	for attempt := 0; attempt < 2; attempt++ {
		row, buildErr := shortplay.NewDerivedAssetRow(shortplayID, shortplay.NextAssetID(rows), shortplay.NextAssetPosition(rows), parent, req)
		if buildErr != nil {
			return shortplay.AssetSummary{}, BadAuthRequest(buildErr.Error())
		}
		if err := shortplay.VariantNameAvailable(siblings, row.VariantName, 0); err != nil {
			return shortplay.AssetSummary{}, BadAuthRequest(err.Error())
		}
		if err := s.repo.CreateShortplayAsset(&row); err == nil {
			resolved := shortplay.ResolveAsset(parent, &row)
			return shortplay.BuildAssetSummary(resolved), nil
		} else if attempt == 0 && isShortplayUniqueViolation(err) {
			if rows, err = s.repo.ShortplayAssets(shortplayID); err != nil {
				return shortplay.AssetSummary{}, err
			}
			continue
		} else {
			return shortplay.AssetSummary{}, err
		}
	}
	return shortplay.AssetSummary{}, NewAppError(http.StatusConflict, "资产序号冲突，请重试")
}

func (s *Service) updateShortplayDerivedAsset(shortplayID string, existing *model.ShortplayAsset, req shortplay.UpsertAssetRequest) (shortplay.AssetSummary, error) {
	parent, err := s.shortplayParentForVariant(shortplayID, existing.DerivedFrom)
	if err != nil {
		return shortplay.AssetSummary{}, err
	}
	row, err := shortplay.ApplyDerivedAssetWrite(*existing, parent, req)
	if err != nil {
		return shortplay.AssetSummary{}, BadAuthRequest(err.Error())
	}
	if row.VariantName != existing.VariantName {
		siblings, err := s.repo.ShortplayAssetsByParent(shortplayID, parent.ID)
		if err != nil {
			return shortplay.AssetSummary{}, err
		}
		if err := shortplay.VariantNameAvailable(siblings, row.VariantName, existing.ID); err != nil {
			return shortplay.AssetSummary{}, BadAuthRequest(err.Error())
		}
	}
	applied, err := s.repo.UpdateShortplayAsset(&row, existing.Revision)
	if err != nil {
		return shortplay.AssetSummary{}, err
	}
	if !applied {
		return shortplay.AssetSummary{}, NewAppError(http.StatusConflict, "资产已被其他窗口修改，请刷新后重试")
	}
	row.Revision = existing.Revision + 1
	return shortplay.BuildAssetSummary(shortplay.ResolveAsset(parent, &row)), nil
}

// shortplayParentForVariant 读并校验衍生形象的父资产：必须存在、本身是基础角色。
func (s *Service) shortplayParentForVariant(shortplayID string, parentID int) (*model.ShortplayAsset, error) {
	if parentID <= 0 {
		return nil, BadAuthRequest("衍生形象必须指定父资产")
	}
	parent, err := s.repo.ShortplayAssetByID(shortplayID, parentID)
	if errors.Is(err, repository.ErrShortplayAssetNotFound) || errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, BadAuthRequest("父资产不存在；衍生形象必须指向同一作品下的角色资产")
	}
	if err != nil {
		return nil, err
	}
	if err := shortplay.ValidateDerivedParent(parent); err != nil {
		return nil, BadAuthRequest(err.Error())
	}
	return parent, nil
}
