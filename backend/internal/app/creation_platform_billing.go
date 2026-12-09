package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/providercatalog"

	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
	"yingce/backend/internal/workbench"

	"gorm.io/gorm"
)

// PrepareSubmission 实现 cp.GenerationGateway：完成准入、计价、费用授权与提交事务。
// 失败先收敛为合同错误，平台再判断同键并发赢家。
func (p *creationPlatform) PrepareSubmission(caller cp.Caller, application string, req cp.GenerationRequest) (string, error) {
	task, order, err := p.preparePlatformTask(caller.UserID, req)
	if err != nil {
		return "", err
	}
	if err := p.applyCostAuthorization(req, task, order); err != nil {
		return "", err
	}
	if err := p.commitPlatformTask(task, order, platformSubmissionRecord(caller.UserID, application, req)); err != nil {
		return "", platformError(err)
	}
	return task.ID, nil
}

// QuoteFor 实现 cp.GenerationGateway：与提交共用模型解析与计价，不冻结、不派发。
func (p *creationPlatform) QuoteFor(caller cp.Caller, req cp.GenerationRequest) (cp.Quote, error) {
	task, order, err := p.preparePlatformTask(caller.UserID, req)
	if err != nil {
		return cp.Quote{}, err
	}
	return p.quoteFor(req, task, order)
}

// applyCostAuthorization 把单次费用上限写入费用订单（由冻结与结算校验执行），并核对报价签名。
// 报价签名覆盖渠道、价格档、分组与计费设置；价格或规格变化后签名不同，返回 quote_expired。
func (p *creationPlatform) applyCostAuthorization(req cp.GenerationRequest, task *model.Task, order *model.BillingOrder) error {
	if req.Cost.MaxMicrocredits != nil {
		limit := *req.Cost.MaxMicrocredits
		amount := int64(0)
		if order != nil {
			amount = order.AmountMicrocredits
		}
		if !cp.WithinCostLimit(amount, &limit) {
			return cp.NewError(cp.CodeCostLimitExceeded, "报价超过授权的费用上限，尚未创建任务或冻结费用")
		}
		if order != nil {
			order.ChargeLimitSet, order.ChargeLimitMicrocredits = true, limit
		}
		task.AuthorizedChargeMicrocredits = limit
	}
	if strings.TrimSpace(req.Cost.QuoteHash) == "" {
		return nil
	}
	quote, err := p.quoteFor(req, task, order)
	if err != nil {
		return err
	}
	if quote.QuoteHash != strings.TrimSpace(req.Cost.QuoteHash) {
		return cp.NewError(cp.CodeQuoteExpired, "报价已失效，请重新报价确认")
	}
	return nil
}

// quoteFor 计算与提交同口径的报价：同一次模型解析、同一份费用订单与价格签名。
func (p *creationPlatform) quoteFor(req cp.GenerationRequest, task *model.Task, order *model.BillingOrder) (cp.Quote, error) {
	signature, err := p.s.repo.PlatformPriceSignature(task, strings.TrimSpace(req.Model.ChannelID), strings.TrimSpace(req.Model.ModelKey))
	if err != nil {
		return cp.Quote{}, platformError(err)
	}
	pricing := cp.PricingFacts{ModelLabel: task.Model}
	if order != nil {
		pricing.HasOrder = true
		pricing.BillingMode, pricing.Quantity = order.BillingMode, order.Quantity
		pricing.AmountMicrocredits = order.AmountMicrocredits
	}
	return cp.BuildQuote(req, signature, pricing, time.Now()), nil
}

// preparePlatformTask 用既有 CreateTask 的准备模式完成模型解析、能力校验与计价，不写库、不冻结。
func (p *creationPlatform) preparePlatformTask(userID string, req cp.GenerationRequest) (*model.Task, *model.BillingOrder, error) {
	taskReq, err := p.platformTaskRequest(userID, req)
	if err != nil {
		return nil, nil, platformError(err)
	}
	return p.prepareResolvedTask(userID, taskReq)
}

// prepareResolvedTask 对已解析的任务请求做准入与计价，不写库、不冻结；业务适配器（如工作台）直接调用它。
func (p *creationPlatform) prepareResolvedTask(userID string, taskReq CreateTaskRequest) (*model.Task, *model.BillingOrder, error) {
	prepared := &creationTaskPreparation{}
	taskReq.creationPrepare = prepared
	task, err := p.s.CreateTask(userID, taskReq)
	if err != nil {
		return nil, nil, platformError(err)
	}
	return task, prepared.Order, nil
}

// commitPlatformTask 在一个事务里冻结费用、写任务与提交记录；提交成功后才唤醒 worker。
func (p *creationPlatform) commitPlatformTask(task *model.Task, order *model.BillingOrder, record *model.PlatformSubmission, dramaJob ...*model.DramaJob) error {
	var input map[string]any
	decoder := json.NewDecoder(strings.NewReader(task.InputJSON))
	decoder.UseNumber()
	if err := decoder.Decode(&input); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err != nil {
			return err
		}
		return errors.New("task input contains trailing JSON")
	}
	if err := p.s.protectTaskSecrets(input); err != nil {
		return err
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		return err
	}
	task.InputJSON = string(encoded)
	if len(dramaJob) == 1 && dramaJob[0] != nil {
		_, err := p.s.persistDramaTask(dramaJob[0], task, order, record)
		return err
	}
	// Ecommerce-agent 策划提交经平台落库时同样写控制面绑定；其他平台任务返回 nil 钩子。
	controlHook, err := p.s.EcommercePlatformTaskHook(task)
	if err != nil {
		return err
	}
	if order != nil {
		task.BillingOrderID = order.ID
	}
	policy, err := p.s.Platform().RuntimePolicy()
	if err != nil {
		return err
	}
	if err := p.s.createTaskWithinStorageQuota(task, order, policy, controlHook, record); err != nil {
		return err
	}
	p.s.AnalyticsApplication.RecordActivity(task.UserID, "task", 1)
	if task.Status == model.TaskStatusTextReplay {
		_ = sLogTextReplay(p.s, task.UserID, task.ID)
	} else {
		_ = p.s.log(task.UserID, task.ID, "info", "任务已进入队列", "")
	}
	return nil
}

func sLogTextReplay(s *Service, userID, taskID string) error {
	return s.log(userID, taskID, "info", "文本持久化任务已创建（前端自管）", "")
}

func platformSubmissionRecord(userID, application string, req cp.GenerationRequest) *model.PlatformSubmission {
	business, _ := json.Marshal(req.Business)
	record := &model.PlatformSubmission{
		UserID: userID, Application: application, IdempotencyKey: strings.TrimSpace(req.IdempotencyKey),
		Fingerprint: req.Fingerprint(), Capability: string(req.Capability), BusinessJSON: string(business),
		ProjectRef: req.Business.ProjectID, ObjectType: req.Business.ObjectType, ObjectID: req.Business.ObjectID, OperationID: req.Business.OperationID,
	}
	if req.Cost.MaxMicrocredits != nil {
		record.MaxChargeSet, record.MaxChargeMicrocredits = true, *req.Cost.MaxMicrocredits
	}
	return record
}

// replayConcurrentWinner 处理查过幂等记录之后的任何失败：同键的并发请求可能已经成功提交，
// 它占用的活动名额或额度会让本请求在准备、授权或提交阶段被拒。此时按同一指纹回放赢家，
// 内容不同则返回冲突；没有赢家才把原错误映射为合同错误返回。
func replayConcurrentWinner(lookup func() (*cp.SubmitReceipt, error), cause error) (*cp.SubmitReceipt, error) {
	if replay, err := lookup(); replay != nil || err != nil {
		return replay, err
	}
	return nil, platformError(cause)
}

// applyPlatformRetryCap 让平台任务的重试沿用提交时授权的单次费用上限：新订单写入同样的上限，
// 报价超过上限时拒绝。它挂在既有 retryTask 上，平台重试与 /api/tasks/:id/retry 都会经过。
func (s *Service) applyPlatformRetryCap(userID string, task *model.Task, order *model.BillingOrder) error {
	submission, err := s.repo.PlatformSubmissionForTask(userID, task.ID)
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && !submission.MaxChargeSet) {
		return nil
	}
	if err != nil {
		return err
	}
	if order == nil {
		return nil
	}
	if !cp.WithinCostLimit(order.AmountMicrocredits, &submission.MaxChargeMicrocredits) {
		return cp.NewError(cp.CodeCostLimitExceeded, "当前价格超过提交时授权的费用上限，未重试、未冻结")
	}
	order.ChargeLimitSet, order.ChargeLimitMicrocredits = true, submission.MaxChargeMicrocredits
	task.AuthorizedChargeMicrocredits = submission.MaxChargeMicrocredits
	return nil
}

// cappedRetryBillingOrder 为重试重新计价，并对平台任务套用提交时的费用上限。
func (s *Service) cappedRetryBillingOrder(userID string, task *model.Task, input map[string]any) (*model.BillingOrder, error) {
	order, err := s.taskBillingOrder(userID, task, input)
	if err != nil {
		return nil, err
	}
	return order, s.applyPlatformRetryCap(userID, task, order)
}

func (s *Service) CreateWorkbenchTask(userID string, req workbench.TaskInput, traceID, requestID string) (*model.Task, error) {
	projectID := strings.TrimSpace(req.EcommerceProjectID)
	if projectID != "" {
		if err := s.RequireOwnedEcommerceProject(userID, projectID); err != nil {
			return nil, err
		}
	}
	if err := s.RequireTaskGenerationFeaturesRaw(userID, projectID, "canvas_"+req.Kind, "", req.Kind, nil); err != nil {
		return nil, err
	}
	if req.Kind != workbench.KindImage && req.Kind != workbench.KindVideo {
		return nil, BadAuthRequest("工作台类型无效")
	}
	resolved, err := workbench.New(s.repo, nil, nil).ResolveTask(userID, req)
	if err != nil {
		return nil, err
	}
	taskReq, err := workbenchTaskRequest(s, userID, projectID, req, resolved, traceID, requestID)
	if err != nil {
		return nil, err
	}
	submission := adapterSubmission{UserID: userID, TaskReq: taskReq, Business: cp.BusinessRef{Application: "ecommerce", ProjectID: projectID, ObjectType: "workbench_" + req.Kind, ObjectID: req.ToolID}}
	// Batch retries replay accepted slots without creating tasks or freezing fees again.
	if req.Batch != nil && workbench.ValidTaskBatch(req.Batch.ID, req.Batch.Index, req.Batch.Count) {
		operation := fmt.Sprintf("%s:%d", req.Batch.ID, req.Batch.Index)
		submission.Key, submission.Business.ProjectID, submission.Business.OperationID = "workbench:"+operation, req.Batch.ID, operation
	} else if key := strings.TrimSpace(req.IdempotencyKey); key != "" {
		submission.Key, submission.Business.OperationID = "workbench:req:"+key, key
	}
	task, _, err := (&creationPlatform{s: s}).submitResolved(submission)
	return task, err
}

func (s *Service) WorkbenchTasks(userID, kind string, activeOnly bool, limit int) ([]TaskSummary, error) {
	if kind != workbench.KindImage && kind != workbench.KindVideo {
		return nil, BadAuthRequest("工作台类型无效")
	}
	return s.TasksWithOptions(userID, TaskListOptions{Limit: limit, ActiveOnly: activeOnly, WorkbenchKind: kind})
}

func workbenchTaskRequest(s *Service, userID, projectID string, req workbench.TaskInput, resolved *workbench.TaskResolution, traceID, requestID string) (CreateTaskRequest, error) {
	platformReq, err := workbenchPlatformRequest(projectID, req, resolved)
	if err != nil {
		return CreateTaskRequest{}, err
	}
	platformReq.TraceID = traceID
	taskReq, err := (&creationPlatform{s: s}).platformTaskRequest(userID, platformReq)
	if err != nil {
		return CreateTaskRequest{}, err
	}
	workbench.ApplyMetadataAndSlots(taskReq.Input, projectID, req, resolved)
	taskReq.ProjectID = projectID
	taskReq.RequestID = requestID
	taskReq.RouteKind = TaskRouteLogicalModel
	if platformReq.Model.LogicalModelID == "" {
		taskReq.RouteKind = TaskRouteSystemChannel
	}
	taskReq.workbenchKind = req.Kind
	if strings.TrimSpace(taskReq.Model) == "" {
		taskReq.Model = strings.TrimSpace(resolved.Model)
	}
	return taskReq, nil
}

func workbenchPlatformRequest(projectID string, req workbench.TaskInput, resolved *workbench.TaskResolution) (cp.GenerationRequest, error) {
	if resolved == nil {
		return cp.GenerationRequest{}, BadAuthRequest("工作台任务解析失败")
	}
	params, err := workbench.PlatformParameters(req.Kind, resolved.Parameters)
	if err != nil {
		return cp.GenerationRequest{}, err
	}
	refs := make([]cp.ReferenceResource, 0, len(req.References))
	for _, ref := range req.References {
		refs = append(refs, cp.ReferenceResource{
			ResourceID: strings.TrimSpace(ref.ResourceID),
			Kind:       strings.TrimSpace(ref.Kind), Role: strings.TrimSpace(ref.Role),
		})
	}
	selection := cp.ModelSelection{LogicalModelID: strings.TrimSpace(resolved.LogicalModelID)}
	if selection.LogicalModelID == "" {
		channelID := strings.TrimSpace(resolved.ChannelID)
		modelName := strings.TrimSpace(resolved.Model)
		if channelID == "" || modelName == "" {
			return cp.GenerationRequest{}, BadAuthRequest("所选系统模型不可用")
		}
		selection = cp.ModelSelection{ChannelID: channelID, ModelKey: modelName}
	}
	return cp.GenerationRequest{
		ContractVersion: cp.ContractVersion, Capability: cp.Capability(req.Kind),
		Operation: resolved.Operation, Model: selection, Prompt: resolved.Prompt,
		Parameters: params, References: refs,
		Business: cp.BusinessRef{
			Application: "ecommerce", ProjectID: projectID,
			ObjectType: "workbench_" + req.Kind, ObjectID: req.ToolID,
		},
	}, nil
}

func (s *Service) validateCreationStorage(repo *repository.Repository, userID string, creating bool, delta int64) error {
	usage, err := repo.UserStorageUsage(userID)
	if err != nil {
		return err
	}
	_, bytes, err := repo.CreationStorageUsage(userID)
	if err != nil {
		return err
	}
	policy, err := s.Platform().RuntimePolicy()
	if err != nil {
		return err
	}
	return taskmod.ValidateStructuredQuota(usage, "canvas", creating, bytes+delta, policy.Resource)
}

func creationApprovalBaselineForCanvas(repo *repository.Repository, userID, canvasID string, ops []CreationCanvasOp) (string, error) {
	canvas, err := repo.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		return "", err
	}
	raw, err := repo.CanvasDocumentJSON(canvas)
	if err != nil {
		return "", err
	}
	return creationApprovalBaseline(string(raw), ops)
}

func decodeModelHostJSON(raw []byte, target any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if e := d.Decode(target); e != nil {
		return e
	}
	var extra any
	if e := d.Decode(&extra); e != io.EOF {
		return errors.New("model host JSON has trailing data")
	}
	return nil
}

type modelHostLogicalWire struct {
	Record             model.LogicalModel
	RevisionSequence   int
	LegacyModelIDsJSON string
	ArchivedAt         *time.Time
}

type modelHostRevisionWire struct {
	Record                                 model.LogicalModelRevision
	CapabilitySpecJSON, DefaultOptionsJSON string
}

type modelHostRoutedWire struct {
	Record    logicalmodel.RoutedModel
	Logical   modelHostLogicalWire
	Revision  modelHostRevisionWire
	Channel   modelHostChannelWire
	PriceTier *modelHostTierWire
}

func modelHostRoutedFromWire(w modelHostRoutedWire) *logicalmodel.RoutedModel {
	r := w.Record
	r.LogicalModel = w.Logical.Record
	r.LogicalModel.RevisionSequence = w.Logical.RevisionSequence
	r.LogicalModel.LegacyModelIDsJSON = w.Logical.LegacyModelIDsJSON
	r.LogicalModel.ArchivedAt = w.Logical.ArchivedAt
	r.Revision = w.Revision.Record
	r.Revision.CapabilitySpecJSON = w.Revision.CapabilitySpecJSON
	r.Revision.DefaultOptionsJSON = w.Revision.DefaultOptionsJSON
	r.ChannelModel = modelHostChannelFromWire(w.Channel)
	if w.PriceTier != nil {
		v := modelHostTierFromWire(*w.PriceTier)
		r.PriceTier = &v
	}
	return &r
}

func modelHostTierFromWire(w modelHostTierWire) model.ChannelModelPriceTier {
	r := w.Record
	r.SelectorJSON = w.SelectorJSON
	r.CostPricing = w.Cost
	r.DeletedAt.Valid = w.Deleted
	r.DeletedAt.Time = w.DeletedAt
	return r
}

type modelHostCatalogWire struct {
	Record providercatalog.ModelCatalogResponse
	Hidden [][]modelHostCatalogHidden
}

type modelHostCatalogHidden struct {
	ExplicitChannelLabel string
	CapabilitySpec       json.RawMessage
}

type modelHostChannelWire struct {
	Record         model.ChannelModel
	CapabilityJSON string
	Deleted        bool
	DeletedAt      time.Time
	Tiers          []modelHostTierWire
}

type modelHostTierWire struct {
	Record       model.ChannelModelPriceTier
	SelectorJSON string
	Cost         model.CreditCostPricing
	Deleted      bool
	DeletedAt    time.Time
}

func modelHostChannelFromWire(w modelHostChannelWire) model.ChannelModel {
	r := w.Record
	r.CapabilityConfigJSON = w.CapabilityJSON
	r.DeletedAt.Valid = w.Deleted
	r.DeletedAt.Time = w.DeletedAt
	r.PriceTiers = make([]model.ChannelModelPriceTier, len(w.Tiers))
	for i, t := range w.Tiers {
		r.PriceTiers[i] = t.Record
		r.PriceTiers[i].SelectorJSON = t.SelectorJSON
		r.PriceTiers[i].CostPricing = t.Cost
		r.PriceTiers[i].DeletedAt.Valid = t.Deleted
		r.PriceTiers[i].DeletedAt.Time = t.DeletedAt
	}
	return r
}

func decodeModelHostRouted(raw json.RawMessage) (*logicalmodel.RoutedModel, error) {
	var w modelHostRoutedWire
	if e := decodeModelHostJSON(raw, &w); e != nil {
		return nil, e
	}
	return modelHostRoutedFromWire(w), nil
}
func decodeModelHostCatalog(raw json.RawMessage) (*providercatalog.ModelCatalogResponse, error) {
	var w modelHostCatalogWire
	if e := decodeModelHostJSON(raw, &w); e != nil {
		return nil, e
	}
	if len(w.Hidden) != len(w.Record.Channels) {
		return nil, errors.New("catalog state channel length mismatch")
	}
	for i := range w.Record.Channels {
		if len(w.Hidden[i]) != len(w.Record.Channels[i].Models) {
			return nil, errors.New("catalog state model length mismatch")
		}
		for j, h := range w.Hidden[i] {
			m := &w.Record.Channels[i].Models[j]
			m.ExplicitChannelLabel = h.ExplicitChannelLabel
			if e := decodeModelHostJSON(h.CapabilitySpec, &m.CapabilitySpec); e != nil {
				return nil, e
			}
		}
	}
	return &w.Record, nil
}

type cachedLogicalModel struct {
	Model       model.LogicalModel
	Revision    model.LogicalModelRevision
	ProductSpec generation.CapabilitySpec
	Defaults    map[string]any
	Routes      []cachedLogicalRoute
}
type cachedLogicalRoute struct {
	Route          model.LogicalModelRoute
	CapabilitySpec generation.CapabilitySpec
	ChannelModel   model.ChannelModel
}
type routeCatalogSnapshot struct {
	LoadedAt       time.Time
	CatalogVersion int64
	Models         map[string]cachedLogicalModel
	Ordered        []string
}
type modelHostCatalogLogicalState struct {
	Model       modelHostLogicalWire
	Revision    modelHostRevisionWire
	ProductSpec generation.CapabilitySpec
	Defaults    map[string]any
	Routes      []modelHostCatalogRouteState
}
type modelHostCatalogRouteState struct {
	Route          model.LogicalModelRoute
	CapabilitySpec generation.CapabilitySpec
	Channel        modelHostChannelWire
}

func (s *Service) routeCatalogSnapshot() (*routeCatalogSnapshot, error) {
	if s == nil || s.ModelRuntime == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	raw, err := s.ModelRuntime.RouteCatalogStateRaw()
	if err != nil {
		return nil, err
	}
	var wire struct {
		LoadedAt       time.Time
		CatalogVersion int64
		Models         map[string]modelHostCatalogLogicalState
		Ordered        []string
	}
	if err := decodeModelHostJSON(raw, &wire); err != nil {
		return nil, err
	}
	out := &routeCatalogSnapshot{LoadedAt: wire.LoadedAt, CatalogVersion: wire.CatalogVersion, Ordered: wire.Ordered, Models: make(map[string]cachedLogicalModel, len(wire.Models))}
	for id, w := range wire.Models {
		state := modelHostRoutedFromWire(modelHostRoutedWire{Logical: w.Model, Revision: w.Revision})
		m := cachedLogicalModel{Model: state.LogicalModel, Revision: state.Revision, ProductSpec: w.ProductSpec, Defaults: w.Defaults}
		for _, r := range w.Routes {
			m.Routes = append(m.Routes, cachedLogicalRoute{Route: r.Route, CapabilitySpec: r.CapabilitySpec, ChannelModel: modelHostChannelFromWire(r.Channel)})
		}
		out.Models[id] = m
	}
	return out, nil
}
