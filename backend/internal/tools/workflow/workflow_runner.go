// RunningHub 工作流提交参数构建与输出解析。
//
// 本文件只拥有协议事实：提交端点与请求体、响应 code/taskId 语义、产物 URL 与
// 失败文案。HTTP 发送、轮询节奏、任务状态写回与存储仍由调用方（app）编排。

package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"yingce/backend/internal/generation"
)

const (
	runningHubCreatePath = "/task/openapi/create"
	runningHubAppRunPath = "/task/openapi/ai-app/run"
)

// RunningHubRootURL 归一化设置页保存的根地址，统一剥掉 /openapi 前缀。
func RunningHubRootURL(value string) string {
	base := strings.TrimRight(strings.TrimSpace(value), "/")
	if base == "" {
		base = "https://www.runninghub.cn"
	}
	// 设置页可能保存根地址、/openapi/v2 或带尾部斜杠的任一形式；任务
	// OpenAPI 使用根地址下的 /task/openapi/*，统一剥掉 API 前缀。
	lower := strings.ToLower(base)
	for _, suffix := range []string{"/openapi/v2", "/openapi"} {
		if strings.HasSuffix(lower, suffix) {
			base = base[:len(base)-len(suffix)]
			break
		}
	}
	return strings.TrimRight(base, "/")
}

// RunningHubAPIKey：工作流的管理、提交和轮询固定使用积分 API Key；企业级 Key
// 只由上传接口单独读取。
func RunningHubAPIKey(config generation.Config) string {
	return strings.TrimSpace(config.APIKey)
}

// RunningHubWorkflowTargets 解析提交目标：workflowId 缺失时回退到模型名。
func RunningHubWorkflowTargets(config generation.Config) (string, string) {
	workflowID := strings.TrimSpace(config.WorkflowID)
	if workflowID == "" {
		workflowID = strings.TrimSpace(config.Model)
	}
	return workflowID, strings.TrimSpace(config.WebappID)
}

// RunningHubSubmitRequest 构建提交端点路径与请求体；AI App 走 ai-app/run。
func RunningHubSubmitRequest(config generation.Config, workflowID string, webappID string, nodeInfo []map[string]any) (string, map[string]any) {
	body := map[string]any{"apiKey": RunningHubAPIKey(config)}
	path := runningHubCreatePath
	if strings.TrimSpace(webappID) != "" {
		body["webappId"] = webappID
		path = runningHubAppRunPath
	} else {
		body["workflowId"] = workflowID
	}
	if len(nodeInfo) > 0 {
		body["nodeInfoList"] = nodeInfo
	}
	return path, body
}

// ValidateRunningHubSubmit 校验提交响应并返回上游 taskId。
func ValidateRunningHubSubmit(payload map[string]any) (string, error) {
	code, validCode := RunningHubPayloadCode(payload)
	if !validCode {
		// 部分 RunningHub 兼容网关省略 code，但已经返回 taskId，按成功提交处理。
		validCode = RunningHubTaskID(payload) != ""
		code = 0
	}
	if !validCode || code != 0 {
		return "", fmt.Errorf("RunningHub 工作流提交失败：%s", RunningHubWorkflowFailureMessage(payload))
	}
	taskID := RunningHubTaskID(payload)
	if taskID == "" {
		return "", errors.New("RunningHub 未返回 taskId")
	}
	return taskID, nil
}

// ValidateRunningHubUpload 校验上传响应并返回上游文件名。
func ValidateRunningHubUpload(payload map[string]any) (string, error) {
	code, validCode := RunningHubPayloadCode(payload)
	if !validCode {
		// 上传接口有少量代理只返回 data.fileName；文件名存在即可视为成功。
		validCode = RunningHubFileName(payload) != ""
		code = 0
	}
	fileName := RunningHubFileName(payload)
	if !validCode || code != 0 || fileName == "" {
		return "", fmt.Errorf("RunningHub 上传素材失败：%s", RunningHubFailureMessage(payload))
	}
	return fileName, nil
}

func RunningHubWorkflowFailureMessage(response map[string]any) string {
	message := RunningHubFailureMessage(response)
	normalized := strings.ToLower(message)
	if strings.Contains(message, "企业版余额不足") || (strings.Contains(normalized, "enterprise") && strings.Contains(normalized, "balance")) {
		return message + "；工作流提交固定使用积分 API Key，请确认提交 Key 不是企业级素材上传 Key"
	}
	return message
}

func RunningHubFailureMessage(payload map[string]any) string {
	for _, key := range []string{"msg", "message", "error", "failReason", "failedReason", "errorMessage"} {
		if value := strings.TrimSpace(workflowScalarString(payload[key])); value != "" {
			return RunningHubActionableFailureMessage(value)
		}
	}
	if nested, ok := payload["data"].(map[string]interface{}); ok {
		return RunningHubFailureMessage(nested)
	}
	return "上游未提供失败原因"
}

func RunningHubActionableFailureMessage(message string) string {
	normalized := strings.ToLower(message)
	if strings.Contains(normalized, "node_info_mismatch") || strings.Contains(normalized, "node_not_found_in_workflow") {
		return "RunningHub AI 应用的公开参数已变化，请到“设置 → RunningHub 工作流”重新选择该 App 并点击“拉取参数”后再试（上游详情：" + message + "）"
	}
	return message
}

// RunningHubPayloadCode 兼容 code/statusCode 以及部分网关返回的字符串状态。
// 统一映射到 RunningHub 公开状态码：0 成功、804 运行中、813 排队中、805/806 失败。
func RunningHubPayloadCode(payload map[string]any) (int, bool) {
	if payload == nil {
		return 0, false
	}
	topCode, topValid := runningHubDirectCode(payload)
	if nested, ok := payload["data"].(map[string]interface{}); ok {
		if nestedCode, nestedValid := RunningHubPayloadCode(nested); nestedValid {
			// 有些网关把 HTTP 成功包装成顶层 code=0，同时把真实任务状态放在
			// data.code/status；真实任务状态优先，避免把排队任务误判成完成。
			if !topValid || topCode == 0 || nestedCode != 0 {
				return nestedCode, true
			}
		}
	}
	return topCode, topValid
}

func runningHubDirectCode(payload map[string]any) (int, bool) {
	primaryCode := 0
	primaryValid := false
	for _, key := range []string{"code", "statusCode", "status_code"} {
		if value, ok := payload[key]; ok {
			if code, valid := runningHubCode(value); valid {
				if (key == "statusCode" || key == "status_code") && code >= 200 && code < 300 {
					code = 0
				}
				primaryCode, primaryValid = code, true
				break
			}
		}
	}
	for _, key := range []string{"status", "state", "taskStatus", "task_status"} {
		if code, valid := runningHubStatusCode(payload[key]); valid {
			if !primaryValid || primaryCode == 0 || code != 0 {
				return code, true
			}
			break
		}
	}
	if primaryValid {
		return primaryCode, true
	}
	// errorCode=0 通常只是“无错误”标记，不能覆盖 data.status=running。
	for _, key := range []string{"errorCode", "error_code"} {
		if value, ok := payload[key]; ok {
			if code, valid := runningHubCode(value); valid && code != 0 {
				return code, true
			}
		}
	}
	return 0, false
}

func runningHubStatusCode(value interface{}) (int, bool) {
	text := strings.ToLower(strings.TrimSpace(fmt.Sprint(value)))
	if text == "" || text == "<nil>" {
		return 0, false
	}
	if numeric, ok := runningHubCode(text); ok {
		switch numeric {
		case 0, 804, 813, 805, 806:
			return numeric, true
		}
	}
	text = strings.NewReplacer("_", "", "-", "", " ", "").Replace(text)
	switch text {
	case "success", "succeeded", "complete", "completed", "done", "finished", "finish", "3":
		return 0, true
	case "queued", "queue", "pending", "waiting", "created", "submitted":
		return 813, true
	case "running", "processing", "executing", "inprogress", "started", "working", "1", "2":
		return 804, true
	case "failed", "failure", "error", "rejected", "cancelled", "canceled", "expired", "aborted", "4", "5":
		return 805, true
	default:
		return 0, false
	}
}

func runningHubCode(value interface{}) (int, bool) {
	switch item := value.(type) {
	case int:
		if item < 0 {
			return 0, false
		}
		return item, true
	case int64:
		if item < 0 {
			return 0, false
		}
		return int(item), true
	case float64:
		code := int(item)
		if item < 0 || float64(code) != item {
			return 0, false
		}
		return code, true
	case json.Number:
		// 非数字内容必须判为无效：否则 status="failed" 会被解析成 0（成功），
		// 把失败任务误判成“成功但没有产物”。
		code, err := strconv.Atoi(strings.TrimSpace(string(item)))
		return code, err == nil && code >= 0
	case string:
		code, err := strconv.Atoi(strings.TrimSpace(item))
		return code, err == nil && code >= 0
	default:
		return 0, false
	}
}

func RunningHubTaskID(payload map[string]any) string {
	for _, keys := range [][]string{{"data", "taskId"}, {"data", "task_id"}, {"data", "taskID"}, {"data", "id"}, {"taskId"}, {"task_id"}, {"taskID"}, {"id"}} {
		if len(keys) == 2 {
			if value := nestedWorkflowString(payload, keys[0], keys[1]); value != "" {
				return value
			}
		} else if value := strings.TrimSpace(workflowScalarString(payload[keys[0]])); value != "" {
			return value
		}
	}
	return ""
}

func nestedWorkflowString(payload map[string]any, first string, second string) string {
	nested, _ := payload[first].(map[string]interface{})
	return strings.TrimSpace(workflowScalarString(nested[second]))
}

func RunningHubFileName(payload map[string]any) string {
	if name := runningHubFileNameIn(payload); name != "" {
		return name
	}
	for _, container := range []string{"data", "result", "file", "files"} {
		if nested, ok := payload[container].(map[string]interface{}); ok {
			if name := runningHubFileNameIn(nested); name != "" {
				return name
			}
		}
	}
	return ""
}

func runningHubFileNameIn(payload map[string]any) string {
	for _, key := range []string{"fileName", "file_name", "filename", "name"} {
		if value := strings.TrimSpace(workflowScalarString(payload[key])); value != "" {
			return value
		}
	}
	return ""
}

// WorkflowOutputKind 把 MIME 归类到画布结果字段；未知类型返回空串。
func WorkflowOutputKind(mimeType string) string {
	mimeType = strings.TrimSpace(strings.Split(mimeType, ";")[0])
	switch {
	case strings.HasPrefix(mimeType, "image/"):
		return "image"
	case strings.HasPrefix(mimeType, "video/"):
		return "video"
	case strings.HasPrefix(mimeType, "audio/"):
		return "audio"
	default:
		return ""
	}
}

// WorkflowOutputValue 把下载到的字节打包成画布结果项；空内容返回 nil。
func WorkflowOutputValue(mimeType string, data []byte) map[string]any {
	mimeType = strings.TrimSpace(strings.Split(mimeType, ";")[0])
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	if len(data) == 0 {
		return nil
	}
	return map[string]any{"dataUrl": generation.DataURL(mimeType, data), "mimeType": mimeType, "bytes": len(data)}
}

// WorkflowOutputResult 组装最终结果；没有任何可用产物时 fail-closed。
func WorkflowOutputResult(images []map[string]any, video map[string]any, audio map[string]any) (map[string]interface{}, error) {
	result := map[string]interface{}{"mode": "image"}
	if len(images) > 0 {
		result["images"] = images
	}
	if video != nil {
		result["mode"] = "video"
		result["video"] = video
	}
	if audio != nil {
		result["mode"] = "audio"
		result["audio"] = audio
	}
	if len(images) == 0 && video == nil && audio == nil {
		return nil, errors.New("RunningHub 返回的产物类型不受支持")
	}
	return result, nil
}

func RunningHubOutputMimeType(rawURL string, declared string) string {
	declared = strings.TrimSpace(strings.Split(declared, ";")[0])
	if declared != "" && declared != "application/octet-stream" {
		return declared
	}
	pathValue := rawURL
	if parsed, err := url.Parse(rawURL); err == nil && parsed.Path != "" {
		pathValue = parsed.Path
	}
	pathValue = strings.ToLower(strings.Split(pathValue, "?")[0])
	for suffix, mimeType := range map[string]string{
		".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp", ".gif": "image/gif",
		".mp4": "video/mp4", ".webm": "video/webm", ".mov": "video/quicktime", ".m4v": "video/mp4",
		".mp3": "audio/mpeg", ".wav": "audio/wav", ".ogg": "audio/ogg", ".m4a": "audio/mp4", ".flac": "audio/flac",
	} {
		if strings.HasSuffix(pathValue, suffix) {
			return mimeType
		}
	}
	return declared
}

// ResolveRunningHubOutputURL 把相对路径或旧域名输出改写到配置根地址后再下载。
func ResolveRunningHubOutputURL(root string, rawURL string) string {
	rawURL = rewriteRunningHubOutputHost(strings.TrimSpace(rawURL))
	if rawURL == "" || strings.HasPrefix(rawURL, "data:") || isPublicWorkflowMediaURL(rawURL) {
		return rawURL
	}
	if strings.HasPrefix(rawURL, "//") {
		return "https:" + rawURL
	}
	if strings.HasPrefix(rawURL, "/") {
		return strings.TrimRight(root, "/") + rawURL
	}
	// API 可能返回 output/foo、assets/foo 这类无前导斜杠的相对路径。
	if runningHubRelativeOutputPath(rawURL) {
		return strings.TrimRight(root, "/") + "/" + strings.TrimLeft(rawURL, "/")
	}
	return rawURL
}

// rewriteRunningHubOutputHost 只做固定 host 映射，不接受响应内容提供任意代理目标。
func rewriteRunningHubOutputHost(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" {
		return rawURL
	}
	if strings.EqualFold(parsed.Host, "rh-images-1252422369.cos.ap-beijing.myqcloud.com") {
		parsed.Host = "rh-images.xiaoyaoyou.com"
		return parsed.String()
	}
	return rawURL
}

func isPublicWorkflowMediaURL(value string) bool {
	lower := strings.ToLower(strings.TrimSpace(value))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

// RunningHubOutputURLs 从上游响应里递归提取产物地址并去重。
func RunningHubOutputURLs(value interface{}) []string {
	result := make([]string, 0)
	collectRunningHubOutputURLs(value, &result)
	return dedupeWorkflowStrings(result)
}

func collectRunningHubOutputURLs(current interface{}, out *[]string) {
	switch item := current.(type) {
	case string:
		if isRunningHubOutputURL(item) {
			*out = append(*out, item)
		}
	case []interface{}:
		for _, child := range item {
			collectRunningHubOutputURLs(child, out)
		}
	case map[string]interface{}:
		for key, child := range item {
			if isRunningHubOutputKey(key) {
				collectRunningHubOutputURLs(child, out)
			}
		}
	}
}

func isRunningHubOutputURL(item string) bool {
	if strings.HasPrefix(item, "http://") || strings.HasPrefix(item, "https://") || strings.HasPrefix(item, "data:") {
		return true
	}
	if strings.HasPrefix(item, "/") && !strings.HasPrefix(item, "//") {
		return true
	}
	return runningHubRelativeOutputPath(item)
}

func isRunningHubOutputKey(key string) bool {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "fileurl", "file_url", "url", "downloadurl", "download_url", "src", "output", "outputs",
		"results", "files", "data", "images", "videos", "audio", "audios", "result":
		return true
	default:
		return false
	}
}

func runningHubRelativeOutputPath(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" || strings.Contains(value, "://") || strings.HasPrefix(value, "//") {
		return false
	}
	for _, segment := range strings.Split(strings.Split(value, "?")[0], "/") {
		if segment == ".." {
			return false
		}
	}
	for _, prefix := range []string{"output/", "assets/", "input/"} {
		if strings.HasPrefix(value, prefix) {
			return true
		}
	}
	for _, suffix := range []string{".png", ".jpg", ".jpeg", ".webp", ".gif", ".mp4", ".webm", ".mov", ".m4v", ".mp3", ".wav", ".ogg", ".m4a", ".flac"} {
		if strings.HasSuffix(strings.Split(value, "?")[0], suffix) {
			return true
		}
	}
	return false
}

func dedupeWorkflowStrings(values []string) []string {
	seen := map[string]bool{}
	deduped := make([]string, 0, len(values))
	for _, item := range values {
		if !seen[item] {
			seen[item] = true
			deduped = append(deduped, item)
		}
	}
	return deduped
}
