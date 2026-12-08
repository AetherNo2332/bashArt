package shortplay

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

// 短剧工作台的领域编排：建档（容器 + 域配置 + N 条集行）、列表与详情、按作品身份反查。
// 持久化与事务经窄 Store 接口注入；本包不 import repository / app / handler / service。

// ErrNotFound 表示作品或集在调用者范围内不存在。适配器把数据库 not found 映射到这里。
var ErrNotFound = errors.New("shortplay: not found")

// ErrNameTaken 表示同一账号下已有同名作品。适配器把唯一索引冲突映射到这里。
var ErrNameTaken = errors.New("shortplay: name taken")

// NotFoundError 带用户可读的 404 文案；errors.Is(err, ErrNotFound) 仍成立。
type NotFoundError struct {
	Message string
}

func (e *NotFoundError) Error() string { return e.Message }

// Is 让 NotFoundError 匹配 ErrNotFound，调用方可以只判断一次类别。
func (e *NotFoundError) Is(target error) bool { return target == ErrNotFound }

// ValidationError 带用户可读的 400 文案；HTTP 层映射成 BadAuthRequest。
type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// WorkbenchStore 是工作台编排所需的窄持久化面。
type WorkbenchStore interface {
	CreateProject(project *model.Project, row *model.Shortplay, episodes []model.ShortplayEpisode) error
	ListItems(userID string) ([]ShortplayListItem, error)
	ProjectForUser(userID, projectID string) (*model.Project, error)
	ShortplayByID(id string) (*model.Shortplay, error)
	ShortplayByProject(projectID string) (*model.Shortplay, error)
	Episodes(shortplayID string) ([]model.ShortplayEpisode, error)
	Jobs(shortplayID string, limit int) ([]model.ShortplayJob, error)
}

// WorkbenchOptions wires the domain workbench.
type WorkbenchOptions struct {
	Store WorkbenchStore
	NewID func() string
	Now   func() time.Time
}

// Workbench owns shortplay workbench state transitions.
type Workbench struct {
	store WorkbenchStore
	newID func() string
	now   func() time.Time
}

// NewWorkbench validates dependencies; a nil store is a construction error.
func NewWorkbench(options WorkbenchOptions) (*Workbench, error) {
	if options.Store == nil {
		return nil, errors.New("shortplay: workbench store is required")
	}
	newID := options.NewID
	if newID == nil {
		newID = kernel.NewID
	}
	now := options.Now
	if now == nil {
		now = time.Now
	}
	return &Workbench{store: options.Store, newID: newID, now: now}, nil
}

// Create 校验建档请求并一次性写入容器行、域配置与全部集行。
// 同名冲突（projects 的唯一索引）返回 ErrNameTaken，整个事务回滚，不留半成品。
func (w *Workbench) Create(userID string, req CreateShortplayRequest) (ShortplaySummary, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return ShortplaySummary{}, validation("短剧名称不能为空")
	}
	if utf8.RuneCountInString(name) > NameRunes {
		return ShortplaySummary{}, validation("短剧名称不能超过 80 字")
	}
	if len(req.Chapters) == 0 || len(req.Chapters) > MaxEpisodes {
		return ShortplaySummary{}, validation(fmt.Sprintf("集数必须在 1 到 %d 之间", MaxEpisodes))
	}
	aspectRatio := strings.TrimSpace(req.AspectRatio)
	if aspectRatio == "" {
		aspectRatio = production.AspectRatios[0]
	}
	if !production.ValidAspectRatio(aspectRatio) {
		return ShortplaySummary{}, validation("不支持的画幅：" + aspectRatio)
	}
	settingsJSON := strings.TrimSpace(req.SettingsJSON)
	if settingsJSON == "" {
		settingsJSON = "{}"
	}
	imageModel := DefaultImageModelText(ParseSettings(settingsJSON).Models.Normalized())
	if imageModel == "" {
		imageModel = strings.TrimSpace(req.DefaultImageModel)
	}

	now := w.now()
	project := model.Project{
		ID:                w.newID(),
		UserID:            userID,
		Name:              name,
		Type:              ProjectType,
		AspectRatio:       aspectRatio,
		SourceType:        production.SourceScript,
		DefaultImageModel: imageModel,
		DefaultVideoModel: strings.TrimSpace(req.DefaultVideoModel),
		Status:            model.ProjectStatusActive,
		Revision:          1,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	shortplayID := w.newID()

	texts := make([]string, 0, len(req.Chapters))
	episodes := make([]model.ShortplayEpisode, 0, len(req.Chapters))
	summaries := make([]EpisodeSummary, 0, len(req.Chapters))
	totalRunes := 0
	for index, input := range req.Chapters {
		// 先去 \r\n 再算字数，最后才判断总量非空；超上限直接拒绝，不截断丢台词。
		text := strings.TrimSpace(strings.ReplaceAll(input.Text, "\r\n", "\n"))
		runes := utf8.RuneCountInString(text)
		if runes > production.ScriptSourceChapterRunes {
			return ShortplaySummary{}, validation(fmt.Sprintf(
				"第 %d 集原文 %d 字，单集不超过 %d 字，请在集标题处拆开",
				index+1, runes, production.ScriptSourceChapterRunes,
			))
		}
		totalRunes += runes
		title := strings.TrimSpace(input.Title)
		if title == "" {
			title = fmt.Sprintf("第 %d 集", index+1)
		}
		title = truncateSettingRunes(title, 200)

		// 画布地址先分配、画布行后建：建档 N 集不落 N 份 payload。
		episodeID, canvasID := w.newID(), w.newID()
		texts = append(texts, text)
		episodes = append(episodes, model.ShortplayEpisode{
			ID:           episodeID,
			ShortplayID:  shortplayID,
			Number:       index + 1,
			Title:        title,
			ScriptText:   text,
			CanvasID:     canvasID,
			AssetIDsJSON: "[]",
			CreatedAt:    now,
			UpdatedAt:    now,
		})
		summaries = append(summaries, EpisodeSummary{
			ID:        episodeID,
			Number:    index + 1,
			Title:     title,
			CanvasID:  canvasID,
			WordCount: runes,
			AssetIDs:  []int{},
		})
	}
	if totalRunes == 0 {
		return ShortplaySummary{}, validation("原文为空")
	}

	// sourceRaw 只作整篇留档，工作副本在集上；按集拼接保留分集位置。
	domainRow := model.Shortplay{
		ID:           shortplayID,
		ProjectID:    project.ID,
		SourceRaw:    strings.Join(texts, "\n\n"),
		SettingsJSON: settingsJSON,
		UserID:       userID,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := w.store.CreateProject(&project, &domainRow, episodes); err != nil {
		return ShortplaySummary{}, err
	}
	return ShortplaySummary{ProjectID: project.ID, ShortplayID: shortplayID, Episodes: summaries}, nil
}

// List 返回账号下的短剧列表：容器行 + 集数聚合，按更新时间倒序。
func (w *Workbench) List(userID string) ([]ShortplayListItem, error) {
	return w.store.ListItems(userID)
}

// Detail 返回容器、设置、全部集与最近 job。参数是项目 ID（与 /dramas/:id 同口径）。
func (w *Workbench) Detail(userID, projectID string) (ShortplayDetail, error) {
	project, err := w.store.ProjectForUser(userID, strings.TrimSpace(projectID))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return ShortplayDetail{}, notFound("短剧不存在")
		}
		return ShortplayDetail{}, err
	}
	if project.Type != ProjectType {
		return ShortplayDetail{}, notFound("该项目不是短剧作品")
	}
	row, err := w.store.ShortplayByProject(project.ID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return ShortplayDetail{}, notFound("该项目不是短剧作品")
		}
		return ShortplayDetail{}, err
	}
	episodes, err := w.store.Episodes(row.ID)
	if err != nil {
		return ShortplayDetail{}, err
	}
	jobs, err := w.store.Jobs(row.ID, JobSummaryLimit)
	if err != nil {
		return ShortplayDetail{}, err
	}
	if jobs == nil {
		jobs = []model.ShortplayJob{}
	}
	items := make([]EpisodeSummary, 0, len(episodes))
	for _, episode := range episodes {
		items = append(items, EpisodeSummary{
			ID:         episode.ID,
			Number:     episode.Number,
			Title:      episode.Title,
			CanvasID:   episode.CanvasID,
			WordCount:  utf8.RuneCountInString(episode.ScriptText),
			ScriptText: episode.ScriptText,
			AssetIDs:   splitIntListJSON(episode.AssetIDsJSON),
		})
	}
	return ShortplayDetail{
		ProjectID:         project.ID,
		ShortplayID:       row.ID,
		Name:              project.Name,
		AspectRatio:       project.AspectRatio,
		DefaultImageModel: project.DefaultImageModel,
		DefaultVideoModel: project.DefaultVideoModel,
		SettingsJSON:      row.SettingsJSON,
		CreatedAt:         project.CreatedAt,
		UpdatedAt:         project.UpdatedAt,
		Episodes:          items,
		Jobs:              jobs,
	}, nil
}

// RowForUser 按 shortplayId 或 projectId 反查域配置并校验归属。
// 页面拿项目 ID、域内调用拿短剧 ID，两种口径都接受；跨账号一律 404。
func (w *Workbench) RowForUser(userID, idOrProject string) (*model.Shortplay, error) {
	id := strings.TrimSpace(idOrProject)
	if id == "" {
		return nil, notFound("短剧不存在")
	}
	row, err := w.store.ShortplayByID(id)
	if err == nil {
		if row.UserID != userID {
			return nil, notFound("短剧不存在")
		}
		return row, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	row, err = w.store.ShortplayByProject(id)
	if err == nil {
		if row.UserID != userID {
			return nil, notFound("短剧不存在")
		}
		return row, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	return nil, notFound("短剧不存在")
}

func validation(message string) error { return &ValidationError{Message: message} }

func notFound(message string) error { return &NotFoundError{Message: message} }
