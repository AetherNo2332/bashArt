package app

import (
	"errors"
	"net/http"
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/shortplay"

	"gorm.io/gorm"
)

// W04 资产读写：列资产、写基础资产与衍生形象、把 extract 排进 shortplay job 队列。
// 归属与项目类型校验统一走 shortplayRowForUser；:id 同时接受 shortplayId 与 projectId。
//
// 写入编排与 CAS 冲突处理已下沉到 internal/shortplay.AssetWriter；本文件只做仓储适配、
// 唯一索引冲突归一与 HTTP 错误映射。

// ShortplayAssets 列出作品全部资产，按项目内序号升序。
func (s *Service) ShortplayAssets(userID, idOrProject string) ([]shortplay.AssetSummary, error) {
	owner, err := s.shortplayRowForUser(userID, idOrProject)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.ShortplayAssets(owner.ID)
	if err != nil {
		return nil, err
	}
	items := make([]shortplay.AssetSummary, 0, len(rows))
	for _, row := range shortplay.ResolveAssetRows(rows) {
		items = append(items, shortplay.BuildAssetSummary(row))
	}
	return items, nil
}

// UpsertShortplayAsset 新建或更新一条资产：AssetID>0 走 revision CAS 更新，
// 否则按项目内下一个序号新建；DerivedFrom!=0 走衍生形象规则。
func (s *Service) UpsertShortplayAsset(userID, idOrProject string, req shortplay.UpsertAssetRequest) (shortplay.AssetSummary, error) {
	owner, err := s.shortplayRowForUser(userID, idOrProject)
	if err != nil {
		return shortplay.AssetSummary{}, err
	}
	writer, err := s.shortplayAssetWriter()
	if err != nil {
		return shortplay.AssetSummary{}, err
	}
	summary, err := writer.Upsert(owner.ID, req)
	return summary, shortplayAssetError(err)
}

func (s *Service) shortplayAssetWriter() (*shortplay.AssetWriter, error) {
	return shortplay.NewAssetWriter(shortplay.AssetWriterOptions{Store: shortplayAssetStore{repo: s.repo}})
}

// shortplayAssetError 把领域写入错误映射成统一的 HTTP 业务错误。
func shortplayAssetError(err error) error {
	if err == nil {
		return nil
	}
	var conflict *shortplay.ConflictError
	if errors.As(err, &conflict) {
		return NewAppError(http.StatusConflict, conflict.Message)
	}
	var notFound *shortplay.NotFoundError
	if errors.As(err, &notFound) {
		return NewAppError(http.StatusNotFound, notFound.Message)
	}
	var validation *shortplay.ValidationError
	if errors.As(err, &validation) {
		return BadAuthRequest(validation.Message)
	}
	return err
}

// shortplayAssetStore 把 repository 适配成资产写入的窄 Store。
type shortplayAssetStore struct {
	repo *repository.Repository
}

func (s shortplayAssetStore) ShortplayAssets(shortplayID string) ([]model.ShortplayAsset, error) {
	return s.repo.ShortplayAssets(shortplayID)
}

func (s shortplayAssetStore) ShortplayAssetsByParent(shortplayID string, parentID int) ([]model.ShortplayAsset, error) {
	return s.repo.ShortplayAssetsByParent(shortplayID, parentID)
}

func (s shortplayAssetStore) ShortplayAssetByID(shortplayID string, id int) (*model.ShortplayAsset, error) {
	row, err := s.repo.ShortplayAssetByID(shortplayID, id)
	if errors.Is(err, repository.ErrShortplayAssetNotFound) || errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, shortplay.ErrNotFound
	}
	return row, err
}

func (s shortplayAssetStore) CreateShortplayAsset(row *model.ShortplayAsset) error {
	if err := s.repo.CreateShortplayAsset(row); err != nil {
		if isShortplayUniqueViolation(err) {
			return shortplay.ErrAssetDuplicate
		}
		return err
	}
	return nil
}

func (s shortplayAssetStore) UpdateShortplayAsset(row *model.ShortplayAsset, expectedRevision int64) (bool, error) {
	return s.repo.UpdateShortplayAsset(row, expectedRevision)
}

// shortplayIntList 读集行的 assetIdsJSON；非法 JSON 返回空切片。
func shortplayIntList(raw string) []int {
	return shortplay.SplitEpisodeNumbersJSON(raw)
}

// isShortplayUniqueViolation 判断唯一索引冲突：并发连点提取时第二次插入命中
// idx_shortplay_jobs_dedupe_active，调用方应回已有在途 job 而不是报错。
func isShortplayUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "unique constraint") || strings.Contains(message, "duplicate key") ||
		strings.Contains(message, "idx_shortplay_jobs_dedupe_active")
}

// W03 分集工作台：建档（容器 + 域配置 + N 条集行）、列表与详情。
//
// 领域编排与状态流转在 internal/shortplay；这里只保留仓储适配、HTTP 错误映射
// 和 app.Service 的稳定入口。建档不建画布、不入队提取；这两步由详情页显式触发。

// CreateShortplay 校验建档请求并一次性写入容器行、域配置与全部集行。
func (s *Service) CreateShortplay(userID string, req shortplay.CreateShortplayRequest) (shortplay.ShortplaySummary, error) {
	workbench, err := s.shortplayWorkbench()
	if err != nil {
		return shortplay.ShortplaySummary{}, err
	}
	result, err := workbench.Create(userID, req)
	return result, shortplayWorkbenchError(err)
}

// ListShortplays 返回账号下的短剧列表：容器行 + 集数聚合，按更新时间倒序。
func (s *Service) ListShortplays(userID string) ([]shortplay.ShortplayListItem, error) {
	workbench, err := s.shortplayWorkbench()
	if err != nil {
		return nil, err
	}
	items, err := workbench.List(userID)
	return items, shortplayWorkbenchError(err)
}

// ShortplayDetail 返回容器、设置、全部集与最近 job。参数是项目 ID（与 /dramas/:id 同口径）。
func (s *Service) ShortplayDetail(userID, projectID string) (shortplay.ShortplayDetail, error) {
	workbench, err := s.shortplayWorkbench()
	if err != nil {
		return shortplay.ShortplayDetail{}, err
	}
	detail, err := workbench.Detail(userID, projectID)
	return detail, shortplayWorkbenchError(err)
}

// shortplayRowForUser 按 shortplayId 或 projectId 反查域配置并校验归属。
func (s *Service) shortplayRowForUser(userID, idOrProject string) (*model.Shortplay, error) {
	workbench, err := s.shortplayWorkbench()
	if err != nil {
		return nil, err
	}
	row, err := workbench.RowForUser(userID, idOrProject)
	return row, shortplayWorkbenchError(err)
}

func (s *Service) shortplayWorkbench() (*shortplay.Workbench, error) {
	return shortplay.NewWorkbench(shortplay.WorkbenchOptions{
		Store: shortplayWorkbenchStore{repo: s.repo},
		NewID: newID,
	})
}

// shortplayWorkbenchError 把领域错误映射成统一的 HTTP 业务错误。
func shortplayWorkbenchError(err error) error {
	if err == nil {
		return nil
	}
	var notFound *shortplay.NotFoundError
	if errors.As(err, &notFound) {
		return NewAppError(http.StatusNotFound, notFound.Message)
	}
	var validation *shortplay.ValidationError
	if errors.As(err, &validation) {
		return BadAuthRequest(validation.Message)
	}
	if errors.Is(err, shortplay.ErrNameTaken) {
		conflict := NewAppError(http.StatusConflict, "已有同名作品，请换一个名称")
		conflict.Reason = ReasonProjectNameConflict
		return conflict
	}
	if errors.Is(err, shortplay.ErrNotFound) {
		return NewAppError(http.StatusNotFound, "短剧不存在")
	}
	return err
}

// shortplayWorkbenchStore 把 repository 适配成领域窄 Store。
type shortplayWorkbenchStore struct {
	repo *repository.Repository
}

func (s shortplayWorkbenchStore) CreateProject(project *model.Project, row *model.Shortplay, episodes []model.ShortplayEpisode) error {
	err := s.repo.CreateShortplayProject(project, row, episodes)
	if errors.Is(err, repository.ErrShortplayNameTaken) || errors.Is(err, repository.ErrProjectNameConflict) {
		return shortplay.ErrNameTaken
	}
	return err
}

func (s shortplayWorkbenchStore) ListItems(userID string) ([]shortplay.ShortplayListItem, error) {
	rows, err := s.repo.ListShortplayItems(userID)
	if err != nil {
		return nil, err
	}
	items := make([]shortplay.ShortplayListItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, shortplay.ShortplayListItem{
			ProjectID:    row.ProjectID,
			ShortplayID:  row.ShortplayID,
			Name:         row.Name,
			AspectRatio:  row.AspectRatio,
			EpisodeCount: row.EpisodeCount,
			CreatedAt:    row.CreatedAt,
			UpdatedAt:    row.UpdatedAt,
		})
	}
	return items, nil
}

func (s shortplayWorkbenchStore) ProjectForUser(userID, projectID string) (*model.Project, error) {
	project, err := s.repo.ProjectForUser(userID, projectID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, shortplay.ErrNotFound
	}
	return project, err
}

func (s shortplayWorkbenchStore) ShortplayByID(id string) (*model.Shortplay, error) {
	row, err := s.repo.ShortplayByID(id)
	if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, repository.ErrShortplayNotFound) {
		return nil, shortplay.ErrNotFound
	}
	return row, err
}

func (s shortplayWorkbenchStore) ShortplayByProject(projectID string) (*model.Shortplay, error) {
	row, err := s.repo.ShortplayByProject(projectID)
	if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, repository.ErrShortplayNotFound) {
		return nil, shortplay.ErrNotFound
	}
	return row, err
}

func (s shortplayWorkbenchStore) Episodes(shortplayID string) ([]model.ShortplayEpisode, error) {
	return s.repo.ShortplayEpisodes(shortplayID)
}

func (s shortplayWorkbenchStore) Jobs(shortplayID string, limit int) ([]model.ShortplayJob, error) {
	return s.repo.ShortplayJobs(shortplayID, limit)
}
