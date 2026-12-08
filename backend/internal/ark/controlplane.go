package ark

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/volcengine/volc-sdk-golang/base"

	"yingce/backend/internal/outbound"
)

const (
	// ControlPlaneAPIVersion 是方舟素材库 OpenAPI 的接口版本。
	ControlPlaneAPIVersion = "2024-01-01"
	controlPlaneTimeout    = 60 * time.Second
	maxControlPlaneBytes   = 8 << 20
)

// ControlPlaneBaseURLOverride 允许测试注入本地控制面地址。生产环境必须根据管理员
// 显式配置的 Region 推导方舟控制面地址，不能接受客户端传入任意控制面 URL。
var ControlPlaneBaseURLOverride string

// HTTPError 是方舟控制面返回的非 2xx 响应。
type HTTPError struct {
	StatusCode int
	Status     string
	Body       string
}

func (e HTTPError) Error() string {
	return fmt.Sprintf("方舟素材库请求失败（HTTP %d）：%s", e.StatusCode, strings.TrimSpace(e.Body))
}

// ControlPlaneURL 按站点和 Region 推导方舟控制面（OpenAPI）地址：
// 火山引擎为 ark.<region>.volcengineapi.com，BytePlus 海外站为 ark.<region>.byteplusapi.com。
// 两个站点使用相同的 HMAC-SHA256 签名与 2024-01-01 接口版本。
func ControlPlaneURL(site, region string) (string, error) {
	if override := strings.TrimSpace(ControlPlaneBaseURLOverride); override != "" {
		return override, nil
	}
	host := "volcengineapi.com"
	switch strings.ToLower(strings.TrimSpace(site)) {
	case "", SiteVolcengine:
	case SiteBytePlus:
		host = "byteplusapi.com"
	default:
		return "", errors.New("方舟站点无效")
	}
	region = strings.ToLower(strings.TrimSpace(region))
	if region == "" {
		return "", errors.New("方舟素材库未配置 Region")
	}
	for _, char := range region {
		if !(char >= 'a' && char <= 'z') && !(char >= '0' && char <= '9') && char != '-' {
			return "", errors.New("方舟素材库 Region 格式无效")
		}
	}
	return "https://ark." + region + "." + host, nil
}

// CallAPI 调用方舟素材库控制面接口，并还原上游 ResponseMetadata.Error 的真实原因。
// 控制面调用不是模型生成，不携带任何 provider 审计或账单上下文。
func CallAPI(ctx context.Context, setting Setting, action string, payload map[string]interface{}) (map[string]interface{}, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	baseURL, err := ControlPlaneURL(setting.Site, setting.Region)
	if err != nil {
		return nil, err
	}
	endpoint, err := url.Parse(baseURL)
	if err != nil {
		return nil, err
	}
	query := endpoint.Query()
	query.Set("Action", action)
	query.Set("Version", ControlPlaneAPIVersion)
	endpoint.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	credentials := base.Credentials{
		AccessKeyID:     setting.AccessKeyID,
		SecretAccessKey: setting.AccessKeySecret,
		Region:          setting.Region,
		Service:         "ark",
	}
	var response map[string]interface{}
	if err := doControlPlaneJSON(credentials.Sign(req), &response); err != nil {
		// 方舟把真实原因（如 SubscriptionRequired）放在响应体的 ResponseMetadata.Error 里，
		// 必须还原而不是只透出通用 HTTP 状态。
		var httpErr HTTPError
		if errors.As(err, &httpErr) && strings.TrimSpace(httpErr.Body) != "" {
			var body map[string]interface{}
			if json.Unmarshal([]byte(httpErr.Body), &body) == nil {
				if detail := UpstreamDetail(body); detail != "" {
					return nil, fmt.Errorf("方舟素材库请求失败（HTTP %d）：%s", httpErr.StatusCode, detail)
				}
			}
		}
		return nil, err
	}
	if detail := UpstreamDetail(response); detail != "" {
		return nil, errors.New(detail)
	}
	return response, nil
}

func doControlPlaneJSON(req *http.Request, target interface{}) error {
	if _, err := outbound.ValidateOutboundURL(req.URL.String()); err != nil {
		return err
	}
	outbound.ApplyDefaultOutboundHeaders(req)
	resp, err := outbound.OutboundHTTPClient(controlPlaneTimeout).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxControlPlaneBytes+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > maxControlPlaneBytes {
		return errors.New("方舟素材库响应超过大小限制")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return HTTPError{StatusCode: resp.StatusCode, Status: resp.Status, Body: string(data)}
	}
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("方舟素材库响应格式无效：%w", err)
	}
	return nil
}

// UpstreamDetail 提取方舟控制面响应里 ResponseMetadata.Error 的 Code/Message，
// 用于把上游真实失败原因透传给用户；没有上游错误时返回空串。
func UpstreamDetail(response map[string]interface{}) string {
	metadata, _ := response["ResponseMetadata"].(map[string]interface{})
	if metadata == nil {
		return ""
	}
	upstream, _ := metadata["Error"].(map[string]interface{})
	if upstream == nil {
		return ""
	}
	code, message := mapString(upstream, "Code"), mapString(upstream, "Message")
	detail := strings.TrimSpace(strings.Trim(strings.Join([]string{code, message}, " "), " "))
	if detail == "" {
		return "方舟素材库请求失败"
	}
	return detail
}

// ResponseField 从方舟响应里按顺序取第一个非空字段。
func ResponseField(response map[string]interface{}, keys ...string) string {
	for _, source := range responseMaps(response) {
		for _, key := range keys {
			if value := strings.TrimSpace(fmt.Sprint(source[key])); value != "" && value != "<nil>" {
				return value
			}
		}
	}
	return ""
}

func responseMaps(response map[string]interface{}) []map[string]interface{} {
	result := []map[string]interface{}{response}
	for _, key := range []string{"Result", "Asset", "Group", "Data"} {
		if value, ok := response[key].(map[string]interface{}); ok {
			result = append(result, value)
			for _, nestedKey := range []string{"Asset", "Group", "Data"} {
				if nested, ok := value[nestedKey].(map[string]interface{}); ok {
					result = append(result, nested)
				}
			}
		}
	}
	return result
}

func mapString(payload map[string]interface{}, key string) string {
	text, _ := payload[key].(string)
	return strings.TrimSpace(text)
}
