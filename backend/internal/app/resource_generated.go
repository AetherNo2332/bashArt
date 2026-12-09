// 生成结果（data URL / 远程地址）的持久化与远程下载。
//
// 远程下载经过出站地址校验（validateRemoteResourceURL），防止 SSRF。

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
)

func localObjectKey(userID string, kind string, fileName string, mimeType string, now time.Time) string {
	return assets.LocalObjectKey(userID, kind, fileName, mimeType, now, newID())
}

func (s *Service) persistGeneratedMediaResult(userID string, result map[string]interface{}) (map[string]interface{}, error) {
	return s.persistGeneratedMediaResultMode(userID, result, assets.GeneratedValueMode)
}

func (s *Service) persistLegacyGeneratedMediaResult(userID string, result map[string]interface{}) (map[string]interface{}, error) {
	return s.persistGeneratedMediaResultMode(userID, result, assets.LegacyValueMode)
}

func (s *Service) persistGeneratedMediaResultMode(userID string, result map[string]interface{}, mode assets.PersistValueMode) (map[string]interface{}, error) {
	if result == nil {
		return map[string]interface{}{}, nil
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	var normalized map[string]interface{}
	if err := json.Unmarshal(encoded, &normalized); err != nil {
		return nil, err
	}
	value, err := s.persistGeneratedMediaValueMode(userID, normalized, mode)
	if err != nil {
		return nil, err
	}
	return value.(map[string]interface{}), nil
}

func (s *Service) persistGeneratedMediaValue(userID string, value interface{}) (interface{}, error) {
	return s.persistGeneratedMediaValueMode(userID, value, assets.GeneratedValueMode)
}

func (s *Service) persistGeneratedMediaValueMode(userID string, value interface{}, mode assets.PersistValueMode) (interface{}, error) {
	switch item := value.(type) {
	case []interface{}:
		for index, child := range item {
			stored, err := s.persistGeneratedMediaValueMode(userID, child, mode)
			if err != nil {
				return nil, err
			}
			item[index] = stored
		}
		return item, nil
	case map[string]interface{}:
		if raw := inlineMediaValue(item); raw != "" {
			mimeType, data, err := s.decodeDataURL(raw)
			if err != nil && !mode.SkipInvalidDataURL {
				return nil, err
			}
			if err == nil {
				plan := assets.PlanGeneratedMedia(mimeType, data, intValue(item["width"]), intValue(item["height"]))
				quotaDay := ""
				if mode.EnforceQuota {
					quotaDay, err = s.reserveGeneratedResourceQuota(userID, plan.Bytes)
					if err != nil {
						return nil, err
					}
				}
				resource, _, err := s.storeResource(userID, plan.Kind, plan.FileName, plan.MimeType, plan.Bytes, plan.Width, plan.Height, int64(intValue(item["durationMs"])), bytes.NewReader(data), nil, false)
				if err != nil {
					if mode.EnforceQuota {
						s.releaseUserUploadQuota(userID, quotaDay, plan.Bytes)
					}
					return nil, fmt.Errorf("生成内容写入资源存储失败：%w", err)
				}
				if mode.EnforceQuota {
					s.commitUserUploadQuota(userID, plan.Bytes)
				}
				resourceURL := resourceFileURL(resource.ID)
				for _, key := range []string{"dataUrl", "content", "url", "coverUrl"} {
					if text, ok := item[key].(string); ok && (text == raw || strings.HasPrefix(text, "blob:")) {
						item[key] = resourceURL
					}
				}
				if _, ok := item["dataUrl"]; ok {
					item["dataUrl"] = resourceURL
				}
				item["url"] = resourceURL
				item["storageKey"] = "resource:" + resource.ID
				item["resourceId"] = resource.ID
				item["mediaDescriptor"] = assets.StoredMediaDescriptor(resource)
				item["bytes"] = resource.Size
				item["mimeType"] = resource.MimeType
				item["width"] = resource.Width
				item["height"] = resource.Height
			}
		}
		for key, child := range item {
			stored, err := s.persistGeneratedMediaValueMode(userID, child, mode)
			if err != nil {
				return nil, err
			}
			item[key] = stored
		}
		return item, nil
	default:
		return value, nil
	}
}

func inlineMediaValue(item map[string]interface{}) string {
	return assets.InlineMediaValue(item)
}

func (s *Service) decodeDataURL(value string) (string, []byte, error) {
	return assets.DecodeDataURL(value, func() (int64, error) {
		policy, err := s.Platform().RuntimePolicy()
		if err != nil {
			return 0, err
		}
		return kernel.Megabytes(policy.Resource.GeneratedFileMB), nil
	})
}

func intValue(value interface{}) int {
	return assets.IntValue(value)
}

type remoteResourcePayload struct {
	url      string
	endpoint string
	fileName string
	mimeType string
	data     []byte
}

func downloadRemoteResource(rawURL string, maxBytes int64) (remoteResourcePayload, error) {
	parsed, err := validateRemoteResourceURL(rawURL)
	if err != nil {
		return remoteResourcePayload{}, err
	}
	client := OutboundHTTPClient(3 * time.Minute)
	req, err := http.NewRequest(http.MethodGet, parsed.String(), nil)
	if err != nil {
		return remoteResourcePayload{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		// 把下载层网络错误统一映射为可公开的 502/504 文案，避免在恢复接口上被 failService
		// 折叠成通用的“系统处理失败”。同时保留真实原因在 Cause 里供诊断日志追踪。
		if errors.Is(err, context.DeadlineExceeded) {
			return remoteResourcePayload{}, WrapAppError(http.StatusGatewayTimeout, "远程资源下载超时，请检查地址是否可访问或稍后重试", err)
		}
		return remoteResourcePayload{}, WrapAppError(http.StatusBadGateway, "远程资源下载失败，请检查地址是否可访问", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return remoteResourcePayload{}, WrapAppError(http.StatusBadGateway, fmt.Sprintf("远程资源下载失败：%s", resp.Status), nil)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return remoteResourcePayload{}, WrapAppError(http.StatusGatewayTimeout, "远程资源下载超时，请检查地址是否可访问或稍后重试", err)
		}
		return remoteResourcePayload{}, WrapAppError(http.StatusBadGateway, "远程资源读取失败，请检查地址是否可访问", err)
	}
	if int64(len(data)) >= maxBytes {
		return remoteResourcePayload{}, BadAuthRequest(fmt.Sprintf("远程资源必须小于 %s", formatStorageLimit(maxBytes)))
	}
	mimeType := strings.TrimSpace(resp.Header.Get("Content-Type"))
	if idx := strings.Index(mimeType, ";"); idx >= 0 {
		mimeType = strings.TrimSpace(mimeType[:idx])
	}
	if mimeType == "" || mimeType == "application/octet-stream" {
		mimeType = http.DetectContentType(data)
	}
	fileName := path.Base(parsed.Path)
	if fileName == "" || fileName == "." || !strings.Contains(fileName, ".") {
		fileName = "resource." + extensionFromMimeType(mimeType)
	}
	return remoteResourcePayload{url: parsed.String(), endpoint: parsed.Host, fileName: fileName, mimeType: mimeType, data: data}, nil
}

func openRemoteResource(rawURL string) (io.ReadCloser, error) {
	parsed, err := validateRemoteResourceURL(rawURL)
	if err != nil {
		return nil, err
	}
	client := OutboundHTTPClient(90 * time.Second)
	resp, err := client.Get(parsed.String())
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		return nil, fmt.Errorf("远程资源读取失败：%s", resp.Status)
	}
	return resp.Body, nil
}

func validateRemoteResourceURL(rawURL string) (*url.URL, error) {
	return ValidateOutboundURL(rawURL)
}

func extensionFromMimeType(mimeType string) string {
	return assets.ExtensionFromMimeType(mimeType)
}

func resourceFileExtension(fileName string, mimeType string, kind string) string {
	return assets.ResourceFileExtension(fileName, mimeType, kind)
}

func imageDimensions(data []byte) (int, int) {
	return assets.ImageDimensions(data)
}
