package app

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
)

type ResourceAccessOptions = assets.AccessOptions
type ResourceAccessRequest = assets.AccessRequest
type ResourceAccess = assets.ResourceAccess

// WorkbenchResourceAccess signs the catalog's published preview resources.
func (s *Service) WorkbenchResourceAccess(resourceID string) (string, error) {
	if s == nil {
		return "", Unauthorized("请先登录")
	}
	resource, err := s.repo.Resource(strings.TrimSpace(resourceID))
	if err != nil {
		return "", NotFound("工具展示资源不存在")
	}
	if resource.Kind != "image" && resource.Kind != "video" && resource.Kind != "audio" || resource.Status != model.ResourceStatusReady {
		return "", BadAuthRequest("工具展示资源不可用")
	}
	access, err := s.resolveResourceAccess(resource, ResourceAccessOptions{Purpose: assets.PurposeDisplay})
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
		return nil, Unauthorized("请先登录")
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
			if errors.Is(err, gorm.ErrRecordNotFound) {
				err = NotFound("资源不存在或不可访问")
			}
			if err == nil {
				item.Access, err = s.resolveResourceAccess(resource, options)
			}
		}
		if err != nil {
			item.Error = &ResourceAccessFailure{Code: 500, Reason: "resource_access_failed", Message: "资源访问失败"}
			var appErr *AppError
			if errors.As(err, &appErr) {
				item.Error = &ResourceAccessFailure{Code: appErr.Code, Reason: string(appErr.Reason), Message: appErr.Message}
			}
		}
		results = append(results, item)
	}
	return results, nil
}

func (s *Service) resolveResourceAccess(resource *model.Resource, options ResourceAccessOptions) (*ResourceAccess, error) {
	if resource == nil {
		return nil, NotFound("资源不存在")
	}
	var setting ossSettingValue
	if resource.Provider != "local" {
		var err error
		setting, err = s.ossSettingForResource(resource.UserID, resource)
		if err != nil {
			return nil, WrapAppError(503, "无法解析资源实际存储位置", err)
		}
		setting = s.storageSettingWithRuntimePolicy(setting)
	} else {
		// 本地资源无需存储配置，只注入运行时策略，让平台签名地址同样遵循后台配置的有效期。
		setting.Runtime = s.storageSettingWithRuntimePolicy(ossSettingValue{}).Runtime
	}
	return assets.ResolveAccess(resource, setting, options, time.Now().UTC(), func(variant assets.ResourceVariant, expires time.Time) (string, error) {
		if options.Purpose == assets.PurposeEcommerceExport {
			u := &url.URL{Path: "/api/resources/" + url.PathEscape(resource.ID) + "/file"}
			q := u.Query()
			q.Set("purpose", string(options.Purpose))
			u.RawQuery = q.Encode()
			return u.String(), nil
		}
		return s.signedResourceAccessURL(resource, variant, expires, options)
	})
}

func (s *Service) PrepareResourceDelivery(userID, id string, options ResourceAccessOptions, rangeHeader string) (*ResourceDelivery, error) {
	options, err := assets.NormalizeAccessOptions(options, false)
	if err != nil {
		return nil, err
	}
	resource, err := s.repo.ResourceForUser(userID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, NotFound("资源不存在或不可访问")
	}
	if err != nil {
		return nil, err
	}
	return s.prepareResourceDelivery(userID, resource, options, rangeHeader)
}

func (s *Service) prepareResourceDelivery(userID string, resource *model.Resource, options ResourceAccessOptions, rangeHeader string) (*ResourceDelivery, error) {
	if resource == nil || resource.UserID != userID {
		return nil, Forbidden("资源不可访问")
	}
	access, err := s.resolveResourceAccess(resource, options)
	if err != nil {
		return nil, err
	}
	delivery := &ResourceDelivery{Resource: resource, Access: access}
	switch assets.PlanDeliveryStream(access, options.DescribeOnly) {
	case assets.StreamPlayback:
		delivery.Stream, err = s.OpenResourcePlaybackRange(userID, resource.ID)
	case assets.StreamOriginal:
		delivery.Stream, err = s.openResourceRange(userID, resource, rangeHeader)
	default:
		return delivery, nil
	}
	if err != nil {
		return nil, err
	}
	delivery.Resource = delivery.Stream.Resource
	return delivery, nil
}

func (s *Service) signedResourceAccessURL(resource *model.Resource, variant assets.ResourceVariant, expires time.Time, options ResourceAccessOptions) (string, error) {
	if options.Purpose != assets.PurposeProvider {
		return s.sessionResourceAccessURL(resource.ID, variant, expires, options)
	}
	expiry := strconv.FormatInt(expires.Unix(), 10)
	signature, err := s.signPublicResource(assets.ProviderResourceSignatureInput(resource.ID, variant), expiry)
	if err != nil {
		return "", err
	}
	u := &url.URL{Path: "/api/public/resources/" + url.PathEscape(resource.ID) + "/file"}
	q := u.Query()
	q.Set("expires", expiry)
	q.Set("signature", signature)
	q.Set("variant", string(variant))
	u.RawQuery = q.Encode()
	base, err := s.publicResourceBaseURL()
	if err != nil {
		return "", err
	}
	return base.ResolveReference(u).String(), nil
}

func (s *Service) sessionResourceAccessURL(id string, variant assets.ResourceVariant, expires time.Time, options ResourceAccessOptions) (string, error) {
	u := &url.URL{Path: "/api/resources/" + url.PathEscape(id) + "/file"}
	q := u.Query()
	q.Set("variant", string(variant))
	q.Set("purpose", string(options.Purpose))
	if options.Session != "" {
		expiry := strconv.FormatInt(expires.Unix(), 10)
		sig, err := s.signPublicResource(assets.SessionResourceSignatureInput(id, variant, options.Purpose, options.Session), expiry)
		if err != nil {
			return "", err
		}
		q.Set("expires", expiry)
		q.Set("signature", sig)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func (s *Service) VerifySessionResourceAccess(id, expires, signature string, options ResourceAccessOptions) error {
	options, err := assets.NormalizeAccessOptions(options, false)
	if err != nil {
		return err
	}
	if options.Session == "" {
		return Forbidden("资源会话无效")
	}
	return s.verifyPublicResourceSignature(assets.SessionResourceSignatureInput(id, options.Variant, options.Purpose, options.Session), expires, signature)
}

func (s *Service) PreparePublicResourceDelivery(id, expires, signature string, options ResourceAccessOptions, rangeHeader string) (*ResourceDelivery, error) {
	options, err := assets.NormalizeAccessOptions(options, false)
	if err != nil {
		return nil, err
	}
	if err := s.verifyPublicResourceSignature(assets.ProviderResourceSignatureInput(id, options.Variant), expires, signature); err != nil {
		return nil, err
	}
	resource, err := s.repo.Resource(id)
	if err != nil {
		return nil, Forbidden("匿名下载链接无效")
	}
	seconds, _ := strconv.ParseInt(expires, 10, 64)
	options.ExpiresAt = time.Unix(seconds, 0)
	return s.prepareResourceDelivery(resource.UserID, resource, options, rangeHeader)
}

// PrepareStoredResourceDelivery retains the owner check for domain-selected resources.
func (s *Service) PrepareStoredResourceDelivery(userID string, resource *model.Resource, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error) {
	if s == nil {
		return nil, WrapAppError(503, "资源交付服务不可用", nil)
	}
	return s.prepareResourceDelivery(userID, resource, options, rangeHeader)
}
