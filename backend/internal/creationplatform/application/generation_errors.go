package application

import (
	"errors"
	"yingce/backend/internal/kernel"
)

var ErrBillingChargeLimit = errors.New("creation billing charge limit")

func PlatformError(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := AsError(err); ok {
		return err
	}
	var modelErr *kernel.ModelError
	if errors.As(err, &modelErr) && modelErr != nil {
		switch modelErr.ErrorCode {
		case kernel.ErrCodeModelCapabilityNotSupported, kernel.ErrCodeModelPriceNotConfigured:
			return NewError(CodeModelNotSupported, modelErr.Error())
		default:
			return NewError(CodeModelUnavailable, modelErr.Error())
		}
	}
	if mapped := platformRepositoryError(err); mapped != nil {
		return mapped
	}
	var appErr *kernel.AppError
	if errors.As(err, &appErr) && appErr != nil {
		if mapped := platformAppError(appErr); mapped != nil {
			return mapped
		}
	}
	return err
}

func platformRepositoryError(err error) error {
	switch {
	case errors.Is(err, ErrInsufficientCredits):
		return NewError(CodeInsufficientCredits, "积分不足")
	case errors.Is(err, ErrActiveTaskLimit):
		return NewError(CodeActiveTaskLimit, "同时进行的任务已达上限")
	case errors.Is(err, ErrLogicalModelUnavailable):
		return NewError(CodeModelUnavailable, "所选模型已停用或配置已更新")
	case errors.Is(err, ErrBillingChargeLimit):
		return NewError(CodeCostLimitExceeded, "报价超过授权的费用上限")
	}
	return nil
}

func platformAppError(appErr *kernel.AppError) error {
	switch {
	case appErr.Status == 401:
		return NewError(CodeUnauthorized, appErr.Message)
	case appErr.Status == 403 && appErr.Reason == kernel.ReasonQuotaExceeded:
		return NewError(CodeInsufficientCredits, appErr.Message)
	case appErr.Status == 403:
		return NewError(CodeForbidden, appErr.Message)
	case appErr.Status == 404:
		return NewError(CodeNotFound, appErr.Message)
	case appErr.Status == 503:
		return NewError(CodeUnavailable, appErr.Message)
	case appErr.Status == 429:
		return NewError(CodeActiveTaskLimit, appErr.Message)
	case appErr.Status >= 400 && appErr.Status < 500:
		return NewError(CodeInvalidRequest, appErr.Message)
	}
	return nil
}

// platformActionError 把任务控制面的 4xx 拒绝收敛为 action_not_allowed；其余按合同错误映射。
func PlatformActionError(err error) error {
	if err == nil {
		return nil
	}
	var appErr *kernel.AppError
	if errors.As(err, &appErr) && appErr != nil && appErr.Status >= 400 && appErr.Status < 500 {
		return NewError(CodeActionNotAllowed, appErr.Message)
	}
	return PlatformError(err)
}
