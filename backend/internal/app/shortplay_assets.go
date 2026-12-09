package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"

	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/shortplay"
	shortplaypersist "yingce/backend/internal/shortplay/persistence"
	taskmod "yingce/backend/internal/task"
	shortplayadapter "yingce/backend/internal/taskadapters/shortplay"

	"gorm.io/gorm"
)

// 短剧执行编排已迁入 internal/shortplay.Service；本文件只保留组合层接线：
// repository 窄 Store、任务/模型/画布端口、handler 入口与既有 Agent 工具函数。
// service.go 的 worker 调用与 cmd/server 的结果写入器仍要求 app 上有这两个入口。

// shortplayService 构造一次领域服务；无状态，按调用创建。
func (s *Service) shortplayService() (*shortplay.Service, error) {
	return shortplay.NewService(shortplay.ServiceOptions{
		Store:   shortplaypersist.Store{Repository: s.repo},
		Runtime: shortplayRuntime{service: s},
		NewID:   newID,
	})
}

func shortplayServiceForRepo(repo *repository.Repository) (*shortplay.Service, error) {
	return shortplay.NewService(shortplay.ServiceOptions{
		Store:   shortplaypersist.Store{Repository: repo},
		Runtime: shortplayRuntime{service: &Service{repo: repo}},
		NewID:   newID,
	})
}

// --- 外部能力端口 -------------------------------------------------------

type shortplayRuntime struct {
	service *Service
}

func (r shortplayRuntime) Canvas() shortplay.CanvasCommitter {
	return shortplayCanvas{service: r.service}
}

func shortplayDramaChoice(choice shortplay.ModelChoice) DramaModelChoice {
	return DramaModelChoice{
		LogicalModelID: choice.LogicalModelID,
		ChannelID:      choice.ChannelID,
		ModelKey:       choice.ModelKey,
		Label:          choice.Label,
	}
}

func (r shortplayRuntime) ModelOptions(userID, capability string) ([]shortplay.ModelOption, error) {
	options, _, err := r.service.dramaModelOptions(userID, capability)
	if err != nil {
		return nil, err
	}
	result := make([]shortplay.ModelOption, 0, len(options))
	for _, option := range options {
		result = append(result, shortplay.ModelOption{Choice: shortplay.ModelChoice{
			LogicalModelID: option.Choice.LogicalModelID,
			ChannelID:      option.Choice.ChannelID,
			ModelKey:       option.Choice.ModelKey,
			Label:          option.Choice.Label,
		}})
	}
	return result, nil
}

func (r shortplayRuntime) RequireModel(userID, capability string, choice shortplay.ModelChoice) error {
	return r.service.requireDramaModelOption(userID, capability, shortplayDramaChoice(choice))
}

func (r shortplayRuntime) ImageRequest(choice shortplay.ModelChoice, ratio, tier string) shortplay.ImageRequest {
	request := r.service.dramaImageRequestFor(shortplayDramaChoice(choice), ratio, tier)
	return shortplay.ImageRequest{Size: request.Size, Resolution: request.Resolution, Issue: request.Issue}
}

func (r shortplayRuntime) WritingSkill(userID string, ref *shortplay.SkillRef) (*production.WritingSkill, error) {
	return r.service.dramaWritingSkill(userID, &DramaSkillRef{SkillID: ref.SkillID, SkillName: ref.SkillName, Path: ref.Path}, "资产提取")
}

func (r shortplayRuntime) SubmitTaskForJob(job *model.ShortplayJob, userID string, req shortplay.TaskRequest, payloadJSON string) (*model.Task, error) {
	return r.service.submitShortplayTaskForJob(job, userID, CreateTaskRequest{
		ProjectID: req.ProjectID, Type: req.Type, Operation: req.Operation, Prompt: req.Prompt,
		LogicalModelID: req.LogicalModelID, Model: req.Model, Input: req.Input,
	}, payloadJSON)
}

func (r shortplayRuntime) RunWorker(fn func(context.Context)) {
	r.service.runWorkerLoop(fn)
}

func (r shortplayRuntime) IsDraining() bool {
	return r.service.IsDraining()
}

// shortplayCanvas 实现集画布建行与资产卡写入；commands 合同留在组合层。
type shortplayCanvas struct {
	service *Service
}

func (c shortplayCanvas) CreateEpisodeCanvas(userID string, owner *model.Shortplay, episode *model.ShortplayEpisode) (bool, error) {
	cmds, _ := c.service.CanvasCommandServices()
	raw := shortplay.EpisodeCanvasPayloadJSON(newID(), episode.Title, episode.ScriptText, time.Now())
	var doc commands.Document
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return false, err
	}
	projectID, title := owner.ProjectID, episode.Title
	res, err := cmds.CommitDocument(context.Background(), commands.DocumentCommitRequest{
		// 统一身份口径：主体只能由 authz 铸造，或由 task.ExecutionLease 派生。
		// 本直调点仍属 ID-08 迁移债务，退出阶段 R6。
		Principal:   identity.Principal{ID: userID, OwnerID: userID, Role: "owner", Scopes: []string{"canvas.read", "canvas.write"}},
		CanvasID:    episode.CanvasID,
		ClientID:    "program:shortplay",
		Surface:     repository.CanvasChangeSurfaceProgram,
		Actor:       repository.CanvasChangeActorBrowser,
		LeaseHolder: repository.LeaseHolder{Kind: repository.LeaseHolderBrowser},
		AllowCreate: true,
		CreateOnly:  true,
		Mutate: func(_ *repository.Repository, _ *model.CanvasProject, _ commands.Document, now time.Time) (commands.DocumentCommitMutation, error) {
			doc["createdAt"] = now.UTC().Format(time.RFC3339Nano)
			doc["updatedAt"] = now.UTC().Format(time.RFC3339Nano)
			doc["projectId"] = projectID
			doc["title"] = title
			return commands.DocumentCommitMutation{
				Document:  doc,
				ProjectID: &projectID,
				Title:     &title,
			}, nil
		},
	})
	if err != nil {
		if errors.Is(err, repository.ErrCanvasRevisionConflict) {
			if _, findErr := c.service.repo.CanvasProjectForUser(userID, episode.CanvasID); findErr == nil {
				return false, nil
			}
		}
		return false, err
	}
	return res.Created, nil
}

func (c shortplayCanvas) InjectCards(userID, canvasID string, cards []shortplay.CardSnapshot) error {
	if len(cards) == 0 {
		return nil
	}
	cmds, _ := c.service.CanvasCommandServices()
	_, err := cmds.CommitDocument(context.Background(), commands.DocumentCommitRequest{
		// 统一身份口径：主体只能由 authz 铸造，或由 task.ExecutionLease 派生。
		Principal:   identity.Principal{ID: userID, OwnerID: userID, Role: "owner", Scopes: []string{"canvas.read", "canvas.write"}},
		CanvasID:    canvasID,
		ClientID:    "program:shortplay-cards",
		Surface:     repository.CanvasChangeSurfaceProgram,
		Actor:       repository.CanvasChangeActorBrowser,
		LeaseHolder: repository.LeaseHolder{Kind: repository.LeaseHolderBrowser},
		Mutate: func(_ *repository.Repository, _ *model.CanvasProject, beforeDoc commands.Document, now time.Time) (commands.DocumentCommitMutation, error) {
			changed, err := shortplay.InjectCardsIntoDocument(beforeDoc, cards, now)
			if err != nil {
				return commands.DocumentCommitMutation{}, err
			}
			if !changed {
				return commands.DocumentCommitMutation{NoOp: true}, nil
			}
			return commands.DocumentCommitMutation{Document: beforeDoc, PreserveTitle: true}, nil
		},
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	return err
}

// --- HTTP 入口与错误映射 ------------------------------------------------

func shortplayError(err error) error {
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

func (s *Service) CreateShortplay(userID string, req shortplay.CreateShortplayRequest) (shortplay.ShortplaySummary, error) {
	svc, err := s.shortplayService()
	if err != nil {
		return shortplay.ShortplaySummary{}, err
	}
	result, err := svc.CreateShortplay(userID, req)
	return result, shortplayError(err)
}

func (s *Service) ListShortplays(userID string) ([]shortplay.ShortplayListItem, error) {
	svc, err := s.shortplayService()
	if err != nil {
		return nil, err
	}
	items, err := svc.ListShortplays(userID)
	return items, shortplayError(err)
}

func (s *Service) ShortplayDetail(userID, projectID string) (shortplay.ShortplayDetail, error) {
	svc, err := s.shortplayService()
	if err != nil {
		return shortplay.ShortplayDetail{}, err
	}
	detail, err := svc.ShortplayDetail(userID, projectID)
	return detail, shortplayError(err)
}

func (s *Service) ShortplayAssets(userID, idOrProject string) ([]shortplay.AssetSummary, error) {
	svc, err := s.shortplayService()
	if err != nil {
		return nil, err
	}
	items, err := svc.ListAssets(userID, idOrProject)
	return items, shortplayError(err)
}

func (s *Service) UpsertShortplayAsset(userID, idOrProject string, req shortplay.UpsertAssetRequest) (shortplay.AssetSummary, error) {
	svc, err := s.shortplayService()
	if err != nil {
		return shortplay.AssetSummary{}, err
	}
	item, err := svc.UpsertAsset(userID, idOrProject, req)
	return item, shortplayError(err)
}

func (s *Service) EnsureShortplayEpisodeCanvas(userID, idOrProject, episodeID string) (shortplay.EnsureCanvasResult, error) {
	svc, err := s.shortplayService()
	if err != nil {
		return shortplay.EnsureCanvasResult{}, err
	}
	result, err := svc.EnsureEpisodeCanvas(userID, idOrProject, episodeID)
	return result, shortplayError(err)
}

func (s *Service) ShortplayByCanvas(userID, canvasID string) (shortplay.CanvasBinding, bool, error) {
	svc, err := s.shortplayService()
	if err != nil {
		return shortplay.CanvasBinding{}, false, err
	}
	binding, found, err := svc.ByCanvas(userID, canvasID)
	return binding, found, shortplayError(err)
}

func (s *Service) QueueShortplayExtract(userID, idOrProject string) (shortplay.ExtractQueueResult, error) {
	svc, err := s.shortplayService()
	if err != nil {
		return shortplay.ExtractQueueResult{}, err
	}
	result, err := svc.QueueExtract(userID, idOrProject)
	return result, shortplayError(err)
}

func (s *Service) QueueShortplayAssetImages(userID, idOrProject string, req shortplay.QueueAssetImagesRequest) (shortplay.ImageQueueResult, error) {
	svc, err := s.shortplayService()
	if err != nil {
		return shortplay.ImageQueueResult{}, err
	}
	result, err := svc.QueueAssetImages(userID, idOrProject, req)
	return result, shortplayError(err)
}

func (s *Service) QueueShortplayAssetAudio(userID, idOrProject string, req shortplay.QueueAssetAudioRequest) (shortplay.AudioQueueResult, error) {
	svc, err := s.shortplayService()
	if err != nil {
		return shortplay.AudioQueueResult{}, err
	}
	result, err := svc.QueueAssetAudio(userID, idOrProject, req)
	return result, shortplayError(err)
}

func (s *Service) PlaceShortplayAssetCards(userID, ref, episodeID string, req shortplay.PlaceAssetRequest) (shortplay.PlaceAssetResult, error) {
	svc, err := s.shortplayService()
	if err != nil {
		return shortplay.PlaceAssetResult{}, err
	}
	result, err := svc.PlaceAssetCards(userID, ref, episodeID, req)
	return result, shortplayError(err)
}

func (s *Service) AdoptShortplayAsset(userID, ref string, req shortplay.AdoptAssetRequest) (shortplay.AdoptAssetResult, error) {
	svc, err := s.shortplayService()
	if err != nil {
		return shortplay.AdoptAssetResult{}, err
	}
	result, err := svc.AdoptAsset(userID, ref, req)
	return result, shortplayError(err)
}

func (s *Service) ApplyShortplayAssetImageFromCanvas(userID, canvasID string, assetID int, resourceID string) (shortplay.AssetSummary, bool, error) {
	svc, err := s.shortplayService()
	if err != nil {
		return shortplay.AssetSummary{}, false, err
	}
	item, applied, err := svc.ApplyAssetImageFromCanvas(userID, canvasID, assetID, resourceID)
	return item, applied, shortplayError(err)
}

func (s *Service) UpdateShortplaySettings(userID, projectID string, raw json.RawMessage) (shortplay.SettingsUpdateResult, error) {
	svc, err := s.shortplayService()
	if err != nil {
		return shortplay.SettingsUpdateResult{}, err
	}
	result, err := svc.UpdateSettings(userID, projectID, raw)
	return result, shortplayError(err)
}

// --- 后台 worker 与测试入口 --------------------------------------------

func (s *Service) startShortplayExtractWorker() {
	svc, err := s.shortplayService()
	if err != nil {
		return
	}
	svc.StartWorker()
}

func (s *Service) SetShortplayTaskHook(hook func(userID string, req CreateTaskRequest) (*model.Task, error)) {
	s.shortplayTaskMu.Lock()
	defer s.shortplayTaskMu.Unlock()
	s.shortplayTaskHook = hook
}

func (s *Service) submitShortplayTask(userID string, req CreateTaskRequest) (*model.Task, bool, error) {
	s.shortplayTaskMu.Lock()
	hook := s.shortplayTaskHook
	s.shortplayTaskMu.Unlock()
	if hook != nil {
		task, err := hook(userID, req)
		return task, true, err
	}
	task, err := s.CreateTask(userID, req)
	if err == nil {
		s.wakeTaskDispatcher()
	}
	return task, false, err
}

// --- 结果写入器与提交控制面 --------------------------------------------

var errShortplayTaskCreatedWithoutBinding = errors.New("短剧任务创建未在同一事务内绑定 job")

// submitShortplayTaskForJob 把任务创建与 job.taskId 绑定放在同一个数据库事务里。
func (s *Service) submitShortplayTaskForJob(job *model.ShortplayJob, userID string, req CreateTaskRequest, payloadJSON string) (*model.Task, error) {
	controlHook, err := s.shortplaySubmissionControl(job, userID)
	if err != nil {
		return nil, err
	}
	linkedInCreate := false
	req.afterTaskCreate = func(repo *repository.Repository, task *model.Task) error {
		if controlHook != nil {
			if err := controlHook(repo, task); err != nil {
				return err
			}
		}
		applied, err := repo.LinkShortplayJobTaskIfEmpty(job.ID, task.ID, payloadJSON)
		if err != nil {
			return err
		}
		if !applied {
			return repository.ErrShortplayJobNotSubmitting
		}
		if err := projectShortplayJobMediaStatus(repo, job, payloadJSON, shortplay.ImageRunning); err != nil {
			return err
		}
		linkedInCreate = true
		return nil
	}
	task, usedTestHook, err := s.submitShortplayTask(userID, req)
	if err != nil {
		return nil, err
	}
	if !linkedInCreate {
		if !usedTestHook {
			return nil, errShortplayTaskCreatedWithoutBinding
		}
		if linkErr := s.repo.Transaction(func(repo *repository.Repository) error { return req.afterTaskCreate(repo, task) }); linkErr != nil {
			return nil, linkErr
		}
	}
	job.TaskID = task.ID
	job.Status = shortplay.JobRunning
	job.UpdatedAt = time.Now()
	if payloadJSON != "" {
		job.PayloadJSON = payloadJSON
	}
	return task, nil
}

// shortplaySubmissionControl 为一次短剧提交铸造控制面授权，并返回把
// task_control_bindings 写入任务创建事务的钩子。
func (s *Service) shortplaySubmissionControl(job *model.ShortplayJob, userID string) (repository.TaskCreateHook, error) {
	if s.taskControl == nil {
		return nil, nil
	}
	principal, err := s.TaskPrincipal(userID)
	if err != nil {
		return nil, err
	}
	grant, err := s.taskControl.GrantForTarget(context.Background(), principal, shortplayadapter.Target(job.ShortplayID))
	if err != nil {
		return nil, err
	}
	return func(repo *repository.Repository, task *model.Task) error {
		binding, err := shortplayadapter.Binding(task, grant, time.Now())
		if err != nil {
			return err
		}
		return repo.CreateTaskControlBinding(binding)
	}, nil
}

func projectShortplayJobMediaStatus(repo *repository.Repository, job *model.ShortplayJob, payload, status string) error {
	switch job.Kind {
	case shortplay.JobAssetImage:
		return repo.UpdateShortplayAssetImageStatus(job.ShortplayID, shortplay.ParseAssetImageJob(payload).AssetID, status)
	case shortplay.JobAssetAudio:
		return repo.UpdateShortplayAssetAudioStatus(job.ShortplayID, shortplay.ParseAssetAudioJob(payload).AssetID, status)
	default:
		return nil
	}
}

func (s *Service) ShortplayTaskResultApplier() shortplayadapter.ResultApplier {
	return shortplayTaskResultApplier{service: s}
}

type shortplayTaskResultApplier struct {
	service *Service
}

func (a shortplayTaskResultApplier) ApplyTaskResult(ctx context.Context, lease taskmod.ExecutionLease) error {
	if a.service == nil || a.service.repo == nil {
		return errors.New("shortplay applier: service repository is unavailable")
	}
	if ctx == nil || ctx.Err() != nil {
		return errors.New("shortplay applier: context is not active")
	}
	if lease.Target.Kind != shortplayadapter.KindShortplay || strings.TrimSpace(lease.Target.ID) == "" {
		return errors.New("shortplay applier: execution lease target is not a shortplay work")
	}
	svc, err := a.service.shortplayService()
	if err != nil {
		return err
	}
	return svc.ApplyTaskResult(ctx, lease.Target.ID, lease.Owner.ID, string(lease.TaskID))
}

// --- Agent 工具 ---------------------------------------------------------

type shortplayAgentAsset = shortplay.AgentAsset

func cloudAgentListShortplayAssets(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall) (any, error) {
	if state == nil || strings.TrimSpace(state.Request.CanvasID) == "" {
		return nil, BadAuthRequest("短剧资产工具需要当前画布")
	}
	var query shortplay.AgentAssetQuery
	if strings.TrimSpace(call.Function.Arguments) != "" {
		if err := json.Unmarshal([]byte(call.Function.Arguments), &query); err != nil {
			return nil, BadAuthRequest("短剧资产参数不是合法 JSON")
		}
	}
	svc, err := shortplayServiceForRepo(repo)
	if err != nil {
		return nil, err
	}
	return svc.ListAgentAssets(userID, state.Request.CanvasID, query)
}

func (s *Service) cloudAgentShortplayCanvas(userID string, canvas *model.CanvasProject) bool {
	svc, err := s.shortplayService()
	if err != nil {
		return false
	}
	return svc.CanvasIsShortplay(userID, canvas)
}

func cloudAgentShortplayAssetSchema() map[string]any {
	return shortplay.AssetToolSchema()
}

type cloudAgentShortplayAssetPlan struct {
	Preview cloudAgentApprovalPreview
}

func prepareCloudAgentShortplayAsset(repo *repository.Repository, userID, canvasID string, call cloudAgentCall) (*cloudAgentShortplayAssetPlan, error) {
	svc, err := shortplayServiceForRepo(repo)
	if err != nil {
		return nil, err
	}
	plan, err := svc.PrepareAgentAsset(userID, canvasID, call.Function.Arguments)
	if err != nil {
		return nil, shortplayAgentError(err)
	}
	return &cloudAgentShortplayAssetPlan{Preview: shortplayApprovalPreview(plan.Preview)}, nil
}

func applyCloudAgentShortplayAsset(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, _ RuntimePolicySetting) (any, error) {
	svc, err := shortplayServiceForRepo(repo)
	if err != nil {
		return nil, err
	}
	result, err := svc.ApplyAgentAsset(userID, canvasID, call.Function.Arguments)
	return result, shortplayAgentError(err)
}

func shortplayApprovalPreview(preview shortplay.ApprovalPreview) cloudAgentApprovalPreview {
	items := make([]cloudAgentApprovalPreviewItem, 0, len(preview.Items))
	for _, item := range preview.Items {
		items = append(items, cloudAgentApprovalPreviewItem{
			Operation: item.Operation, NodeTitle: item.NodeTitle, NodeType: item.NodeType,
			NodeTypeLabel: item.NodeTypeLabel, Summary: item.Summary,
		})
	}
	return cloudAgentApprovalPreview{Kind: preview.Kind, Title: preview.Title, Description: preview.Description, Items: items}
}

func shortplayAgentError(err error) error {
	if err == nil {
		return nil
	}
	var validation *shortplay.ValidationError
	if errors.As(err, &validation) {
		return canvasruntime.NewArgumentError(BadAuthRequest(validation.Message))
	}
	return shortplayError(err)
}
