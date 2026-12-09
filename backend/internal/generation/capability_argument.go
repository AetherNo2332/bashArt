package generation

import "yingce/backend/internal/kernel"

type CapabilityArgumentError struct {
	*kernel.AppError
	Field string
	Issue string
}

func (e *CapabilityArgumentError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.AppError
}

func NewCapabilityArgumentError(field, issue string, cause error) error {
	if cause == nil {
		cause = kernel.BadAuthRequest("模型能力参数无效")
	}
	base := kernel.BadAuthRequest(cause.Error())
	base.Cause = cause
	return &CapabilityArgumentError{AppError: base, Field: field, Issue: issue}
}
