package application

import (
	"context"
	"errors"
	"fmt"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider"
)

const providerCancellationLeaseDuration = time.Minute
const providerCancellationMaxAttempts = 41

func (c *cancellationRuntime) start(ctx context.Context) error {
	if !c.effects.RunLoop(func(ctx context.Context) {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				task, err := c.store.ClaimNextTaskProviderCancellation("provider-cancel:"+c.effects.WorkerID, providerCancellationLeaseDuration)
				if err != nil || task == nil {
					continue
				}
				reconcileCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
				if err := c.reconcile(reconcileCtx, task); err != nil {
					_ = c.runtime.effects.Log(task.UserID, task.ID, "error", "上游取消状态对账失败", err.Error())
				}
				cancel()
			}
		}
	}) {
		return ErrUnavailable
	}
	return nil
}

func (c *cancellationRuntime) request(ctx context.Context, task *model.Task) error {
	if task == nil || task.ID == "" {
		return errors.New("任务取消状态无效")
	}
	c.effects.Hydrate(task)
	if task.ProviderRequestID != "" {
		if err := c.store.UpdateTaskProviderState(task.ID, task.ProviderRequestID, task.PollStage, task.NextPollAt); err != nil {
			return err
		}
	}
	if err := c.store.ClaimTaskProviderCancellation(task.UserID, task.ID, time.Now()); err != nil {
		if c.store.CancellationConflict(err) {
			return nil
		}
		return err
	}
	if task.ProviderRequestID == "" {
		return c.markUncertain(task, "上游未返回任务 ID，无法发送取消请求，费用待核对")
	}

	input, protocolID, err := c.effects.Input(task)
	if err != nil {
		return c.markUncertain(task, "读取上游取消配置失败，费用待核对："+err.Error())
	}
	if !c.effects.Supports(protocolID) {
		return c.markUncertain(task, "当前上游协议不支持取消，费用待核对")
	}

	requestCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	requestTask := *task
	requestTask.InputJSON = string(input)
	requestCtx = c.effects.Context(requestCtx, requestTask, "cancel")
	if err := c.effects.Cancel(requestCtx, input, task.ProviderRequestID); err != nil {
		return c.markUncertain(task, "上游取消请求结果不明确，费用待核对："+provider.SafeLogError(err))
	}
	_ = c.runtime.effects.Log(task.UserID, task.ID, "info", "已请求上游取消，等待供应商确认", task.ProviderRequestID)
	return nil
}

func (c *cancellationRuntime) reconcile(ctx context.Context, task *model.Task) error {
	billing := c.billing
	if task.ProviderCancelAttempts >= providerCancellationMaxAttempts {
		return c.markUncertain(task, "上游取消状态长时间未确认，费用待核对")
	}
	input, _, err := c.effects.Input(task)
	if err != nil {
		return c.markUncertain(task, "读取上游对账配置失败，费用待核对："+err.Error())
	}
	queryTask := *task
	queryTask.InputJSON = string(input)
	queryCtx := c.effects.Context(ctx, queryTask, "cancel-query")
	outcome, providerStatus, err := c.effects.Query(queryCtx, input, task.ProviderRequestID)
	if err != nil {
		if task.ProviderCancelAttempts >= providerCancellationMaxAttempts-1 {
			return c.markUncertain(task, "连续查询上游取消状态失败，费用待核对："+provider.SafeLogError(err))
		}
		next := time.Now().Add(30 * time.Second)
		return c.store.UpdateTaskProviderCancellation(task.ID, model.ProviderCancelStatusRequested, model.ProviderCancelStatusRequested, provider.SafeLogError(err), &next, nil)
	}

	action := provider.CancellationActionFor(outcome)
	switch {
	case action == provider.CancellationRefund && outcome == generation.CancellationConfirmed:
		if err := billing.RefundBilling(task.BillingOrderID, "上游已确认取消"); err != nil {
			return c.deferCancellation(task, "上游已取消，但积分退回失败："+err.Error())
		}
		now := time.Now()
		if err := c.store.UpdateTaskProviderCancellation(task.ID, model.ProviderCancelStatusRequested, model.ProviderCancelStatusConfirmed, "", nil, &now); err != nil {
			return err
		}
		_ = c.runtime.effects.Log(task.UserID, task.ID, "info", "上游已确认取消，积分已退回", providerStatus)
	case action == provider.CancellationSettle:
		errorText := "取消请求发出前上游已完成，费用已结算"
		var billingErr error
		if err := billing.SettleBilling(task.BillingOrderID, task.ProviderRequestID); err != nil {
			errorText = "取消请求发出前上游已完成，但费用结算失败，需人工核对：" + err.Error()
			billingErr = fmt.Errorf("取消确认后的计费结算失败：%w", err)
			if uncertainErr := billing.MarkBillingUncertain(task.BillingOrderID, errorText); uncertainErr != nil {
				billingErr = errors.Join(billingErr, fmt.Errorf("记录取消确认后的计费待核对状态失败：%w", uncertainErr))
			}
		}
		if err := c.store.UpdateTaskProviderCancellation(task.ID, model.ProviderCancelStatusRequested, model.ProviderCancelStatusUncertain, errorText, nil, nil); err != nil {
			return err
		}
		_ = c.runtime.effects.Log(task.UserID, task.ID, "warn", "上游任务在取消确认前已完成", providerStatus)
		if billingErr != nil {
			return billingErr
		}
	case action == provider.CancellationRefund && outcome == generation.CancellationFailed:
		errorText := "上游任务已失败，取消状态无法确认，积分已退回"
		if err := billing.RefundBilling(task.BillingOrderID, errorText); err != nil {
			return c.deferCancellation(task, "上游任务已失败，但积分退回失败："+err.Error())
		}
		if err := c.store.UpdateTaskProviderCancellation(task.ID, model.ProviderCancelStatusRequested, model.ProviderCancelStatusUncertain, errorText, nil, nil); err != nil {
			return err
		}
		_ = c.runtime.effects.Log(task.UserID, task.ID, "warn", errorText, providerStatus)
	default:
		next := time.Now().Add(15 * time.Second)
		return c.store.UpdateTaskProviderCancellation(task.ID, model.ProviderCancelStatusRequested, model.ProviderCancelStatusRequested, "", &next, nil)
	}
	return nil
}

func (c *cancellationRuntime) deferCancellation(task *model.Task, errorText string) error {
	next := time.Now().Add(30 * time.Second)
	return c.store.UpdateTaskProviderCancellation(task.ID, model.ProviderCancelStatusRequested, model.ProviderCancelStatusRequested, kernel.TruncateRunes(errorText, 1000), &next, nil)
}

func (c *cancellationRuntime) markUncertain(task *model.Task, errorText string) error {
	message := kernel.TruncateRunes(errorText, 1000)
	if err := c.store.UpdateTaskProviderCancellation(task.ID, model.ProviderCancelStatusRequested, model.ProviderCancelStatusUncertain, message, nil, nil); err != nil {
		return err
	}
	if err := c.billing.MarkBillingUncertain(task.BillingOrderID, message); err != nil {
		_ = c.runtime.effects.Log(task.UserID, task.ID, "error", "上游取消已转入人工核对，但计费状态更新失败", err.Error())
		return err
	}
	_ = c.runtime.effects.Log(task.UserID, task.ID, "warn", "上游取消无法确认", message)
	return nil
}
