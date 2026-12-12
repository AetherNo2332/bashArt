package application

import (
	"errors"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// Admission validates identity, billing and manual retry limits before requeue.
// Execution and checkpoint writes remain fenced by the original task lease.
func (s *MediaRuntime) validateUserMediaRecoveryBilling(task *model.Task) error {
	if err := s.taskBilling().CheckRetryEligibility(task.BillingOrderID); err != nil && !errors.Is(err, ErrMediaBillingReview) {
		return err
	}
	if task.BillingOrderID != "" {
		order, err := s.repo.BillingOrder(task.BillingOrderID)
		if err != nil {
			return err
		}
		if order.UserID != task.UserID || order.TaskID != task.ID {
			return kernel.BadAuthRequest("任务与计费订单归属不一致")
		}
		if order.Status == model.BillingStatusRefunded {
			return kernel.BadAuthRequest("原任务已退款，请联系管理员处理作品，不会自动重新扣费")
		}
	}
	return nil
}

func (s *MediaRuntime) adminRecoveryBilling(task *model.Task, refundedBilling string) (billingStatus string, action string, err error) {
	if task.BillingOrderID != "" {
		order, err := s.repo.BillingOrder(task.BillingOrderID)
		if err != nil {
			return "", "", err
		}
		if order.UserID != task.UserID || order.TaskID != task.ID {
			return "", "", kernel.BadAuthRequest("任务与计费订单归属不一致")
		}
		billingStatus = string(order.Status)
		if order.Status == model.BillingStatusRefunded {
			if refundedBilling != refundedBillingCharge && refundedBilling != refundedBillingWaive {
				return "", "", kernel.BadAuthRequest("原订单已退款，请选择恢复后补扣或免除扣费")
			}
		} else {
			refundedBilling = ""
		}
	} else {
		refundedBilling = ""
	}
	return billingStatus, refundedBilling, nil
}

func prepareManualMediaRetry(checkpoint *mediaCheckpoint) error {
	if checkpoint.ManualAttempts >= 3 {
		return kernel.BadAuthRequest("已达到重试保存上限，请联系管理员核对渠道结果")
	}
	if time.Since(checkpoint.LastManualAt) < time.Minute {
		return kernel.BadAuthRequest("请稍后再试，重试保存间隔至少一分钟")
	}
	checkpoint.ManualAttempts++
	checkpoint.LastManualAt = time.Now()
	checkpoint.Attempts = len(mediaRecoveryDelays)
	return nil
}

func (s *MediaRuntime) adminMediaRecoveryTask(logID string) (*model.ApiCallLog, *model.Task, error) {
	log, err := s.repo.APICallLog(strings.TrimSpace(logID))
	if errors.Is(err, ErrMediaNotFound) {
		return nil, nil, mediaNotFound("请求日志不存在")
	}
	if err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(log.TaskID) == "" {
		return nil, nil, kernel.BadAuthRequest("该请求没有关联任务")
	}
	task, err := s.repo.Task(log.TaskID)
	if errors.Is(err, ErrMediaNotFound) {
		return nil, nil, mediaNotFound("任务不存在")
	}
	if err != nil {
		return nil, nil, err
	}
	if task.UserID != log.UserID {
		return nil, nil, kernel.BadAuthRequest("请求与任务归属不一致")
	}
	return log, task, nil
}
