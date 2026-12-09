package app

import (
	"errors"
	"gorm.io/gorm"
	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/storage"
)

func EcommerceAgentNotFound(err error) bool        { return errors.Is(err, gorm.ErrRecordNotFound) }
func CreationPlatformFor(svc *Service) cp.Platform { return svc.CreationPlatform() }

type AppError = kernel.AppError
type AuthError = kernel.AppError
type ModelError = kernel.ModelError
type ModelErrorCode = kernel.ModelErrorCode

const (
	ErrCodeModelCapabilityNotSupported = kernel.ErrCodeModelCapabilityNotSupported
	ErrCodeModelPriceNotConfigured     = kernel.ErrCodeModelPriceNotConfigured
	ErrCodeModelRouteUnavailable       = kernel.ErrCodeModelRouteUnavailable
	ErrCodeProviderRequestFailed       = kernel.ErrCodeProviderRequestFailed
	ErrCodeModelCatalogMismatch        = kernel.ErrCodeModelCatalogMismatch
	ErrCodeInvalidModelSelection       = kernel.ErrCodeInvalidModelSelection
)

var (
	NewAppError                 = kernel.NewAppError
	WrapAppError                = kernel.WrapAppError
	RateLimited                 = kernel.RateLimited
	QuotaExceeded               = kernel.QuotaExceeded
	StorageCapacityExceeded     = kernel.StorageCapacityExceeded
	BadAuthRequest              = kernel.BadAuthRequest
	NotFound                    = kernel.NotFound
	Unauthorized                = kernel.Unauthorized
	Forbidden                   = kernel.Forbidden
	NewModelError               = kernel.NewModelError
	ModelCapabilityNotSupported = kernel.ModelCapabilityNotSupported
	ModelPriceNotConfigured     = kernel.ModelPriceNotConfigured
	ModelRouteUnavailable       = kernel.ModelRouteUnavailable
	ProviderRequestFailed       = kernel.ProviderRequestFailed
	ModelCatalogMismatch        = kernel.ModelCatalogMismatch
	InvalidModelSelection       = kernel.InvalidModelSelection
	IsModelError                = kernel.IsModelError
	GetModelErrorCode           = kernel.GetModelErrorCode
	FormatModelError            = kernel.FormatModelError
)

// 错误码和原因已迁到 kernel；此处保留兼容别名。
const (
	CodeOK                  = kernel.CodeOK
	CodeInvalidArgument     = kernel.CodeInvalidArgument
	CodeUnauthorized        = kernel.CodeUnauthorized
	CodeForbidden           = kernel.CodeForbidden
	CodeNotFound            = kernel.CodeNotFound
	CodeConflict            = kernel.CodeConflict
	CodeTooManyRequests     = kernel.CodeTooManyRequests
	CodeInternal            = kernel.CodeInternal
	CodeBadGateway          = kernel.CodeBadGateway
	CodeUnavailable         = kernel.CodeUnavailable
	CodeTimeout             = kernel.CodeTimeout
	CodeQuotaExceeded       = kernel.CodeQuotaExceeded
	CodeStorageReadOnly     = kernel.CodeStorageReadOnly
	CodeIdempotencyConflict = kernel.CodeIdempotencyConflict
	CodeRateLimited         = kernel.CodeRateLimited
)

type ErrorReason = kernel.ErrorReason

const (
	ReasonInvalidArgument              = kernel.ReasonInvalidArgument
	ReasonUnauthorized                 = kernel.ReasonUnauthorized
	ReasonForbidden                    = kernel.ReasonForbidden
	ReasonNotFound                     = kernel.ReasonNotFound
	ReasonConflict                     = kernel.ReasonConflict
	ReasonProjectNameConflict          = kernel.ReasonProjectNameConflict
	ReasonFailedPrecondition           = kernel.ReasonFailedPrecondition
	ReasonQuotaExceeded                = kernel.ReasonQuotaExceeded
	ReasonStorageCapacity              = kernel.ReasonStorageCapacityExceeded
	ReasonStorageReadOnly              = kernel.ReasonStorageReadOnly
	ReasonDramaBudget                  = kernel.ReasonDramaBudgetExhausted
	ReasonDramaSegmentChanged          = kernel.ReasonDramaSegmentChanged
	ReasonDramaEpisodeConfirmRequired  = kernel.ReasonDramaEpisodeConfirmRequired
	ReasonAgentInterjectionRunFinished = kernel.ReasonAgentInterjectionRunFinished
	ReasonAgentInterjectionDelivered   = kernel.ReasonAgentInterjectionDelivered
	ReasonAgentRunStateBusy            = kernel.ReasonAgentRunStateBusy
	ReasonRateLimited                  = kernel.ReasonRateLimited
	ReasonUnavailable                  = kernel.ReasonUnavailable
	ReasonTimeout                      = kernel.ReasonTimeout
	ReasonInternal                     = kernel.ReasonInternal
	ReasonBadGateway                   = kernel.ReasonBadGateway
	ReasonUpstreamDNSFailed            = kernel.ReasonUpstreamDNSFailed
)

var ReasonForStatus = kernel.ReasonForStatus

var publishSettingsKey = storage.PublishSettingsKey
