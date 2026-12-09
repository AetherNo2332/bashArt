package resource

import (
	"errors"
	"strconv"
	"strings"
	"time"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type ResourceAccessOptions = assets.AccessOptions
type ResourceAccessRequest = assets.AccessRequest
type ResourceAccess = assets.ResourceAccess

// WorkbenchResourceAccess signs the catalog's published preview resources.
func (s *Service) WorkbenchResourceAccess(resourceID string) (string, error) {
	if s == nil {
		return "", kernel.Unauthorized("请先登录")
	}
	resource, err := s.repo.Resource(strings.TrimSpace(resourceID))
	if err != nil {
		return "", kernel.NotFound("工具展示资源不存在")
	}
	if resource.Kind != "image" && resource.Kind != "video" && resource.Kind != "audio" || resource.Status != model.ResourceStatusReady {
		return "", kernel.BadAuthRequest("工具展示资源不可用")
	}
	access, err := s.ResolveResourceAccess(resource, ResourceAccessOptions{Purpose: assets.PurposeDisplay})
	if err != nil {
		return "", err
	}
	return access.URL, nil
}

type ResourceAccessFailure struct {
	Code    int    `json:"code"`
	Reason  string `json:"reason"`
	Message string `json:"msg"`
}
type ResourceAccessResult struct {
	ResourceID string                 `json:"resourceId"`
	Access     *ResourceAccess        `json:"access,omitempty"`
	Error      *ResourceAccessFailure `json:"error,omitempty"`
}

func (s *Service) ResourceAccessBatch(userID string, requests []ResourceAccessRequest, session ...string) ([]ResourceAccessResult, error) {
	if userID == "" {
		return nil, kernel.Unauthorized("请先登录")
	}
	if err := assets.ValidateAccessBatchSize(len(requests)); err != nil {
		return nil, err
	}
	results := make([]ResourceAccessResult, 0, len(requests))
	for _, request := range requests {
		item := ResourceAccessResult{ResourceID: request.ResourceID}
		options, err := assets.NormalizeAccessOptions(request.AccessOptions, false)
		if len(session) > 0 {
			options.Session = session[0]
		}
		if err == nil {
			var resource *model.Resource
			resource, err = s.repo.ResourceForUser(userID, request.ResourceID)
			if errors.Is(err, ErrNotFound) {
				err = kernel.NotFound("资源不存在或不可访问")
			}
			if err == nil {
				item.Access, err = s.ResolveResourceAccess(resource, options)
			}
		}
		if err != nil {
			item.Error = &ResourceAccessFailure{Code: 500, Reason: "resource_access_failed", Message: "资源访问失败"}
			var appErr *kernel.AppError
			if errors.As(err, &appErr) {
				item.Error = &ResourceAccessFailure{Code: appErr.Code, Reason: string(appErr.Reason), Message: appErr.Message}
			}
		}
		results = append(results, item)
	}
	return results, nil
}

func (s *Service) PrepareResourceDelivery(userID, id string, options ResourceAccessOptions, rangeHeader string) (*ResourceDelivery, error) {
	options, err := assets.NormalizeAccessOptions(options, false)
	if err != nil {
		return nil, err
	}
	resource, err := s.repo.ResourceForUser(userID, id)
	if errors.Is(err, ErrNotFound) {
		return nil, kernel.NotFound("资源不存在或不可访问")
	}
	if err != nil {
		return nil, err
	}
	return s.prepareResourceDelivery(userID, resource, options, rangeHeader)
}

func (s *Service) prepareResourceDelivery(userID string, resource *model.Resource, options ResourceAccessOptions, rangeHeader string) (*ResourceDelivery, error) {
	if resource == nil || resource.UserID != userID {
		return nil, kernel.Forbidden("资源不可访问")
	}
	access, err := s.ResolveResourceAccess(resource, options)
	if err != nil {
		return nil, err
	}
	delivery := &ResourceDelivery{Resource: resource, Access: access}
	switch assets.PlanDeliveryStream(access, options.DescribeOnly) {
	case assets.StreamPlayback:
		delivery.Stream, err = s.deps.OpenPlayback(userID, resource.ID)
	case assets.StreamOriginal:
		delivery.Stream, err = s.OpenStoredResourceRange(userID, resource, rangeHeader)
	default:
		return delivery, nil
	}
	if err != nil {
		return nil, err
	}
	delivery.Resource = delivery.Stream.Resource
	return delivery, nil
}

func (s *Service) VerifySessionResourceAccess(id, expires, signature string, options ResourceAccessOptions) error {
	options, err := assets.NormalizeAccessOptions(options, false)
	if err != nil {
		return err
	}
	if options.Session == "" {
		return kernel.Forbidden("资源会话无效")
	}
	return s.VerifyPublicResourceSignature(assets.SessionResourceSignatureInput(id, options.Variant, options.Purpose, options.Session), expires, signature)
}

func (s *Service) PreparePublicResourceDelivery(id, expires, signature string, options ResourceAccessOptions, rangeHeader string) (*ResourceDelivery, error) {
	options, err := assets.NormalizeAccessOptions(options, false)
	if err != nil {
		return nil, err
	}
	if err := s.VerifyPublicResourceSignature(assets.ProviderResourceSignatureInput(id, options.Variant), expires, signature); err != nil {
		return nil, err
	}
	resource, err := s.repo.Resource(id)
	if err != nil {
		return nil, kernel.Forbidden("匿名下载链接无效")
	}
	seconds, _ := strconv.ParseInt(expires, 10, 64)
	options.ExpiresAt = time.Unix(seconds, 0)
	return s.prepareResourceDelivery(resource.UserID, resource, options, rangeHeader)
}

// PrepareStoredResourceDelivery retains the owner check for domain-selected resources.
func (s *Service) PrepareStoredResourceDelivery(userID string, resource *model.Resource, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error) {
	if s == nil {
		return nil, kernel.WrapAppError(503, "资源交付服务不可用", nil)
	}
	return s.prepareResourceDelivery(userID, resource, options, rangeHeader)
}
