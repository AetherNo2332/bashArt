package app

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/model"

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
	if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
		return err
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
	policy, err := p.s.RuntimePolicy()
	if err != nil {
		return err
	}
	if err := p.s.createTaskWithinStorageQuota(task, order, policy, controlHook, record); err != nil {
		return err
	}
	p.s.recordActivity(task.UserID, "task", 1)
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
