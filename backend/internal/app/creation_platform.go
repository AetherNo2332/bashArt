package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	step14task "yingce/backend/internal/task"

	"yingce/backend/internal/canvas/contract"
	cp "yingce/backend/internal/creationplatform"
	cpstore "yingce/backend/internal/creationplatform/store"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

// creationPlatform 是 cp.Platform 在组合根里的适配器：HTTP 适配层与 Go 业务编排都调用它。
// 生成网关（准入、计价、落库）在这里实现；读侧、等待、动作、幂等回放与 Submit/Quote/Models
// 的合同校验由 cp.Service 经窄端口完成，不建立第二条执行路径。
type creationPlatform struct {
	s *Service
}

// CreationPlatform 返回平台内部创作能力入口。
func (s *Service) CreationPlatform() cp.Platform { return &creationPlatform{s: s} }

var _ cp.Platform = (*creationPlatform)(nil)
var _ cp.GenerationGateway = (*creationPlatform)(nil)

// core 装配合同服务。适配器无状态，端口实现只持有 *Service，按调用装配成本可忽略。
func (p *creationPlatform) core() *cp.Service {
	return cp.NewService(
		platformSubmissions{s: p.s}, platformTasks{s: p.s}, platformEventStore{s: p.s},
		platformControl{s: p.s}, platformAccounts{s: p.s}, p,
	)
}

// platformTaskRequest 把合同请求翻译为既有任务输入。只写入能力参数、稳定资源引用与业务元数据；
// 协议、价格档、上游模型标识和凭据由 CreateTask 从服务端目录重建。
func (p *creationPlatform) platformTaskRequest(userID string, req cp.GenerationRequest) (CreateTaskRequest, error) {
	capability := string(req.Capability)
	config := map[string]any{}
	if req.Model.LogicalModelID == "" {
		config["channelId"], config["model"] = strings.TrimSpace(req.Model.ChannelID), strings.TrimSpace(req.Model.ModelKey)
	}
	options := map[string]any{}
	// 文本默认流式：worker 把增量写入既有文本回放存储，SDK 可从 /tasks/:id/text-deltas 断线续读。
	textOptions := map[string]any{"stream": true}
	for key, value := range req.Parameters {
		switch {
		case capability == "text" && key == "maxTokens":
			textOptions["maxOutputTokens"] = value
		case capability == "text" && key == "stream":
			textOptions["stream"] = value
		case capability == "text" && key == "systemPrompt":
			config["systemPrompt"] = providerConfigOptionValue(value)
		case generation.IsCapabilityOptionFor(capability, generation.CanonicalModelOptionName(capability, key)):
			name := generation.CanonicalModelOptionName(capability, key)
			config[name] = providerConfigOptionValue(value)
			options[name] = value
		default:
			return CreateTaskRequest{}, cp.NewError(cp.CodeInvalidRequest, "不支持的生成参数："+key)
		}
	}
	metadata := map[string]any{"source": "creation_platform", "application": req.Business.Application}
	input := map[string]any{
		"mode": capability, "prompt": strings.TrimSpace(req.Prompt), "config": config,
		"metadata": metadata,
	}
	if req.Model.LogicalModelID != "" && len(options) > 0 {
		input["capabilityOptions"] = options
	}
	if capability == "text" {
		input["textOptions"] = textOptions
	}
	if err := p.s.materializePlatformReferences(userID, req.Capability, req.References, input, metadata); err != nil {
		return CreateTaskRequest{}, err
	}
	// 未指定 operation 时留空，由模型能力声明的默认操作决定（例如视频的 text_to_video），不拿能力名充当操作名；
	// 视频任务在元数据里补充统一的 videoEditOperation，供声明式协议解析首尾帧与参考角色。
	operation := strings.TrimSpace(req.Operation)
	if req.Capability == cp.CapabilityVideo {
		metadata["videoEditOperation"] = cp.DeriveOperation(cp.CapabilityVideo, operation, req.References)
	}
	return CreateTaskRequest{
		Type: cp.TaskType(req.Capability), Operation: operation, Prompt: strings.TrimSpace(req.Prompt),
		Model: strings.TrimSpace(req.Model.ModelKey), LogicalModelID: strings.TrimSpace(req.Model.LogicalModelID),
		Input: input, TraceID: req.TraceID,
	}, nil
}

// Submit、Quote 与 Models 的合同校验和幂等回放由合同服务完成；这里只保留薄调用，
// 避免组合根出现第二条状态机。
func (p *creationPlatform) Submit(ctx context.Context, caller cp.Caller, req cp.GenerationRequest) (cp.SubmitReceipt, error) {
	return p.core().Submit(ctx, caller, req)
}

func (p *creationPlatform) Quote(ctx context.Context, caller cp.Caller, req cp.GenerationRequest) (cp.Quote, error) {
	return p.core().Quote(ctx, caller, req)
}

func (p *creationPlatform) Models(ctx context.Context, caller cp.Caller, capability cp.Capability) (cp.ModelCatalog, error) {
	return p.core().Models(ctx, caller, capability)
}

// 读侧、等待与动作由合同服务实现；这里只保留薄调用，避免组合根出现第二条状态机。
func (p *creationPlatform) Task(ctx context.Context, caller cp.Caller, taskID string) (cp.TaskSnapshot, error) {
	return p.core().Task(ctx, caller, taskID)
}

func (p *creationPlatform) Events(ctx context.Context, caller cp.Caller, query cp.EventQuery) (cp.EventPage, error) {
	return p.core().Events(ctx, caller, query)
}

func (p *creationPlatform) Cancel(ctx context.Context, caller cp.Caller, taskID string) (cp.TaskSnapshot, error) {
	return p.core().Cancel(ctx, caller, taskID)
}

func (p *creationPlatform) Retry(ctx context.Context, caller cp.Caller, taskID string) (cp.TaskSnapshot, error) {
	return p.core().Retry(ctx, caller, taskID)
}

func (p *creationPlatform) RecoverMedia(ctx context.Context, caller cp.Caller, taskID string) (cp.TaskSnapshot, error) {
	return p.core().RecoverMedia(ctx, caller, taskID)
}

func (p *creationPlatform) Balance(ctx context.Context, caller cp.Caller) (cp.CreditBalance, error) {
	return p.core().Balance(ctx, caller)
}

func (p *creationPlatform) BillingAggregate(ctx context.Context, caller cp.Caller, business cp.BusinessRef) (cp.BillingAggregate, error) {
	return p.core().BillingAggregate(ctx, caller, business)
}

// CreationPlatformError 供 HTTP 适配层把任意错误收敛为合同错误；无法归类时原样返回。
func CreationPlatformError(err error) error { return platformError(err) }

// platformError 把既有准入错误映射为稳定合同错误；已是合同错误的原样返回。
func platformError(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := cp.AsError(err); ok {
		return err
	}
	var modelErr *ModelError
	if errors.As(err, &modelErr) && modelErr != nil {
		switch modelErr.ErrorCode {
		case ErrCodeModelCapabilityNotSupported, ErrCodeModelPriceNotConfigured:
			return cp.NewError(cp.CodeModelNotSupported, modelErr.Error())
		default:
			return cp.NewError(cp.CodeModelUnavailable, modelErr.Error())
		}
	}
	if mapped := platformRepositoryError(err); mapped != nil {
		return mapped
	}
	var appErr *AppError
	if errors.As(err, &appErr) && appErr != nil {
		if mapped := platformAppError(appErr); mapped != nil {
			return mapped
		}
	}
	return err
}

func platformRepositoryError(err error) error {
	switch {
	case errors.Is(err, repository.ErrInsufficientCredits):
		return cp.NewError(cp.CodeInsufficientCredits, "积分不足")
	case errors.Is(err, repository.ErrActiveTaskLimit):
		return cp.NewError(cp.CodeActiveTaskLimit, "同时进行的任务已达上限")
	case errors.Is(err, repository.ErrLogicalModelUnavailable):
		return cp.NewError(cp.CodeModelUnavailable, "所选模型已停用或配置已更新")
	case errors.Is(err, repository.ErrBillingChargeLimit):
		return cp.NewError(cp.CodeCostLimitExceeded, "报价超过授权的费用上限")
	}
	return nil
}

func platformAppError(appErr *AppError) error {
	switch {
	case appErr.Status == 401:
		return cp.NewError(cp.CodeUnauthorized, appErr.Message)
	case appErr.Status == 403 && appErr.Reason == ReasonQuotaExceeded:
		return cp.NewError(cp.CodeInsufficientCredits, appErr.Message)
	case appErr.Status == 403:
		return cp.NewError(cp.CodeForbidden, appErr.Message)
	case appErr.Status == 404:
		return cp.NewError(cp.CodeNotFound, appErr.Message)
	case appErr.Status == 503:
		return cp.NewError(cp.CodeUnavailable, appErr.Message)
	case appErr.Status == 429:
		return cp.NewError(cp.CodeActiveTaskLimit, appErr.Message)
	case appErr.Status >= 400 && appErr.Status < 500:
		return cp.NewError(cp.CodeInvalidRequest, appErr.Message)
	}
	return nil
}

// platformActionError 把任务控制面的 4xx 拒绝收敛为 action_not_allowed；其余按合同错误映射。
func platformActionError(err error) error {
	if err == nil {
		return nil
	}
	var appErr *AppError
	if errors.As(err, &appErr) && appErr != nil && appErr.Status >= 400 && appErr.Status < 500 {
		return cp.NewError(cp.CodeActionNotAllowed, appErr.Message)
	}
	return platformError(err)
}

// platformSubmissions 实现 cp.SubmissionStore：读取幂等记录并解码业务归属。
type platformSubmissions struct{ s *Service }

func (a platformSubmissions) SubmissionForTask(userID, taskID string) (cp.SubmissionFacts, bool, error) {
	record, err := a.s.repo.PlatformSubmissionForTask(userID, taskID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cp.SubmissionFacts{}, false, nil
	}
	if err != nil {
		return cp.SubmissionFacts{}, false, err
	}
	return cpstore.SubmissionFacts(*record), true, nil
}

func (a platformSubmissions) SubmissionByKey(userID, application, key string) (cp.SubmissionFacts, bool, error) {
	record, err := a.s.repo.PlatformSubmissionByKey(userID, application, key)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cp.SubmissionFacts{}, false, nil
	}
	if err != nil {
		return cp.SubmissionFacts{}, false, err
	}
	return cpstore.SubmissionFacts(*record), true, nil
}

// platformTasks 实现 cp.TaskStore：任务与费用事实按用户过滤。
type platformTasks struct{ s *Service }

func (a platformTasks) Revision(taskID string) (int64, error) {
	return a.s.repo.PlatformTaskRevision(taskID)
}

func (a platformTasks) FactsForUser(userID, taskID string) (cp.TaskFacts, bool, error) {
	task, err := a.s.repo.TaskForUser(userID, taskID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cp.TaskFacts{}, false, nil
	}
	if err != nil {
		return cp.TaskFacts{}, false, err
	}
	return cpstore.TaskFacts(*task), true, nil
}

func (a platformTasks) BillingOrder(orderID string) (cp.BillingFacts, bool, error) {
	order, err := a.s.repo.BillingOrder(orderID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cp.BillingFacts{}, false, nil
	}
	if err != nil {
		return cp.BillingFacts{}, false, err
	}
	return cpstore.BillingFacts(*order), true, nil
}

// platformEventStore 实现 cp.EventStore：事件查询始终带调用者身份。
type platformEventStore struct{ s *Service }

func (a platformEventStore) Watermarks() (int64, int64, error) {
	return a.s.repo.PlatformEventWatermarks()
}

func (a platformEventStore) Events(scope cp.EventScope) ([]cp.EventFacts, error) {
	rows, err := a.s.repo.PlatformEvents(repository.PlatformEventQuery{
		UserID: scope.UserID, TaskID: scope.TaskID, Application: scope.Application,
		ProjectRef: scope.ProjectID, After: scope.After, Limit: scope.Limit,
	})
	if err != nil {
		return nil, err
	}
	facts := make([]cp.EventFacts, 0, len(rows))
	for _, row := range rows {
		facts = append(facts, cpstore.EventFacts(row))
	}
	return facts, nil
}

// platformControl 实现 cp.TaskControl：动作仍进入既有取消、重试与媒体恢复入口。
type platformControl struct{ s *Service }

func (a platformControl) Cancel(ctx context.Context, userID, taskID string) error {
	_, err := a.s.CancelTask(ctx, userID, taskID)
	return platformActionError(err)
}

func (a platformControl) Retry(_ context.Context, userID, taskID string) error {
	_, err := a.s.RetryTask(userID, taskID)
	return platformActionError(err)
}

func (a platformControl) RecoverMedia(_ context.Context, userID, taskID string) error {
	_, err := a.s.RecoverTaskMedia(userID, taskID)
	return platformActionError(err)
}

func (a platformControl) WakeDispatcher() { a.s.wakeTaskDispatcher() }

// platformAccounts 实现 cp.AccountStore：额度与费用汇总都按用户范围读取。
type platformAccounts struct{ s *Service }

func (a platformAccounts) Balance(userID string) (cp.CreditBalance, error) {
	account, err := a.s.repo.CreditAccount(userID)
	if err != nil {
		return cp.CreditBalance{}, platformError(err)
	}
	return cp.CreditBalance{
		AvailableMicrocredits: account.AvailableMicrocredits,
		ReservedMicrocredits:  account.ReservedMicrocredits,
	}, nil
}

func (a platformAccounts) BillingAggregate(userID, application, projectID string) (cp.BillingAggregate, error) {
	totals, err := a.s.repo.PlatformBillingTotals(userID, application, projectID)
	if err != nil {
		return cp.BillingAggregate{}, platformError(err)
	}
	return cp.BillingAggregate{
		Application: application, ProjectID: projectID, TaskCount: totals.TaskCount,
		ReservedMicrocredits: totals.ReservedMicrocredits, ChargedMicrocredits: totals.ChargedMicrocredits,
		RefundedMicrocredits: totals.RefundedMicrocredits, PendingReviewCount: totals.PendingReviewCount,
	}, nil
}

// PrunePlatformTaskEvents 清理早于 before 的事件（保留每个任务的最新一条）。
func (s *Service) PrunePlatformTaskEvents(before time.Time) (int64, error) {
	return s.repo.PrunePlatformTaskEvents(before)
}

func (s *Service) startPlatformEventPrune(ctx context.Context) {
	s.runWorkerLoop(func(ctx context.Context) {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_, _ = s.PrunePlatformTaskEvents(time.Now().Add(-cp.EventRetention))
			}
		}
	})
}

// ModelCatalogFor 实现 cp.GenerationGateway：返回当前用户分组可见、可直接用于提交的模型选择。
// 目录本身复用既有 ModelCatalog / PublicLogicalModels，不另建可见性或价格规则。
func (p *creationPlatform) ModelCatalogFor(caller cp.Caller, capability cp.Capability) (cp.ModelCatalog, error) {
	access, err := p.s.userGroupAccess(caller.UserID)
	if err != nil {
		return cp.ModelCatalog{}, platformError(err)
	}
	intent := &logicalmodel.Intent{Capability: string(capability)}
	catalog := cp.ModelCatalog{Models: []cp.ModelOption{}}
	channels, err := p.s.publicSystemChannelCatalog(access, intent)
	if err != nil {
		return cp.ModelCatalog{}, platformError(err)
	}
	for _, channel := range channels {
		for _, item := range channel.Models {
			if analytics.NormalizeCapability(item.Capability) != string(capability) {
				continue
			}
			label := kernel.FirstNonEmpty(item.DisplayName, item.ModelKey)
			if name := strings.TrimSpace(kernel.FirstNonEmpty(channel.DisplayName, channel.Name)); name != "" {
				label = name + " · " + label
			}
			catalog.Models = append(catalog.Models, cp.ModelOption{
				Selection: cp.ModelSelection{ChannelID: channel.ID, ModelKey: item.ModelKey}, Capability: capability,
				Label: label, BillingMode: item.PricingMode, Available: item.Available,
			})
		}
	}
	frontend, err := p.s.Platform().FeatureEnabled(FeatureFrontendModels)
	if err != nil || !frontend {
		return catalog, err
	}
	logical, err := p.s.PublicLogicalModels(access, intent)
	if err != nil {
		return cp.ModelCatalog{}, platformError(err)
	}
	for _, item := range logical {
		if analytics.NormalizeCapability(item.Capability) != string(capability) {
			continue
		}
		catalog.Models = append(catalog.Models, cp.ModelOption{
			Selection: cp.ModelSelection{LogicalModelID: item.ID}, Capability: capability,
			Label: kernel.FirstNonEmpty(item.Name, item.Code), BillingMode: item.BillingMode, Available: true,
		})
	}
	return catalog, nil
}

func adapterApplication(value string) (string, error) {
	if strings.TrimSpace(value) == taskIdempotencyApplication {
		return taskIdempotencyApplication, nil
	}
	return cp.NormalizeApplication(value)
}

// adapterSubmission 是业务适配器（工作台、短剧、画布）经平台提交一条已解析任务的入参。
// 适配器在自己的解析器里完成业务校验（工具、模板、剧情段），平台负责幂等、准入、冻结、事件与快照。
type adapterSubmission struct {
	UserID   string
	Business cp.BusinessRef
	// Key 为空表示不做幂等（每次新建任务），用于保留“再生成一次”的旧语义。
	Key      string
	TaskReq  CreateTaskRequest
	DramaJob *model.DramaJob
}

// submitResolved 走与 Submit 相同的准备、提交与回放流程；返回落库后的任务行。
func (p *creationPlatform) submitResolved(in adapterSubmission) (*model.Task, bool, error) {
	application, err := adapterApplication(in.Business.Application)
	if err != nil {
		return nil, false, err
	}
	key := strings.TrimSpace(in.Key)
	if key == "" {
		key = "auto:" + newID()
	}
	fingerprint, err := taskSubmissionFingerprint(in.TaskReq)
	if err != nil {
		return nil, false, err
	}
	lookup := func() (*cp.SubmitReceipt, error) {
		return p.core().ExistingSubmission(in.UserID, application, key, fingerprint)
	}
	if replay, err := lookup(); replay != nil || err != nil {
		return p.replayedTask(in.UserID, replay, err)
	}
	task, order, err := p.prepareResolvedTask(in.UserID, in.TaskReq)
	if err == nil {
		err = p.commitPlatformTask(task, order, adapterSubmissionRecord(in, application, key, fingerprint), in.DramaJob)
	}
	if err != nil {
		replay, lookupErr := replayConcurrentWinner(lookup, err)
		if replay == nil && lookupErr != nil {
			return nil, false, lookupErr
		}
		return p.replayedTask(in.UserID, replay, lookupErr)
	}
	return taskForOutput(*task), false, nil
}

func (p *creationPlatform) replayedTask(userID string, replay *cp.SubmitReceipt, err error) (*model.Task, bool, error) {
	if err != nil {
		return nil, false, err
	}
	task, err := p.s.repo.TaskForUser(userID, replay.Snapshot.TaskID)
	if err != nil {
		return nil, false, err
	}
	return taskForOutput(*task), true, nil
}

func adapterSubmissionRecord(in adapterSubmission, application, key, fingerprint string) *model.PlatformSubmission {
	business, _ := json.Marshal(in.Business)
	return &model.PlatformSubmission{
		UserID: in.UserID, Application: application, IdempotencyKey: key, Fingerprint: fingerprint,
		Capability: step14task.CapabilityFromTaskType(in.TaskReq.Type), BusinessJSON: string(business),
		ProjectRef: in.Business.ProjectID, ObjectType: in.Business.ObjectType, ObjectID: in.Business.ObjectID, OperationID: in.Business.OperationID,
	}
}

// platformResources 实现 cp.ReferenceStore：仓储未找到归一为合同哨兵，其余错误原样返回。
type platformResources struct{ s *Service }

func (a platformResources) ResourceForUser(userID, resourceID string) (*model.Resource, error) {
	resource, err := a.s.repo.ResourceForUser(userID, resourceID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, cp.ErrReferenceNotFound
	}
	return resource, err
}

func (s *Service) referenceService() *cp.ReferenceService {
	return cp.NewReferenceService(platformResources{s: s})
}

func (s *Service) loadOwnedReadyResource(userID, resourceID, expectedKind string) (*model.Resource, error) {
	return s.referenceService().LoadOwnedReadyResource(userID, resourceID, expectedKind)
}

func (s *Service) materializePlatformReferences(userID string, capability cp.Capability, references []cp.ReferenceResource, input map[string]any, metadata map[string]any) error {
	return s.referenceService().MaterializeReferences(userID, capability, references, input, metadata)
}

func (s *Service) hydrateTaskMediaReferences(userID string, input map[string]any) error {
	err := s.referenceService().HydrateTaskMediaReferences(userID, input)
	if platformErr, ok := cp.AsError(err); ok {
		return BadAuthRequest(platformErr.Message)
	}
	return creationError(err)
}

func referencesFromTaskInput(refs map[string]any) []cp.ReferenceResource {
	return cp.ReferencesFromTaskInput(refs)
}

func applyStoryboardBindingMetadata(metadata, refs map[string]any, bindings []contract.ReferenceBinding) {
	cp.ApplyStoryboardBindingMetadata(metadata, refs, bindings)
}

func (s *Service) validateCreationTextReferences(channelID string, resolved map[string]any, task *model.Task, prepared *creationTaskPreparation) error {
	var typed canvasGenerationInput
	if err := json.Unmarshal([]byte(task.InputJSON), &typed); err != nil {
		return err
	}
	if len(typed.ReferenceImages) > 0 {
		var cm *model.ChannelModel
		if prepared != nil {
			cm = prepared.ChannelModel
		}
		if cm == nil {
			var err error
			cm, err = s.repo.ChannelModelByKey(channelID, stringValue(resolved["model"]))
			if err != nil {
				return err
			}
		}
		profile, err := generation.DecodeModelCapabilityConfig(cm.CapabilityConfigJSON)
		if err != nil || profile == nil || profile.Text == nil || profile.Text.References.MaxImages < len(typed.ReferenceImages) {
			return BadAuthRequest("当前文本模型未配置足够的图片理解能力")
		}
	}
	return validateAgentResourcePlaceholders(typed)
}
