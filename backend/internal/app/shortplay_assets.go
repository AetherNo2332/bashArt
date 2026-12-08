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
