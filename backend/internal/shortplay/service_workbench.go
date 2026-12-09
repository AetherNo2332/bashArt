package shortplay

import (
	"yingce/backend/internal/model"
)

// 工作台与资产的领域入口：建档、列表、详情、身份反查与资产写入。
// 持久化通过 Store；Workbench / AssetWriter 的窄 Store 由本层适配。

func (s *Service) CreateProject(project *model.Project, row *model.Shortplay, episodes []model.ShortplayEpisode) error {
	return s.store.CreateShortplayProject(project, row, episodes)
}

func (s *Service) ListItems(userID string) ([]ShortplayListItem, error) {
	return s.store.ListItems(userID)
}

func (s *Service) ProjectForUser(userID, projectID string) (*model.Project, error) {
	return s.store.ProjectForUser(userID, projectID)
}

func (s *Service) ShortplayByID(id string) (*model.Shortplay, error) {
	return s.store.ShortplayByID(id)
}

func (s *Service) ShortplayByProject(projectID string) (*model.Shortplay, error) {
	return s.store.ShortplayByProject(projectID)
}

func (s *Service) Episodes(shortplayID string) ([]model.ShortplayEpisode, error) {
	return s.store.ShortplayEpisodes(shortplayID)
}

func (s *Service) Jobs(shortplayID string, limit int) ([]model.ShortplayJob, error) {
	return s.store.ShortplayJobs(shortplayID, limit)
}

func (s *Service) workbench() (*Workbench, error) {
	if err := s.available(); err != nil {
		return nil, err
	}
	return NewWorkbench(WorkbenchOptions{Store: s, NewID: s.newID, Now: s.now})
}

// CreateShortplay 校验建档请求并一次性写入容器行、域配置与全部集行。
func (s *Service) CreateShortplay(userID string, req CreateShortplayRequest) (ShortplaySummary, error) {
	workbench, err := s.workbench()
	if err != nil {
		return ShortplaySummary{}, err
	}
	result, err := workbench.Create(userID, req)
	return result, HTTPError(err)
}

// ListShortplays 返回账号下的短剧列表。
func (s *Service) ListShortplays(userID string) ([]ShortplayListItem, error) {
	workbench, err := s.workbench()
	if err != nil {
		return nil, err
	}
	result, err := workbench.List(userID)
	return result, HTTPError(err)
}

// ShortplayDetail 返回容器、设置、全部集与最近 job。
func (s *Service) ShortplayDetail(userID, projectID string) (ShortplayDetail, error) {
	workbench, err := s.workbench()
	if err != nil {
		return ShortplayDetail{}, err
	}
	result, err := workbench.Detail(userID, projectID)
	return result, HTTPError(err)
}

// RowForUser 按 shortplayId 或 projectId 反查域配置并校验归属。
func (s *Service) RowForUser(userID, idOrProject string) (*model.Shortplay, error) {
	workbench, err := s.workbench()
	if err != nil {
		return nil, err
	}
	return workbench.RowForUser(userID, idOrProject)
}

// assetStoreAdapter 把 Store 适配成 AssetWriter 的窄写入面。
type assetStoreAdapter struct {
	store Store
}

func (a assetStoreAdapter) ShortplayAssets(shortplayID string) ([]model.ShortplayAsset, error) {
	return a.store.ShortplayAssets(shortplayID)
}

func (a assetStoreAdapter) ShortplayAssetsByParent(shortplayID string, parentID int) ([]model.ShortplayAsset, error) {
	return a.store.ShortplayAssetsByParent(shortplayID, parentID)
}

func (a assetStoreAdapter) ShortplayAssetByID(shortplayID string, id int) (*model.ShortplayAsset, error) {
	return a.store.ShortplayAssetByID(shortplayID, id)
}

func (a assetStoreAdapter) CreateShortplayAsset(row *model.ShortplayAsset) error {
	return a.store.CreateShortplayAsset(row)
}

func (a assetStoreAdapter) UpdateShortplayAsset(row *model.ShortplayAsset, expectedRevision int64) (bool, error) {
	return a.store.UpdateShortplayAsset(row, expectedRevision)
}

func (s *Service) assetWriter() (*AssetWriter, error) {
	return NewAssetWriter(AssetWriterOptions{Store: assetStoreAdapter{store: s.store}})
}

// ListAssets 列出作品全部资产，按项目内序号升序。
func (s *Service) ListAssets(userID, idOrProject string) ([]AssetSummary, error) {
	owner, err := s.RowForUser(userID, idOrProject)
	if err != nil {
		return nil, err
	}
	rows, err := s.store.ShortplayAssets(owner.ID)
	if err != nil {
		return nil, err
	}
	items := make([]AssetSummary, 0, len(rows))
	for _, row := range ResolveAssetRows(rows) {
		items = append(items, BuildAssetSummary(row))
	}
	return items, nil
}

// UpsertAsset 新建或更新一条资产。
func (s *Service) UpsertAsset(userID, idOrProject string, req UpsertAssetRequest) (AssetSummary, error) {
	owner, err := s.RowForUser(userID, idOrProject)
	if err != nil {
		return AssetSummary{}, err
	}
	writer, err := s.assetWriter()
	if err != nil {
		return AssetSummary{}, err
	}
	return writer.Upsert(owner.ID, req)
}

// ResolveAssetRow 读出资产并合成衍生读模型。
func (s *Service) ResolveAssetRow(shortplayID string, assetID int) (model.ShortplayAsset, error) {
	rows, err := s.store.ShortplayAssets(shortplayID)
	if err != nil {
		return model.ShortplayAsset{}, err
	}
	byID := make(map[int]model.ShortplayAsset, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	row, ok := byID[assetID]
	if !ok {
		return model.ShortplayAsset{}, notFound("资产不属于这部短剧")
	}
	if row.DerivedFrom != 0 {
		if parent, ok := byID[row.DerivedFrom]; ok {
			return ResolveAsset(&parent, &row), nil
		}
	}
	return row, nil
}
