package application

import (
	"encoding/json"
	"strings"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
)

func (p *GenerationRuntime) platformTaskRequest(userID string, req GenerationRequest) (taskIntent, error) {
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
			config["systemPrompt"] = configOptionValue(value)
		case generation.IsCapabilityOptionFor(capability, generation.CanonicalModelOptionName(capability, key)):
			name := generation.CanonicalModelOptionName(capability, key)
			config[name] = configOptionValue(value)
			options[name] = value
		default:
			return taskIntent{}, NewError(CodeInvalidRequest, "不支持的生成参数："+key)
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
	if err := p.references.MaterializeReferences(userID, req.Capability, req.References, input, metadata); err != nil {
		return taskIntent{}, err
	}
	// 未指定 operation 时留空，由模型能力声明的默认操作决定（例如视频的 text_to_video），不拿能力名充当操作名；
	// 视频任务在元数据里补充统一的 videoEditOperation，供声明式协议解析首尾帧与参考角色。
	operation := strings.TrimSpace(req.Operation)
	if req.Capability == CapabilityVideo {
		metadata["videoEditOperation"] = DeriveOperation(CapabilityVideo, operation, req.References)
	}
	return taskIntent{TaskRequest: TaskRequest{
		Type: TaskType(req.Capability), Operation: operation, Prompt: strings.TrimSpace(req.Prompt),
		Model: strings.TrimSpace(req.Model.ModelKey), LogicalModelID: strings.TrimSpace(req.Model.LogicalModelID),
		TraceID: req.TraceID}, Input: input,
	}, nil
}

func adapterApplication(value string) (string, error) {
	if strings.TrimSpace(value) == "tasks" {
		return "tasks", nil
	}
	return NormalizeApplication(value)
}

// ResolvedSubmission 是业务适配器（工作台、短剧、画布）经平台提交一条已解析任务的入参。
// 适配器在自己的解析器里完成业务校验（工具、模板、剧情段），平台负责幂等、准入、冻结、事件与快照。

// submitResolved 走与 Submit 相同的准备、提交与回放流程；返回落库后的任务行。
func (p *GenerationRuntime) SubmitResolved(in ResolvedSubmission) (*model.Task, bool, error) {
	if err := p.ready(); err != nil {
		return nil, false, err
	}
	application, err := adapterApplication(in.Business.Application)
	if err != nil {
		return nil, false, err
	}
	key := strings.TrimSpace(in.Key)
	if key == "" {
		key = "auto:" + kernel.NewID()
	}
	fingerprint, err := submissionFingerprint(in)
	if err != nil {
		return nil, false, err
	}
	lookup := func() (*SubmitReceipt, error) {
		return p.core.ExistingSubmission(in.UserID, application, key, fingerprint)
	}
	if replay, err := lookup(); replay != nil || err != nil {
		return p.replayedTask(in.UserID, replay, err)
	}
	task, order, err := p.prepareSubmission(in)
	if err == nil {
		err = p.commitSubmission(in, task, order, ResolvedSubmissionRecord(in, application, key, fingerprint))
	}
	if err != nil {
		replay, lookupErr := replayConcurrentWinner(lookup, err)
		if replay == nil && lookupErr != nil {
			return nil, false, lookupErr
		}
		return p.replayedTask(in.UserID, replay, lookupErr)
	}
	return taskOutput(*task), false, nil
}

func (p *GenerationRuntime) replayedTask(userID string, replay *SubmitReceipt, err error) (*model.Task, bool, error) {
	if err != nil {
		return nil, false, err
	}
	task, err := p.store.TaskForUser(userID, replay.Snapshot.TaskID)
	if err != nil {
		return nil, false, err
	}
	return taskOutput(*task), true, nil
}

func ResolvedSubmissionRecord(in ResolvedSubmission, application, key, fingerprint string) *model.PlatformSubmission {
	business, _ := json.Marshal(in.Business)
	return &model.PlatformSubmission{
		UserID: in.UserID, Application: application, IdempotencyKey: key, Fingerprint: fingerprint,
		Capability: taskmod.CapabilityFromTaskType(in.Request.Type), BusinessJSON: string(business),
		ProjectRef: in.Business.ProjectID, ObjectType: in.Business.ObjectType, ObjectID: in.Business.ObjectID, OperationID: in.Business.OperationID,
	}
}

func (p *GenerationRuntime) PrepareSubmission(caller Caller, application string, req GenerationRequest) (string, error) {
	task, order, err := p.preparePlatformTask(caller.UserID, req)
	if err != nil {
		return "", err
	}
	if err := p.applyCostAuthorization(req, task, order); err != nil {
		return "", err
	}
	if err := p.commitPlatformTask(task, order, platformSubmissionRecord(caller.UserID, application, req)); err != nil {
		return "", PlatformError(err)
	}
	return task.ID, nil
}

// QuoteFor 实现 GenerationGateway：与提交共用模型解析与计价，不冻结、不派发。
func (p *GenerationRuntime) QuoteFor(caller Caller, req GenerationRequest) (Quote, error) {
	task, order, err := p.preparePlatformTask(caller.UserID, req)
	if err != nil {
		return Quote{}, err
	}
	return p.quoteFor(req, task, order)
}

// applyCostAuthorization 把单次费用上限写入费用订单（由冻结与结算校验执行），并核对报价签名。
// 报价签名覆盖渠道、价格档、分组与计费设置；价格或规格变化后签名不同，返回 quote_expired。
func (p *GenerationRuntime) applyCostAuthorization(req GenerationRequest, task *model.Task, order *model.BillingOrder) error {
	if req.Cost.MaxMicrocredits != nil {
		limit := *req.Cost.MaxMicrocredits
		amount := int64(0)
		if order != nil {
			amount = order.AmountMicrocredits
		}
		if !WithinCostLimit(amount, &limit) {
			return NewError(CodeCostLimitExceeded, "报价超过授权的费用上限，尚未创建任务或冻结费用")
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
		return NewError(CodeQuoteExpired, "报价已失效，请重新报价确认")
	}
	return nil
}

// quoteFor 计算与提交同口径的报价：同一次模型解析、同一份费用订单与价格签名。
func (p *GenerationRuntime) quoteFor(req GenerationRequest, task *model.Task, order *model.BillingOrder) (Quote, error) {
	signature, err := p.store.PlatformPriceSignature(task, strings.TrimSpace(req.Model.ChannelID), strings.TrimSpace(req.Model.ModelKey))
	if err != nil {
		return Quote{}, PlatformError(err)
	}
	pricing := PricingFacts{ModelLabel: task.Model}
	if order != nil {
		pricing.HasOrder = true
		pricing.BillingMode, pricing.Quantity = order.BillingMode, order.Quantity
		pricing.AmountMicrocredits = order.AmountMicrocredits
	}
	return BuildQuote(req, signature, pricing, time.Now()), nil
}

// preparePlatformTask 用既有 CreateTask 的准备模式完成模型解析、能力校验与计价，不写库、不冻结。
func (p *GenerationRuntime) preparePlatformTask(userID string, req GenerationRequest) (*model.Task, *model.BillingOrder, error) {
	taskReq, err := p.platformTaskRequest(userID, req)
	if err != nil {
		return nil, nil, PlatformError(err)
	}
	return p.prepareResolvedTask(userID, taskReq)
}

// prepareResolvedTask 对已解析的任务请求做准入与计价，不写库、不冻结；业务适配器（如工作台）直接调用它。
func (p *GenerationRuntime) prepareResolvedTask(userID string, taskReq taskIntent) (*model.Task, *model.BillingOrder, error) {
	wire := taskReq.TaskRequest
	raw, err := json.Marshal(taskReq.Input)
	wire.Input = raw
	if err != nil {
		return nil, nil, err
	}
	prepared, err := p.prepare.PrepareCreationTask(userID, wire, nil, "")
	if err != nil {
		return nil, nil, PlatformError(err)
	}
	if prepared.Task == nil {
		return nil, nil, ErrApplicationUnavailable
	}
	return prepared.Task, prepared.Order, nil
}

func platformSubmissionRecord(userID, application string, req GenerationRequest) *model.PlatformSubmission {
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
func replayConcurrentWinner(lookup func() (*SubmitReceipt, error), cause error) (*SubmitReceipt, error) {
	if replay, err := lookup(); replay != nil || err != nil {
		return replay, err
	}
	return nil, PlatformError(cause)
}
