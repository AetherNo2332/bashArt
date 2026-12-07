package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go/aws/awserr"
	"github.com/tencentyun/cos-go-sdk-v5"
	"yingce/backend/internal/kernel"
)

// OSSConnectionTestResult 是连接测试的公开结果；TestedDigest 由调用方按当前配置计算。
type OSSConnectionTestResult struct {
	OK           bool      `json:"ok"`
	Message      string    `json:"message,omitempty"`
	TestedAt     time.Time `json:"testedAt"`
	TestedDigest string    `json:"testedDigest"`
}

// ErrConnectionReadMismatch 表示连接测试读回的内容与刚写入的对象不一致。
var ErrConnectionReadMismatch = errors.New("对象存储读取内容不一致")

// TestObjectKey 生成连接测试对象键；caller 决定 identity 的随机性。
func TestObjectKey(pathPrefix string, scope string, identity string) string {
	return path.Join(pathPrefix, ".yingce-tests", scope, identity)
}

// ConnectionProbe 把对象存储读写注入连接测试，避免定位规则绑定具体 SDK 调用。
type ConnectionProbe struct {
	Put    func(setting Settings, objectKey string, mimeType string, size int64, body io.Reader) (string, error)
	Get    func(setting Settings, objectKey string, rangeHeader string) (*ObjectStream, error)
	Delete func(setting Settings, objectKey string) error
}

// VerifyConnection 执行一次真实写入、Range 读取和删除。CDN 是浏览器读取出口，
// 可能存在回源鉴权或边缘同步延迟，因此测试必须绕过 CDN 只看源站。
func VerifyConnection(probe ConnectionProbe, setting Settings, testKey string) error {
	payload := []byte("yingce-storage-test")
	testValue := setting
	testValue.CDNBaseURL = ""
	if _, err := probe.Put(testValue, testKey, "application/octet-stream", int64(len(payload)), bytes.NewReader(payload)); err != nil {
		return ConnectionTestError(testValue.Provider, "写入", err)
	}
	stream, err := probe.Get(testValue, testKey, "bytes=0-3")
	var rangeErr error
	if err != nil {
		rangeErr = err
	} else {
		rangeErr = VerifyConnectionRead(stream, payload)
	}
	if err := probe.Delete(testValue, testKey); err != nil {
		return ConnectionTestError(testValue.Provider, "删除", err)
	}
	if rangeErr != nil {
		return ConnectionTestError(testValue.Provider, "Range 读取", rangeErr)
	}
	return nil
}

// VerifyConnectionRead 同时接受 206 分段读取与 200 完整对象：HTTP 允许服务端
// 忽略 Range，资源代理也原样透传这类响应。
func VerifyConnectionRead(stream *ObjectStream, payload []byte) error {
	if stream == nil || stream.Body == nil {
		return fmt.Errorf("%w：响应为空", ErrConnectionReadMismatch)
	}
	data, readErr := io.ReadAll(io.LimitReader(stream.Body, int64(len(payload)+1)))
	closeErr := stream.Body.Close()
	if readErr != nil {
		return fmt.Errorf("对象存储响应读取失败：%w", readErr)
	}
	if closeErr != nil {
		return fmt.Errorf("对象存储响应关闭失败：%w", closeErr)
	}
	switch stream.StatusCode {
	case http.StatusPartialContent:
		if len(payload) >= 4 && bytes.Equal(data, payload[:4]) {
			return nil
		}
	case http.StatusOK:
		if bytes.Equal(data, payload) {
			return nil
		}
	}
	return fmt.Errorf("%w（HTTP %d，读取 %d 字节）", ErrConnectionReadMismatch, stream.StatusCode, len(data))
}

// ConnectionTestError 把各家 SDK 的失败翻译成管理员可执行的提示。
func ConnectionTestError(provider string, operation string, cause error) error {
	provider = strings.ToLower(strings.TrimSpace(provider))
	providerName := map[string]string{
		aliyunOSSProvider: "阿里云 OSS", tencentCOSProvider: "腾讯云 COS",
		qiniuKodoProvider: "七牛云 Kodo", volcengineTOSProvider: "火山引擎 TOS", s3Provider: "S3 兼容存储",
	}[provider]
	if providerName == "" {
		providerName = "对象存储"
	}
	if errors.Is(cause, context.DeadlineExceeded) {
		return kernel.WrapAppError(http.StatusGatewayTimeout, fmt.Sprintf("%s %s测试超时，请检查 Endpoint 和服务端网络", providerName, operation), cause)
	}
	var networkErr net.Error
	if errors.As(cause, &networkErr) && networkErr.Timeout() {
		return kernel.WrapAppError(http.StatusGatewayTimeout, fmt.Sprintf("%s %s测试超时，请检查 Endpoint 和服务端网络", providerName, operation), cause)
	}
	if operation == "Range 读取" && errors.Is(cause, ErrConnectionReadMismatch) {
		return kernel.WrapAppError(http.StatusBadGateway, fmt.Sprintf("%s Range 读取返回的数据与刚写入对象不一致，请检查 Endpoint 或出网代理是否忽略、改写了 Range 请求", providerName), cause)
	}
	if provider == tencentCOSProvider {
		var responseErr *cos.ErrorResponse
		if errors.As(cause, &responseErr) && responseErr.Response != nil {
			switch responseErr.Response.StatusCode {
			case http.StatusBadRequest, http.StatusUnprocessableEntity:
				return kernel.WrapAppError(http.StatusBadGateway, fmt.Sprintf("腾讯云 COS %s请求被拒绝，请检查 Bucket、Region 和 Endpoint", operation), cause)
			case http.StatusUnauthorized, http.StatusForbidden:
				return kernel.WrapAppError(http.StatusBadGateway, fmt.Sprintf("腾讯云 COS %s鉴权失败，请检查 SecretId、SecretKey 和 Bucket 权限", operation), cause)
			case http.StatusNotFound:
				return kernel.WrapAppError(http.StatusBadGateway, fmt.Sprintf("腾讯云 COS %s未找到 Bucket，请检查 Bucket、Region 和 Endpoint", operation), cause)
			case http.StatusTooManyRequests:
				return kernel.WrapAppError(http.StatusBadGateway, fmt.Sprintf("腾讯云 COS %s请求过于频繁，请稍后重试", operation), cause)
			}
			if responseErr.Response.StatusCode >= http.StatusInternalServerError {
				return kernel.WrapAppError(http.StatusBadGateway, fmt.Sprintf("腾讯云 COS %s服务暂时不可用，请稍后重试", operation), cause)
			}
		}
	}
	if provider == volcengineTOSProvider {
		var requestFailure awserr.RequestFailure
		if errors.As(cause, &requestFailure) {
			switch requestFailure.StatusCode() {
			case http.StatusBadRequest:
				return kernel.WrapAppError(http.StatusBadGateway, fmt.Sprintf("火山引擎 TOS %s请求被拒绝，请检查 Bucket、Region 和 Endpoint", operation), cause)
			case http.StatusUnauthorized, http.StatusForbidden:
				return kernel.WrapAppError(http.StatusBadGateway, fmt.Sprintf("火山引擎 TOS %s鉴权失败，请检查 Access Key ID、Secret Access Key、Region 和 Bucket 权限", operation), cause)
			case http.StatusNotFound:
				return kernel.WrapAppError(http.StatusBadGateway, fmt.Sprintf("火山引擎 TOS %s未找到 Bucket，请检查 Bucket、Region 和 Endpoint", operation), cause)
			}
		}
	}
	return kernel.WrapAppError(http.StatusBadGateway, fmt.Sprintf("%s %s测试失败，请检查 Endpoint、Bucket、访问密钥和存储桶权限", providerName, operation), cause)
}

// ValidateActiveSetting 是启用前配置校验：provider 白名单由调用方注入，避免复制支持列表。
func ValidateActiveSetting(setting Settings, supported func(string) bool, disabledMessage, unsupportedMessage, incompleteMessage string) (Settings, error) {
	setting = NormalizeSettings(setting)
	if !setting.Enabled {
		return Settings{}, kernel.BadAuthRequest(disabledMessage)
	}
	if supported == nil || !supported(setting.Provider) {
		return Settings{}, kernel.BadAuthRequest(unsupportedMessage)
	}
	if setting.Bucket == "" || setting.Endpoint == "" || setting.AccessKeyID == "" || setting.AccessKeySecret == "" {
		return Settings{}, kernel.BadAuthRequest(incompleteMessage)
	}
	return setting, nil
}

// SettingForProvider 在平台切换云厂商后按归档凭据还原历史资源的访问密钥。
func SettingForProvider(setting Settings, provider string) (Settings, error) {
	setting = NormalizeSettings(setting)
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "" || provider == setting.Provider {
		return setting, nil
	}
	credentials, ok := setting.ArchivedCredentials[provider]
	if !ok || credentials.AccessKeyID == "" || credentials.AccessKeySecret == "" {
		return Settings{}, errors.New("历史对象存储访问密钥不可用")
	}
	setting.Provider = provider
	setting.AccessKeyID = credentials.AccessKeyID
	setting.AccessKeySecret = credentials.AccessKeySecret
	return setting, nil
}

// StorageLocationMatches 比较资源记录的存储位置与当前配置，provider 大小写不敏感、
// endpoint 允许尾斜杠差异；bucket 必须精确匹配。
func StorageLocationMatches(setting Settings, provider, endpoint, bucket string) bool {
	setting = NormalizeSettings(setting)
	return setting.Provider == strings.ToLower(strings.TrimSpace(provider)) &&
		setting.Endpoint == strings.TrimRight(strings.TrimSpace(endpoint), "/") &&
		setting.Bucket == strings.TrimSpace(bucket)
}
