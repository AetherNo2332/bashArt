package shortplay

import (
	"errors"

	"yingce/backend/internal/model"
)

// 资产写入编排：基础资产与衍生形象的新建/更新、父行校验、序号分配与 CAS 冲突处理。
// 持久化经窄 AssetStore 注入；本包不 import repository / app / handler / service。
//
// 纯行组装仍留在 asset_types.go / asset_derived.go，本文件只负责读父行、查兄弟行、
// 重试序号冲突和把结果映射成统一的领域错误。

// ErrAssetDuplicate 表示 (shortplayId, id) 复合主键已被并发写入占用。
// 适配器把唯一索引冲突映射到这里；调用方据此重读现有行再取下一个序号。
var ErrAssetDuplicate = errors.New("shortplay: asset id already taken")

// ConflictError 表示写入被并发修改或序号占用拦下；HTTP 层映射成 409。
type ConflictError struct {
	Message string
}

func (e *ConflictError) Error() string { return e.Message }

// AssetStore 是资产写入所需的窄持久化面。
type AssetStore interface {
	ShortplayAssets(shortplayID string) ([]model.ShortplayAsset, error)
	ShortplayAssetsByParent(shortplayID string, parentID int) ([]model.ShortplayAsset, error)
	ShortplayAssetByID(shortplayID string, id int) (*model.ShortplayAsset, error)
	CreateShortplayAsset(row *model.ShortplayAsset) error
	UpdateShortplayAsset(row *model.ShortplayAsset, expectedRevision int64) (bool, error)
}

// AssetWriterOptions wires the asset writer.
type AssetWriterOptions struct {
	Store AssetStore
}

// AssetWriter owns shortplay asset writes. It never falls back to a default
// store: a missing adapter is a construction error.
type AssetWriter struct {
	store AssetStore
}

// NewAssetWriter validates its dependencies.
func NewAssetWriter(options AssetWriterOptions) (*AssetWriter, error) {
	if options.Store == nil {
		return nil, errors.New("shortplay: asset store is required")
	}
	return &AssetWriter{store: options.Store}, nil
}

// Upsert 处理一次资产提交：assetId>0 更新该行，否则 derivedFrom!=0 建衍生形象，
// 其余按基础资产新建。归属校验由调用方在读取作品行时完成。
func (w *AssetWriter) Upsert(shortplayID string, req UpsertAssetRequest) (AssetSummary, error) {
	if req.AssetID > 0 {
		return w.update(shortplayID, req)
	}
	if req.DerivedFrom != 0 {
		return w.createDerived(shortplayID, req)
	}
	return w.createBase(shortplayID, req)
}

func (w *AssetWriter) update(shortplayID string, req UpsertAssetRequest) (AssetSummary, error) {
	existing, err := w.store.ShortplayAssetByID(shortplayID, req.AssetID)
	if errors.Is(err, ErrNotFound) {
		return AssetSummary{}, notFound("资产不存在")
	}
	if err != nil {
		return AssetSummary{}, err
	}
	if existing.DerivedFrom != 0 {
		return w.updateDerived(shortplayID, existing, req)
	}
	row, err := ApplyBaseAssetWrite(*existing, req)
	if err != nil {
		return AssetSummary{}, validation(err.Error())
	}
	applied, err := w.store.UpdateShortplayAsset(&row, existing.Revision)
	if err != nil {
		return AssetSummary{}, err
	}
	if !applied {
		return AssetSummary{}, &ConflictError{Message: "资产已被其他窗口修改，请刷新后重试"}
	}
	row.Revision = existing.Revision + 1
	return BuildAssetSummary(row), nil
}

func (w *AssetWriter) createBase(shortplayID string, req UpsertAssetRequest) (AssetSummary, error) {
	rows, err := w.store.ShortplayAssets(shortplayID)
	if err != nil {
		return AssetSummary{}, err
	}
	// 序号由「现有最大 +1」得出，并发建档可能撞复合主键；冲突时重读一次再取下一个序号。
	for attempt := 0; attempt < 2; attempt++ {
		row, buildErr := NewBaseAssetRow(shortplayID, NextAssetID(rows), req)
		if buildErr != nil {
			return AssetSummary{}, validation(buildErr.Error())
		}
		createErr := w.store.CreateShortplayAsset(&row)
		if createErr == nil {
			return BuildAssetSummary(row), nil
		}
		if attempt == 0 && errors.Is(createErr, ErrAssetDuplicate) {
			if rows, err = w.store.ShortplayAssets(shortplayID); err != nil {
				return AssetSummary{}, err
			}
			continue
		}
		return AssetSummary{}, createErr
	}
	return AssetSummary{}, &ConflictError{Message: "资产序号冲突，请重试"}
}

func (w *AssetWriter) createDerived(shortplayID string, req UpsertAssetRequest) (AssetSummary, error) {
	parent, err := w.parentForVariant(shortplayID, req.DerivedFrom)
	if err != nil {
		return AssetSummary{}, err
	}
	siblings, err := w.store.ShortplayAssetsByParent(shortplayID, parent.ID)
	if err != nil {
		return AssetSummary{}, err
	}
	rows, err := w.store.ShortplayAssets(shortplayID)
	if err != nil {
		return AssetSummary{}, err
	}
	for attempt := 0; attempt < 2; attempt++ {
		row, buildErr := NewDerivedAssetRow(shortplayID, NextAssetID(rows), NextAssetPosition(rows), parent, req)
		if buildErr != nil {
			return AssetSummary{}, validation(buildErr.Error())
		}
		if err := VariantNameAvailable(siblings, row.VariantName, 0); err != nil {
			return AssetSummary{}, validation(err.Error())
		}
		if err := w.store.CreateShortplayAsset(&row); err == nil {
			return BuildAssetSummary(ResolveAsset(parent, &row)), nil
		} else if attempt == 0 && errors.Is(err, ErrAssetDuplicate) {
			if rows, err = w.store.ShortplayAssets(shortplayID); err != nil {
				return AssetSummary{}, err
			}
			continue
		} else {
			return AssetSummary{}, err
		}
	}
	return AssetSummary{}, &ConflictError{Message: "资产序号冲突，请重试"}
}

func (w *AssetWriter) updateDerived(shortplayID string, existing *model.ShortplayAsset, req UpsertAssetRequest) (AssetSummary, error) {
	parent, err := w.parentForVariant(shortplayID, existing.DerivedFrom)
	if err != nil {
		return AssetSummary{}, err
	}
	row, err := ApplyDerivedAssetWrite(*existing, parent, req)
	if err != nil {
		return AssetSummary{}, validation(err.Error())
	}
	if row.VariantName != existing.VariantName {
		siblings, err := w.store.ShortplayAssetsByParent(shortplayID, parent.ID)
		if err != nil {
			return AssetSummary{}, err
		}
		if err := VariantNameAvailable(siblings, row.VariantName, existing.ID); err != nil {
			return AssetSummary{}, validation(err.Error())
		}
	}
	applied, err := w.store.UpdateShortplayAsset(&row, existing.Revision)
	if err != nil {
		return AssetSummary{}, err
	}
	if !applied {
		return AssetSummary{}, &ConflictError{Message: "资产已被其他窗口修改，请刷新后重试"}
	}
	row.Revision = existing.Revision + 1
	return BuildAssetSummary(ResolveAsset(parent, &row)), nil
}

// parentForVariant 读并校验衍生形象的父资产：必须存在、本身是基础角色。
func (w *AssetWriter) parentForVariant(shortplayID string, parentID int) (*model.ShortplayAsset, error) {
	if parentID <= 0 {
		return nil, validation("衍生形象必须指定父资产")
	}
	parent, err := w.store.ShortplayAssetByID(shortplayID, parentID)
	if errors.Is(err, ErrNotFound) {
		return nil, validation("父资产不存在；衍生形象必须指向同一作品下的角色资产")
	}
	if err != nil {
		return nil, err
	}
	if err := ValidateDerivedParent(parent); err != nil {
		return nil, validation(err.Error())
	}
	return parent, nil
}
