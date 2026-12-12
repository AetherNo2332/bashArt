// 生成结果（data URL / 远程地址）的持久化与远程下载。
//
// 远程下载经过出站地址校验（validateRemoteResourceURL），防止 SSRF。

package resource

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
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound"
)

func localObjectKey(userID string, kind string, fileName string, mimeType string, now time.Time) string {
	return assets.LocalObjectKey(userID, kind, fileName, mimeType, now, kernel.NewID())
}

func (s *Service) storedIngestor() storedMediaIngestor {
	return storedMediaIngestor{Planner: assets.NewMediaIngestor("", 0), Decode: s.DecodeDataURL, Store: s.storeGeneratedMedia}
}
func (s *Service) PersistGeneratedMediaResultRaw(userID string, raw json.RawMessage, legacy bool) (json.RawMessage, error) {
	if err := s.available(); err != nil {
		return nil, err
	}
	return s.storedIngestor().PersistResult(userID, raw, legacy)
}
func (s *Service) PersistLegacyGeneratedMediaRaw(userID string, raw json.RawMessage) (json.RawMessage, error) {
	return s.PersistGeneratedMediaResultRaw(userID, raw, true)
}
func (s *Service) PersistGeneratedMediaValueRaw(userID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := s.available(); err != nil {
		return nil, err
	}
	return s.storedIngestor().PersistValue(userID, raw)
}
func (s *Service) storeGeneratedMedia(userID string, plan assets.GeneratedMediaPlan, data []byte, duration int64, enforce bool) (*model.Resource, error) {
	day := ""
	var err error
	if enforce {
		day, err = s.deps.Quota.ReserveGenerated(userID, plan.Bytes)
		if err != nil {
			return nil, err
		}
	}
	res, _, err := s.storeResource(userID, plan.Kind, plan.FileName, plan.MimeType, plan.Bytes, plan.Width, plan.Height, duration, bytes.NewReader(data), nil, false)
	if err != nil {
		if enforce {
			s.deps.Quota.ReleaseUpload(userID, day, plan.Bytes)
		}
		return nil, err
	}
	if enforce {
		s.deps.Quota.CommitUpload(userID, plan.Bytes)
	}
	return res, nil
}

func (s *Service) DecodeDataURL(value string) (string, []byte, error) {
	return assets.DecodeDataURL(value, func() (int64, error) {
		policy, err := s.deps.Policy.ResourcePolicy()
		if err != nil {
			return 0, err
		}
		return kernel.Megabytes(policy.GeneratedFileMB), nil
	})
}

type RemotePayload struct {
	URL      string
	Endpoint string
	FileName string
	MimeType string
	Data     []byte
}

func DownloadRemoteResource(rawURL string, maxBytes int64) (RemotePayload, error) {
	parsed, err := validateRemoteResourceURL(rawURL)
	if err != nil {
		return RemotePayload{}, err
	}
	client := outbound.OutboundHTTPClient(3 * time.Minute)
	req, err := http.NewRequest(http.MethodGet, parsed.String(), nil)
	if err != nil {
		return RemotePayload{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		// 把下载层网络错误统一映射为可公开的 502/504 文案，避免在恢复接口上被 failService
		// 折叠成通用的“系统处理失败”。同时保留真实原因在 Cause 里供诊断日志追踪。
		if errors.Is(err, context.DeadlineExceeded) {
			return RemotePayload{}, kernel.WrapAppError(http.StatusGatewayTimeout, "远程资源下载超时，请检查地址是否可访问或稍后重试", err)
		}
		return RemotePayload{}, kernel.WrapAppError(http.StatusBadGateway, "远程资源下载失败，请检查地址是否可访问", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return RemotePayload{}, kernel.WrapAppError(http.StatusBadGateway, fmt.Sprintf("远程资源下载失败：%s", resp.Status), nil)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return RemotePayload{}, kernel.WrapAppError(http.StatusGatewayTimeout, "远程资源下载超时，请检查地址是否可访问或稍后重试", err)
		}
		return RemotePayload{}, kernel.WrapAppError(http.StatusBadGateway, "远程资源读取失败，请检查地址是否可访问", err)
	}
	if int64(len(data)) >= maxBytes {
		return RemotePayload{}, kernel.BadAuthRequest(fmt.Sprintf("远程资源必须小于 %s", formatStorageLimit(maxBytes)))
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
		fileName = "resource." + assets.ExtensionFromMimeType(mimeType)
	}
	return RemotePayload{URL: parsed.String(), Endpoint: parsed.Host, FileName: fileName, MimeType: mimeType, Data: data}, nil
}

func OpenRemoteResource(rawURL string) (io.ReadCloser, error) {
	parsed, err := validateRemoteResourceURL(rawURL)
	if err != nil {
		return nil, err
	}
	client := outbound.OutboundHTTPClient(90 * time.Second)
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
	return outbound.ValidateOutboundURLForAPI(rawURL)
}
