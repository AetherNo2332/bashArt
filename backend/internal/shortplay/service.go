package shortplay

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

// 短剧工作台执行编排的领域入口。
//
// 持久化、任务提交、模型目录与画布写入都经窄端口注入：repository 反向依赖本包
// 的状态机常量，所以这里不能直接 import repository / canvas commands / task。
// 端口实现留在 app 的 shortplay 接线文件，组合根仍是 cmd/server。

// Store 是短剧执行编排所需的持久化面；方法签名与 repository 一一对应。
type Store interface {
	CreateShortplayProject(project *model.Project, row *model.Shortplay, episodes []model.ShortplayEpisode) error
	ListItems(userID string) ([]ShortplayListItem, error)
	ProjectForUser(userID, projectID string) (*model.Project, error)
	ShortplayByID(id string) (*model.Shortplay, error)
	ShortplayByProject(projectID string) (*model.Shortplay, error)
	ShortplayEpisodes(shortplayID string) ([]model.ShortplayEpisode, error)
	ShortplayEpisodeByID(shortplayID, episodeID string) (*model.ShortplayEpisode, error)
	ShortplayEpisodeByCanvas(canvasID string) (*model.ShortplayEpisode, error)
	ShortplayJobs(shortplayID string, limit int) ([]model.ShortplayJob, error)

	ShortplayAssets(shortplayID string) ([]model.ShortplayAsset, error)
	ShortplayAssetsByParent(shortplayID string, parentID int) ([]model.ShortplayAsset, error)
	ShortplayAssetByID(shortplayID string, id int) (*model.ShortplayAsset, error)
	CreateShortplayAsset(row *model.ShortplayAsset) error
	UpdateShortplayAsset(row *model.ShortplayAsset, expectedRevision int64) (bool, error)
	NextShortplayAssetID(shortplayID string) (int, error)
	UpdateShortplayEpisodeAssetIDs(episodeID, assetIDsJSON string) error

	ShortplayAssetImageWrite(shortplayID string, assetID int, write AssetImageWrite, allowed []string) (bool, error)
	UpdateShortplayAssetImageStatus(shortplayID string, assetID int, status string) error
	RecordShortplayAssetImageFailure(shortplayID string, assetID int, write AssetImageWrite) error
	ShortplayAssetAudioWrite(shortplayID string, assetID int, write AssetAudioWrite, allowed []string) (bool, error)
	UpdateShortplayAssetAudioStatus(shortplayID string, assetID int, status string) error
	RecordShortplayAssetAudioFailure(shortplayID string, assetID int, write AssetAudioWrite) error

	UpdateShortplaySettings(shortplayID, settingsJSON string) error
	UpdateProjectDefaultImageModel(userID, projectID, imageModel string) error

	CanvasProjectForUser(userID, canvasID string) (*model.CanvasProject, error)
	CanvasDocumentRaw(userID, canvasID string) (json.RawMessage, error)
	CanvasDocumentForProjectRaw(project *model.CanvasProject) (json.RawMessage, error)

	EnqueueShortplayJob(row *model.ShortplayJob) (*model.ShortplayJob, bool, error)
	ActiveShortplayJob(shortplayID, kind string) (*model.ShortplayJob, error)
	LatestShortplayJob(shortplayID, kind, status string) (*model.ShortplayJob, error)
	CreateShortplayJob(row *model.ShortplayJob) error
	RunningShortplayJob(kind string) (*model.ShortplayJob, error)
	OrphanedShortplayJob(kind string, staleBefore time.Time) (*model.ShortplayJob, error)
	ShortplayJobTasks(shortplayJobID, userID, projectID, taskType string) ([]model.Task, error)
	LinkShortplayJobTask(id, taskID string, staleBefore time.Time) (bool, error)
	RestoreShortplayJobMediaRunning(job *model.ShortplayJob) error
	FailOrphanedShortplayJob(id, lastError, payloadJSON string, staleBefore time.Time) (bool, error)
	FinishShortplayJob(id, status, lastError, payloadJSON string) error
	FinishUnboundShortplayJob(id, status, lastError, payloadJSON string) (bool, error)
	ClaimShortplayJob(kind string) (*model.ShortplayJob, error)
	ReleaseShortplayJob(id string) error
	Transaction(fn func(Store) error) error

	Task(id string) (*model.Task, error)
	ResourceForUser(userID, id string) (*model.Resource, error)
}

// AssetImageWrite 是新图落库的字段集；与 repository 的同名类型逐字段一致。
type AssetImageWrite struct {
	ResourceID    string
	SourceImageID int
	Prompt        string `json:"prompt"`
	Appearance    string
}

// AssetAudioWrite 是新音色样本落库的字段集。
type AssetAudioWrite struct {
	ResourceID    string
	SourceAudioID int
	Prompt        string `json:"prompt"`
}

// ModelOption 是模型目录里的一个可用选择。
type ModelOption struct {
	Choice ModelChoice
}

// ImageRequest 是一次参考图生成的尺寸参数。
type ImageRequest struct {
	Size       string
	Resolution string
	Issue      string
}

// Apply 把尺寸参数写进任务 input.config。
func (r ImageRequest) Apply(config map[string]any) {
	if r.Size != "" {
		config["size"] = r.Size
	}
	if r.Resolution != "" {
		config["imageResolution"] = r.Resolution
	}
}

// TaskRequest 是短剧提交给任务控制面的参数；转换成 app 请求由组合层完成。
type TaskRequest struct {
	ProjectID      string          `json:"projectId"`
	Type           string          `json:"type"`
	Operation      string          `json:"operation"`
	Prompt         string          `json:"prompt"`
	LogicalModelID string          `json:"logicalModelId"`
	Model          string          `json:"model"`
	Input          json.RawMessage `json:"input"`
}

// CanvasCommitter 负责集画布的建行与资产卡写入。
type CanvasCommitter interface {
	CreateEpisodeCanvas(userID string, owner *model.Shortplay, episode *model.ShortplayEpisode) (bool, error)
	InjectCards(userID, canvasID string, cards []CardSnapshot) error
}

// Runtime 是短剧执行需要的外部能力；缺一不可的执行入口在调用时返回明确错误。
type Runtime interface {
	Canvas() CanvasCommitter
	ModelOptions(userID, capability string) ([]ModelOption, error)
	RequireModel(userID, capability string, choice ModelChoice) error
	ImageRequest(choice ModelChoice, ratio, tier string) ImageRequest
	WritingSkill(userID string, ref *SkillRef) (*production.WritingSkill, error)
	SubmitTaskForJob(job *model.ShortplayJob, userID string, req TaskRequest, payloadJSON string) (*model.Task, error)
	RunWorker(fn func(context.Context))
	IsDraining() bool
}

// ServiceOptions wires the shortplay execution service.
type ServiceOptions struct {
	Store   Store
	Runtime Runtime
	NewID   func() string
	Now     func() time.Time
}

// Service owns shortplay workbench execution state transitions.
type Service struct {
	store   Store
	runtime Runtime
	newID   func() string
	now     func() time.Time
}

// NewService validates dependencies.
func NewService(options ServiceOptions) (*Service, error) {
	if nilDependency(options.Store) {
		return nil, errors.New("shortplay: store is required")
	}
	if options.Runtime != nil && nilDependency(options.Runtime) {
		return nil, errors.New("shortplay: runtime is not configured")
	}
	newID := options.NewID
	if newID == nil {
		newID = kernel.NewID
	}
	now := options.Now
	if now == nil {
		now = time.Now
	}
	return &Service{store: options.Store, runtime: options.Runtime, newID: newID, now: now}, nil
}

func (s *Service) runtimeAvailable() error {
	if s == nil || nilDependency(s.runtime) || nilDependency(s.runtime.Canvas()) {
		return errors.New("shortplay: runtime is not configured")
	}
	return nil
}

// WithStore binds both persistence and canvas mutations to one checkpoint.
func (s *Service) WithStore(store Store, canvas CanvasCommitter) (*Service, error) {
	if err := s.available(); err != nil {
		return nil, err
	}
	if nilDependency(store) || nilDependency(canvas) || nilDependency(s.runtime) {
		return nil, errors.New("shortplay: scoped store, canvas and runtime are required")
	}
	runtime := scopedRuntime{Runtime: s.runtime, canvas: canvas}
	return NewService(ServiceOptions{Store: store, Runtime: runtime, NewID: s.newID, Now: s.now})
}

type scopedRuntime struct {
	Runtime
	canvas CanvasCommitter
}

func (r scopedRuntime) Canvas() CanvasCommitter { return r.canvas }

func (s *Service) canDispatch(ctx context.Context) bool {
	if s == nil || nilDependency(s.runtime) || s.runtime.IsDraining() {
		return false
	}
	if ctx == nil {
		return true
	}
	select {
	case <-ctx.Done():
		return false
	default:
		return true
	}
}

// nilDependency rejects typed nil implementations before invoking a port.
func nilDependency(port any) bool {
	if port == nil {
		return true
	}
	value := reflect.ValueOf(port)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	}
	return false
}
