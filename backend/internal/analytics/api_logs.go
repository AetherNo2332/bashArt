// 管理后台 API 调用日志的展示修饰、上游响应摘要补全与 CSV 导出。
//
// 日志只保存脱敏后的请求摘要；展示层不返回原始报文，媒体预览只走受控资源
// 访问合同或上游的 http(s) 预览地址，不暴露渠道密钥。

package analytics

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

// StripLogBodies 清空列表响应里的原始报文；原始报文只允许详情接口按单条读取。
func StripLogBodies(logs []model.ApiCallLog) {
	for index := range logs {
		logs[index].RequestBody = ""
		logs[index].ResponseBody = ""
	}
}

// LogReferences 返回日志展示所需的去重订单 ID 与媒体任务 ID。
func LogReferences(logs []model.ApiCallLog) (orderIDs []string, taskIDs []string) {
	seenOrders := make(map[string]struct{}, len(logs))
	seenTasks := make(map[string]struct{}, len(logs))
	for _, log := range logs {
		if log.Billable && log.BillingOrderID != "" {
			if _, exists := seenOrders[log.BillingOrderID]; !exists {
				seenOrders[log.BillingOrderID] = struct{}{}
				orderIDs = append(orderIDs, log.BillingOrderID)
			}
		}
		if !isMediaCapability(log.Capability) || log.TaskID == "" {
			continue
		}
		if _, exists := seenTasks[log.TaskID]; exists {
			continue
		}
		seenTasks[log.TaskID] = struct{}{}
		taskIDs = append(taskIDs, log.TaskID)
	}
	return orderIDs, taskIDs
}

func isMediaCapability(capability string) bool {
	return capability == "image" || capability == "video" || capability == "audio"
}

// DecorateLogs 填充渠道名、用户展示、订单计费快照与任务媒体预览。
//
// 历史日志允许读取逻辑删除渠道的名称，但只接收渠道名映射，不接触渠道密钥。
func DecorateLogs(logs []model.ApiCallLog, decoration Decoration) error {
	for index := range logs {
		if err := decorateLog(&logs[index], decoration); err != nil {
			return err
		}
	}
	return nil
}

func decorateLog(log *model.ApiCallLog, decoration Decoration) error {
	log.StartedAt = logStartTime(*log)
	log.ChannelName = channelDisplayName(log.ChannelID, decoration.ChannelNames)
	if user, exists := decoration.Users[log.UserID]; exists {
		log.UserDisplayName = user.DisplayName
		log.UserAccount = user.Username
	}
	if err := decorateBilling(log, decoration.Orders); err != nil {
		return err
	}
	decorateTaskMedia(log, decoration.Tasks)
	return nil
}

func logStartTime(log model.ApiCallLog) time.Time {
	if log.StartedAt.IsZero() {
		return log.CreatedAt
	}
	return log.StartedAt
}

func channelDisplayName(channelID string, names map[string]string) string {
	if channelID == "" {
		return "自定义渠道"
	}
	if name := names[channelID]; name != "" {
		return name
	}
	return "已删除渠道"
}

func decorateBilling(log *model.ApiCallLog, orders map[string]model.BillingOrder) error {
	if !log.Billable {
		return nil
	}
	order, exists := orders[log.BillingOrderID]
	if !exists || order.UserID != log.UserID {
		return nil
	}
	log.BillingAvailable = true
	log.BillingStatus = order.Status
	if order.ChannelID == log.ChannelID {
		log.CreditCostConfigured = order.CostPricing.Configured
		cost, err := billing.BillingCreditCost(order)
		if err != nil {
			return err
		}
		log.CreditCostMicrocredits = cost
	}
	// 预授权与实收分列：只有已结算订单才有实收，其余状态不能把预授权额当成扣费额。
	log.BillingReservedAmount = order.ReservedAmountMicrocredits
	if order.Status == model.BillingStatusSettled {
		settled := order.ActualAmountMicrocredits
		log.BillingSettledAmount = &settled
	}
	return nil
}

func decorateTaskMedia(log *model.ApiCallLog, tasks map[string]TaskRef) {
	task, exists := tasks[log.TaskID]
	if !exists || task.UserID != log.UserID {
		return
	}
	log.TaskStatus = task.Status
	log.MediaStage = task.MediaStage
	log.MediaPreviewURL, log.MediaPreviewKind = mediaPreviewURL(log.ID, task.PreviewURL, task.PreviewKind)
}

// mediaPreviewURL 把已持久化资源收敛到受控读取端点；外部 http(s) 预览地址只做
// 协议白名单透传。
func mediaPreviewURL(logID string, previewURL string, previewKind string) (string, string) {
	if assets.ResourceID(previewURL) != "" {
		return "/api/admin/api-logs/" + logID + "/media", previewKind
	}
	if strings.HasPrefix(previewURL, "https://") || strings.HasPrefix(previewURL, "http://") {
		return previewURL, previewKind
	}
	return "", ""
}

// APICallLogsCSV 导出管理端请求明细；列顺序与前端下载模板保持一致。
func APICallLogsCSV(logs []model.ApiCallLog) ([]byte, error) {
	var buffer bytes.Buffer
	buffer.WriteString("\xEF\xBB\xBF")
	writer := csv.NewWriter(&buffer)
	_ = writer.Write([]string{"时间", "用户", "用户账号", "渠道", "模型", "能力", "状态", "轮询次数", "耗时毫秒", "输入Token", "输出Token", "缓存Token", "预授权(微积分)", "实收(微积分)", "积分计费状态", "成本价格(微积分)", "上游估算费用(微单位)", "币种", "错误码", "错误"})
	for _, log := range logs {
		_ = writer.Write(apiCallLogCSVRow(log))
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func apiCallLogCSVRow(log model.ApiCallLog) []string {
	reservedAmount, settledAmount, billingStatus := "", "", ""
	if log.BillingAvailable {
		reservedAmount = strconv.FormatInt(log.BillingReservedAmount, 10)
		if log.BillingSettledAmount != nil {
			settledAmount = strconv.FormatInt(*log.BillingSettledAmount, 10)
		}
		billingStatus = string(log.BillingStatus)
	}
	upstreamCost := ""
	creditCost := ""
	if log.CreditCostMicrocredits != nil {
		creditCost = strconv.FormatInt(*log.CreditCostMicrocredits, 10)
	}
	if log.CostAvailable {
		upstreamCost = strconv.FormatInt(log.EstimatedCostMicros, 10)
	}
	return []string{logStartTime(log).UTC().Format(time.RFC3339), log.UserDisplayName, log.UserAccount, log.ChannelName, log.Model, log.Capability, string(log.Status), strconv.Itoa(log.PollCount), strconv.FormatInt(log.DurationMs, 10), strconv.FormatInt(log.InputTokens, 10), strconv.FormatInt(log.OutputTokens, 10), strconv.FormatInt(log.CachedTokens, 10), reservedAmount, settledAmount, billingStatus, creditCost, upstreamCost, log.Currency, log.ErrorCode, log.Error}
}

// AnalyticsCSV 导出运营统计明细；收入/成本/利润只挂在订单首条可计费调用上。
func AnalyticsCSV(logs []model.ApiCallLog, records map[string]FinancialRecord) ([]byte, error) {
	var buffer bytes.Buffer
	buffer.WriteString("\xEF\xBB\xBF")
	writer := csv.NewWriter(&buffer)
	_ = writer.Write([]string{"时间", "用户ID", "渠道ID", "任务ID", "能力", "请求阶段", "模型", "状态", "状态码", "耗时毫秒", "输入Token", "输出Token", "缓存Token", "媒体数量", "视频秒数", "收入(微积分)", "成本(微积分)", "利润(微积分)", "错误类型"})
	for _, log := range logs {
		_ = writer.Write(analyticsCSVRow(log, records))
	}
	writer.Flush()
	return buffer.Bytes(), writer.Error()
}

func analyticsCSVRow(log model.ApiCallLog, records map[string]FinancialRecord) []string {
	revenue, cost, profit := "", "", ""
	if record, exists := records[log.ID]; exists {
		revenue = strconv.FormatInt(record.Revenue, 10)
		if record.Cost != nil {
			cost = strconv.FormatInt(*record.Cost, 10)
			profit = strconv.FormatInt(record.Revenue-*record.Cost, 10)
		}
	}
	inputTokens, outputTokens, cachedTokens := "", "", ""
	if log.UsageAvailable {
		inputTokens = strconv.FormatInt(log.InputTokens, 10)
		outputTokens = strconv.FormatInt(log.OutputTokens, 10)
		cachedTokens = strconv.FormatInt(log.CachedTokens, 10)
	}
	return []string{log.CreatedAt.Format(time.RFC3339), log.UserID, log.ChannelID, log.TaskID, log.Capability, log.RequestKind, log.Model, string(log.Status), strconv.Itoa(log.StatusCode), strconv.FormatInt(log.DurationMs, 10), inputTokens, outputTokens, cachedTokens, strconv.Itoa(log.MediaCount), strconv.Itoa(log.VideoSeconds), revenue, cost, profit, classifyAPICallError(log)}
}

// ProviderSemantics 由调用方注入供应商错误语义，避免 analytics 依赖 app 或
// generation 的私有错误实现。
type ProviderSemantics struct {
	FailureDetails  func(payload map[string]any) (code string, message string)
	UserFacingError func(statusCode int, body string) string
}

// EnrichLog 从上游响应体补全请求 ID、token 用量、媒体数量和失败摘要。
func EnrichLog(log *model.ApiCallLog, responseBody []byte, semantics ProviderSemantics) {
	if log == nil {
		return
	}
	if log.ProviderRequestID == "" {
		log.ProviderRequestID = providerRequestIDFromPath(log.Path)
	}
	for _, payload := range ProviderResponsePayloads(responseBody) {
		enrichPayload(log, payload, semantics)
	}
	enrichFailureSummary(log, responseBody, semantics)
}

func enrichFailureSummary(log *model.ApiCallLog, responseBody []byte, semantics ProviderSemantics) {
	if semantics.UserFacingError == nil || log.Status != model.ApiCallStatusFailed || log.StatusCode < 400 {
		return
	}
	userMessage := semantics.UserFacingError(log.StatusCode, string(responseBody))
	detail := strings.TrimSpace(log.Error)
	if detail == "" || detail == userMessage || strings.Contains(userMessage, "；上游："+detail) {
		log.Error = userMessage
		return
	}
	if strings.Contains(detail, userMessage) {
		return
	}
	log.Error = kernel.TruncateRunes(userMessage+"；上游："+detail, 2_000)
}

func enrichPayload(log *model.ApiCallLog, payload map[string]any, semantics ProviderSemantics) {
	nestedTaskID := mergePayloadEnvelope(log, payload)
	applyPayloadFailure(log, payload, semantics)
	applyPayloadUsage(log, payload)
	applyProviderRequestID(log, payload, nestedTaskID)
	applyProviderStatus(log, payload, semantics)
	applyImageMediaCount(log, payload)
}

// mergePayloadEnvelope 把 data/response 内层字段提升到顶层，并返回 New API
// 视频包装里的真实任务 ID。
func mergePayloadEnvelope(log *model.ApiCallLog, payload map[string]any) string {
	nestedTaskID := ""
	if data, ok := payload["data"].(map[string]any); ok {
		if log.Capability == "video" && strings.Contains(log.Path, "/v1/video/generations") {
			if extracted, err := firstPayloadString(data, "task_id", "taskId"); err == nil {
				nestedTaskID = extracted
			}
		}
		copyMissingFields(payload, data)
	}
	if response, ok := payload["response"].(map[string]any); ok {
		copyMissingFields(payload, response)
	}
	return nestedTaskID
}

func copyMissingFields(destination map[string]any, source map[string]any) {
	for key, value := range source {
		if _, exists := destination[key]; !exists {
			destination[key] = value
		}
	}
}

func applyPayloadFailure(log *model.ApiCallLog, payload map[string]any, semantics ProviderSemantics) {
	if log.Status != model.ApiCallStatusFailed || semantics.FailureDetails == nil {
		return
	}
	errorCode, errorMessage := semantics.FailureDetails(payload)
	log.ErrorCode = errorCode
	if errorMessage != "" {
		log.Error = errorMessage
	}
}

func applyPayloadUsage(log *model.ApiCallLog, payload map[string]any) {
	arkVideo := log.Capability == "video" && strings.Contains(log.Path, "/contents/generations/tasks")
	usage, _ := payload["usage"].(map[string]any)
	// Anthropic 流式把输入与缓存用量放在 message_start.message.usage，
	// message_delta 只补输出。
	if message, ok := payload["message"].(map[string]any); ok && usage == nil {
		usage, _ = message["usage"].(map[string]any)
	}
	if log.Capability == "video" {
		log.InputTokens, log.CachedTokens, log.CacheWriteTokens = 0, 0, 0
		log.OutputTokens, log.UsageAvailable = videoCompletionTokens(payload, arkVideo)
	} else if usage != nil {
		applyTextTokenUsage(log, usage)
	}
	applyGeminiUsage(log, payload)
}

// applyTextTokenUsage 把各协议的文本 usage 归一为：InputTokens 含缓存命中和缓存写入，
// CachedTokens 是缓存命中，CacheWriteTokens 是缓存写入。结算按
// InputTokens - CachedTokens - CacheWriteTokens 计普通输入。
//
// OpenAI 兼容协议的 prompt_tokens / input_tokens 已包含缓存；百炼和 OpenRouter 的
// 缓存写入分别在 prompt_tokens_details.cache_creation_input_tokens 与
// cache_write_tokens。Anthropic 原生 usage 的 input_tokens 不含
// cache_read_input_tokens 和 cache_creation_input_tokens，这里补齐成总输入。
func applyTextTokenUsage(log *model.ApiCallLog, usage map[string]any) {
	inputTokens, inputAvailable := FirstInt64Value(usage, "input_tokens", "prompt_tokens")
	outputTokens, outputAvailable := FirstInt64Value(usage, "output_tokens", "completion_tokens")
	if outputAvailable {
		log.OutputTokens = outputTokens
	}
	if inputAvailable || outputAvailable {
		log.UsageAvailable = true
	}
	inputDetails, hasInputDetails := usage["input_tokens_details"].(map[string]any)
	promptDetails, hasPromptDetails := usage["prompt_tokens_details"].(map[string]any)
	if hasInputDetails {
		log.CachedTokens = firstInt64(inputDetails, "cached_tokens", "cache_read_input_tokens")
	}
	if hasPromptDetails && log.CachedTokens == 0 {
		log.CachedTokens = firstInt64(promptDetails, "cached_tokens", "cache_read_input_tokens")
	}
	if log.CachedTokens == 0 {
		log.CachedTokens = firstInt64(usage, "cached_tokens", "cache_read_input_tokens", "prompt_cache_hit_tokens")
	}
	for _, details := range []map[string]any{inputDetails, promptDetails} {
		if written, ok := FirstInt64Value(details, "cache_creation_input_tokens", "cache_write_tokens"); ok {
			log.CacheWriteTokens = written
		}
	}
	_, hasPromptTokens := usage["prompt_tokens"]
	written, hasWrite := FirstInt64Value(usage, "cache_creation_input_tokens")
	read, hasRead := FirstInt64Value(usage, "cache_read_input_tokens")
	// 只有带 Anthropic 缓存字段、且没有 OpenAI prompt_tokens / input_tokens_details
	// 的 usage 才按“不含缓存”补齐；LiteLLM 等网关把 cache_creation_input_tokens 放在
	// prompt_tokens 旁时是否已计入并不一致，保持原口径。
	if inputAvailable && !hasPromptTokens && !hasInputDetails && (hasWrite || hasRead) {
		log.CachedTokens, log.CacheWriteTokens = read, written
		inputTokens += read + written
	}
	if inputAvailable {
		log.InputTokens = inputTokens
	}
}

func applyGeminiUsage(log *model.ApiCallLog, payload map[string]any) {
	usageMetadata, ok := payload["usageMetadata"].(map[string]any)
	if !ok || log.Capability == "video" {
		return
	}
	inputTokens, inputAvailable := FirstInt64Value(usageMetadata, "promptTokenCount")
	outputTokens, outputAvailable := FirstInt64Value(usageMetadata, "candidatesTokenCount")
	if inputAvailable {
		log.InputTokens = inputTokens
	}
	if outputAvailable {
		log.OutputTokens = outputTokens
	}
	if inputAvailable || outputAvailable {
		log.UsageAvailable = true
	}
	log.CachedTokens = firstInt64(usageMetadata, "cachedContentTokenCount")
}

func videoCompletionTokens(payload map[string]any, arkProtocol bool) (int64, bool) {
	if status, exists := payload["status"]; exists {
		text, ok := status.(string)
		status := strings.ToLower(strings.TrimSpace(text))
		if !ok || (status != "succeeded" && (arkProtocol || (status != "completed" && status != "success"))) {
			return 0, false
		}
	}
	usage, _ := payload["usage"].(map[string]any)
	value, exists := usage["completion_tokens"]
	if !exists && !arkProtocol {
		value, exists = usage["output_tokens"]
	}
	if !exists {
		value = usage["total_tokens"]
	}
	// completion_tokens 一旦返回就是唯一结算依据，非法值不能用 total_tokens 掩盖。
	// JSON Number 保留整数精度，避免浮点取整把小数或超出 int64 的值变成可计费用量。
	number, ok := value.(json.Number)
	if !ok {
		return 0, false
	}
	tokens, err := number.Int64()
	if err != nil || tokens <= 0 {
		return 0, false
	}
	return tokens, true
}

func applyProviderRequestID(log *model.ApiCallLog, payload map[string]any, nestedTaskID string) {
	if extracted, err := firstPayloadString(payload, "task_id", "id", "request_id", "name"); err == nil {
		log.ProviderRequestID = kernel.FirstNonEmpty(nestedTaskID, extracted, log.ProviderRequestID)
		return
	}
	log.ProviderRequestID = kernel.FirstNonEmpty(nestedTaskID, log.ProviderRequestID)
}

func applyProviderStatus(log *model.ApiCallLog, payload map[string]any, semantics ProviderSemantics) {
	log.ProviderStatus = strings.ToLower(kernel.FirstNonEmpty(payloadString(payload, "status"), log.ProviderStatus))
	providerStatus := protocol.NormalizeStatus(log.ProviderStatus)
	if providerStatus != protocol.StatusFailed && providerStatus != protocol.StatusCancelled {
		return
	}
	log.Status = model.ApiCallStatusFailed
	if semantics.FailureDetails == nil {
		return
	}
	errorCode, errorMessage := semantics.FailureDetails(payload)
	log.ErrorCode = kernel.FirstNonEmpty(errorCode, log.ErrorCode)
	log.Error = kernel.FirstNonEmpty(errorMessage, log.Error)
}

func applyImageMediaCount(log *model.ApiCallLog, payload map[string]any) {
	if log.Capability != "image" {
		return
	}
	if data, ok := payload["data"].([]any); ok {
		log.MediaCount = len(data)
	} else if images, ok := payload["images"].([]any); ok {
		log.MediaCount = len(images)
	}
}

// ProviderResponsePayloads 解析整段 JSON 或 SSE data 事件；流式文本的用量只出现
// 在最后一个 data 事件中。
func ProviderResponsePayloads(responseBody []byte) []map[string]any {
	if len(responseBody) == 0 {
		return nil
	}
	if payload, ok := decodeProviderResponsePayload(responseBody); ok {
		return []map[string]any{payload}
	}

	result := make([]map[string]any, 0)
	scanner := bufio.NewScanner(bytes.NewReader(responseBody))
	scanner.Buffer(make([]byte, 64<<10), max(len(responseBody)+1, 64<<10))
	dataLines := make([]string, 0, 1)
	flush := func() {
		raw := strings.TrimSpace(strings.Join(dataLines, "\n"))
		dataLines = dataLines[:0]
		if raw == "" || raw == "[DONE]" {
			return
		}
		if event, ok := decodeProviderResponsePayload([]byte(raw)); ok {
			result = append(result, event)
		}
	}
	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	flush()
	return result
}

func decodeProviderResponsePayload(data []byte) (map[string]any, bool) {
	if !json.Valid(data) {
		return nil, false
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var payload map[string]any
	err := decoder.Decode(&payload)
	return payload, err == nil && payload != nil
}

func providerRequestIDFromPath(path string) string {
	parts := strings.Split(strings.Trim(strings.TrimSpace(path), "/"), "/")
	for index := len(parts) - 1; index >= 0; index-- {
		part := strings.TrimSpace(parts[index])
		if part == "" || part == "content" || part == "download" {
			continue
		}
		if index > 0 && (parts[index-1] == "videos" || parts[index-1] == "tasks") {
			return part
		}
		break
	}
	return ""
}

// payloadString 读取异构 JSON map 中的可选字符串字段。
func payloadString(payload map[string]any, key string) string {
	if payload == nil {
		return ""
	}
	raw, exists := payload[key]
	if !exists || raw == nil {
		return ""
	}
	text, _ := raw.(string)
	return text
}

// firstPayloadString 复刻 platform.FirstJSONString 的字段优先级：缺失或 null 跳过，
// 存在的非字符串字段记为协议错误，但后续键仍可给出有效字符串。
func firstPayloadString(payload map[string]any, keys ...string) (string, error) {
	var typeErr error
	for _, key := range keys {
		raw, exists := payload[key]
		if !exists || raw == nil {
			continue
		}
		text, ok := raw.(string)
		if !ok {
			if typeErr == nil {
				typeErr = fmt.Errorf("field %s: expected string, got %T", key, raw)
			}
			continue
		}
		if text = strings.TrimSpace(text); text != "" {
			return text, nil
		}
	}
	if typeErr != nil {
		return "", typeErr
	}
	return "", nil
}

func firstInt64(values map[string]any, keys ...string) int64 {
	value, _ := FirstInt64Value(values, keys...)
	return value
}

// FirstInt64Value 读取异构 JSON map 中第一个可解析为 int64 的字段。
func FirstInt64Value(values map[string]any, keys ...string) (int64, bool) {
	for _, key := range keys {
		switch value := values[key].(type) {
		case float64:
			return int64(value), true
		case int64:
			return value, true
		case json.Number:
			parsed, err := value.Int64()
			return parsed, err == nil
		}
	}
	return 0, false
}
