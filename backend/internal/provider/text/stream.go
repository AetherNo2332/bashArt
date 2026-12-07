package text

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/protocol"
)

var sseFrameBoundary = regexp.MustCompile(`\r?\n\r?\n`)

// ParseTextEventStream 把完整 SSE 响应体合并成正文，用于非增量读取的文本任务。
func ParseTextEventStream(data []byte, protocolID string) (string, error) {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 64<<10), len(data)+1)
	var result strings.Builder
	var eventName string
	var dataLines []string

	flush := func() error {
		if len(dataLines) == 0 {
			eventName = ""
			return nil
		}
		raw := strings.TrimSpace(strings.Join(dataLines, "\n"))
		dataLines = nil
		if raw == "" || raw == "[DONE]" {
			eventName = ""
			return nil
		}
		var payload map[string]interface{}
		if err := json.Unmarshal([]byte(raw), &payload); err != nil {
			return fmt.Errorf("流式文本事件解析失败：%w", err)
		}
		if eventName == "error" {
			if err := ValidatePayload(payload); err != nil {
				return err
			}
			return errors.New("上游流式文本请求失败")
		}
		if err := ValidatePayload(payload); err != nil {
			return err
		}
		if protocolID == "responses" {
			result.WriteString(stringField(payload, "delta"))
		} else if protocolID == "claude-api" {
			delta, _ := payload["delta"].(map[string]interface{})
			if stringField(delta, "type") == "text_delta" {
				result.WriteString(stringField(delta, "text"))
			}
		} else {
			choices, _ := payload["choices"].([]interface{})
			for _, choice := range choices {
				record, _ := choice.(map[string]interface{})
				delta, _ := record["delta"].(map[string]interface{})
				result.WriteString(StreamContentText(delta["content"]))
			}
		}
		eventName = ""
		return nil
	}

	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			if err := flush(); err != nil {
				return "", err
			}
			continue
		}
		switch {
		case strings.HasPrefix(line, "event:"):
			eventName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			value := strings.TrimPrefix(line, "data:")
			dataLines = append(dataLines, strings.TrimPrefix(value, " "))
		}
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("读取流式文本响应失败：%w", err)
	}
	if err := flush(); err != nil {
		return "", err
	}
	if result.Len() == 0 {
		return "", errors.New("流式文本接口没有返回内容")
	}
	return result.String(), nil
}

// StreamContentText 读取 Chat Completions delta.content 的字符串或分段数组形态。
func StreamContentText(value interface{}) string {
	if text, ok := value.(string); ok {
		return text
	}
	parts, ok := value.([]interface{})
	if !ok {
		return ""
	}
	var result strings.Builder
	for _, part := range parts {
		record, _ := part.(map[string]interface{})
		result.WriteString(stringField(record, "text"))
	}
	return result.String()
}

// StreamingTextDeltaParser 按 SSE 帧边界合并普通文本增量；跨 chunk 的半帧留在缓冲区。
type StreamingTextDeltaParser struct {
	protocol string
	buffer   string
	emit     func(string)
}

// NewStreamingTextDeltaParser 创建普通文本增量解析器。
func NewStreamingTextDeltaParser(protocolID string, emit func(string)) *StreamingTextDeltaParser {
	return &StreamingTextDeltaParser{protocol: protocolID, emit: emit}
}

// Consume 喂入一段响应 chunk；非 event-stream 直接忽略。
func (p *StreamingTextDeltaParser) Consume(mimeType string, chunk []byte) {
	if p == nil || p.emit == nil || !strings.Contains(strings.ToLower(mimeType), "event-stream") || len(chunk) == 0 {
		return
	}
	p.buffer += string(chunk)
	p.consumeFrames(false)
}

// Flush 处理缓冲区里最后一个没有空行结尾的帧。
func (p *StreamingTextDeltaParser) Flush() {
	if p == nil || p.emit == nil {
		return
	}
	p.consumeFrames(true)
}

func (p *StreamingTextDeltaParser) consumeFrames(flush bool) {
	for {
		match := sseFrameBoundary.FindStringIndex(p.buffer)
		if match == nil {
			break
		}
		p.consumeFrame(p.buffer[:match[0]])
		p.buffer = p.buffer[match[1]:]
	}
	if flush && strings.TrimSpace(p.buffer) != "" {
		p.consumeFrame(p.buffer)
		p.buffer = ""
	}
}

func (p *StreamingTextDeltaParser) consumeFrame(frame string) {
	var eventName string
	var dataLines []string
	for _, line := range strings.Split(strings.ReplaceAll(frame, "\r\n", "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, "event:"):
			eventName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	raw := strings.TrimSpace(strings.Join(dataLines, "\n"))
	if raw == "" || raw == "[DONE]" {
		return
	}
	var payload map[string]interface{}
	if json.Unmarshal([]byte(raw), &payload) != nil {
		return
	}
	if delta := StreamingTextDelta(p.protocol, eventName, payload); delta != "" {
		p.emit(delta)
	}
}

// StreamingTextDelta 按协议从单个流事件里取正文增量。
func StreamingTextDelta(protocolID string, eventName string, payload map[string]interface{}) string {
	if protocolID == "responses" {
		eventType := FirstNonEmpty(strings.TrimSpace(eventName), stringField(payload, "type"))
		if eventType == "response.output_text.delta" || eventType == "output_text.delta" || eventType == "" || eventType == "message" {
			return stringField(payload, "delta")
		}
		return ""
	}
	if protocolID == "claude-api" {
		delta, _ := payload["delta"].(map[string]interface{})
		if stringField(delta, "type") == "text_delta" {
			return stringField(delta, "text")
		}
		return ""
	}
	choices, _ := payload["choices"].([]interface{})
	var result strings.Builder
	for _, choice := range choices {
		record, _ := choice.(map[string]interface{})
		delta, _ := record["delta"].(map[string]interface{})
		result.WriteString(StreamContentText(delta["content"]))
	}
	return result.String()
}

// ValidatePayload 识别供应商在 200 响应体里夹带的业务错误。
func ValidatePayload(payload map[string]interface{}) error {
	if code, ok := payload["code"].(float64); ok && code != 0 {
		rawMessage := defaultString(stringField(payload, "msg"), "请求失败")
		return generation.NewPayloadError(rawMessage, generation.PayloadErrorMessage(rawMessage))
	}
	if errValue, ok := payload["error"].(map[string]interface{}); ok {
		if message := stringField(errValue, "message"); message != "" {
			return generation.NewPayloadError(message, generation.PayloadErrorMessage(message))
		}
	}
	return nil
}

// ExtractTextPayload 按协议从完整（非流式）响应里取正文。
func ExtractTextPayload(payload map[string]interface{}, protocolID string) string {
	if protocolID == "claude-api" {
		content, _ := payload["content"].([]interface{})
		var result strings.Builder
		for _, item := range content {
			record, _ := item.(map[string]interface{})
			if stringField(record, "type") == "text" {
				result.WriteString(stringField(record, "text"))
			}
		}
		return result.String()
	}
	if protocolID == "responses" {
		value := stringField(payload, "output_text")
		if value == "" {
			value = ExtractResponseText(payload)
		}
		return value
	}
	return ExtractChatCompletionText(payload)
}

// ExtractResponseText 合并 Responses API output[].content[].text。
func ExtractResponseText(payload map[string]interface{}) string {
	output, ok := payload["output"].([]interface{})
	if !ok {
		return ""
	}
	var chunks []string
	for _, item := range output {
		record, ok := item.(map[string]interface{})
		if !ok || record["type"] != "message" {
			continue
		}
		content, _ := record["content"].([]interface{})
		for _, part := range content {
			partRecord, ok := part.(map[string]interface{})
			if ok && stringField(partRecord, "text") != "" {
				chunks = append(chunks, stringField(partRecord, "text"))
			}
		}
	}
	return strings.Join(chunks, "")
}

// ExtractChatCompletionText 合并 Chat Completions choices 里的正文。
func ExtractChatCompletionText(payload map[string]interface{}) string {
	if data, ok := payload["data"].(map[string]interface{}); ok {
		payload = data
	}
	choices, ok := payload["choices"].([]interface{})
	if !ok {
		return ""
	}
	var chunks []string
	for _, choice := range choices {
		record, ok := choice.(map[string]interface{})
		if !ok {
			continue
		}
		if message, ok := record["message"].(map[string]interface{}); ok {
			if text := stringField(message, "content"); text != "" {
				chunks = append(chunks, text)
			}
		}
		if text := stringField(record, "text"); text != "" {
			chunks = append(chunks, text)
		}
	}
	return strings.Join(chunks, "")
}

// ExtractResponseReasoning 合并 Responses API 的 reasoning summary/content。
func ExtractResponseReasoning(payload map[string]interface{}) string {
	var chunks []string
	for _, value := range InterfaceSlice(payload["output"]) {
		item, _ := value.(map[string]interface{})
		if stringField(item, "type") != "reasoning" {
			continue
		}
		for _, key := range []string{"summary", "content"} {
			for _, part := range InterfaceSlice(item[key]) {
				record, _ := part.(map[string]interface{})
				if text := strings.TrimSpace(stringField(record, "text")); text != "" {
					chunks = append(chunks, text)
				}
			}
		}
	}
	return strings.Join(chunks, "\n")
}

// FirstRawString 返回第一个非空字符串，并原样保留首尾空白。流式增量逐 token 到达，
// 空格常常就在 token 开头（" user"）；用会 TrimSpace 的版本会把词粘在一起。
func FirstRawString(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// FirstNonEmpty 返回第一个去除首尾空白后非空的字符串（返回去除空白后的值）。
func FirstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// InterfaceSlice 把 JSON 数组断言成 []interface{}，失败返回 nil。
func InterfaceSlice(value interface{}) []interface{} {
	items, _ := value.([]interface{})
	return items
}

// CloneStringAnyMap 浅拷贝 map[string]interface{}。
func CloneStringAnyMap(value map[string]interface{}) map[string]interface{} {
	cloned := make(map[string]interface{}, len(value)+1)
	for key, item := range value {
		cloned[key] = item
	}
	return cloned
}

func stringField(payload map[string]interface{}, key string) string {
	value, _ := payload[key].(string)
	return value
}

// AttachPiUsage 把已映射的用量写进结果；空用量表示上游没报，保持未知。
func AttachPiUsage(result map[string]interface{}, usage map[string]any) {
	if len(usage) > 0 {
		result["usage"] = usage
	}
}

// AgentStreamOptions 是 agent 流解析器需要的宿主钩子：错误分类和完成事件解析
// 仍由调用方决定，解析器只负责帧、增量与合并。
type AgentStreamOptions struct {
	Wire            string
	EmitText        func(string)
	EmitReasoning   func(string)
	ValidatePayload func(raw json.RawMessage) error
	ParseCompleted  func(raw json.RawMessage) (json.RawMessage, error)
}

// AgentStreamParser 是 text 子包对 SSE 与供应商事件状态机的封装。
type AgentStreamParser struct {
	*protocol.TextAgentStreamParser
}

// NewAgentStreamParser 创建 agent 流解析器。
func NewAgentStreamParser(options AgentStreamOptions) *AgentStreamParser {
	return &AgentStreamParser{TextAgentStreamParser: protocol.NewTextAgentStreamParser(protocol.TextAgentStreamOptions{
		Wire:            options.Wire,
		EmitText:        options.EmitText,
		EmitReasoning:   options.EmitReasoning,
		ValidatePayload: options.ValidatePayload,
		ParseCompleted:  options.ParseCompleted,
	})}
}

// Consume 喂入流式 chunk。
func (p *AgentStreamParser) Consume(mimeType string, chunk []byte) {
	if p == nil || p.TextAgentStreamParser == nil {
		return
	}
	p.TextAgentStreamParser.Consume(mimeType, chunk)
}

// Flush 结束最后一个事件。
func (p *AgentStreamParser) Flush() {
	if p == nil || p.TextAgentStreamParser == nil {
		return
	}
	p.TextAgentStreamParser.Flush()
}

// Result 返回合并后的 agent 结果。
func (p *AgentStreamParser) Result() (map[string]interface{}, error) {
	if p == nil || p.TextAgentStreamParser == nil {
		return nil, nil
	}
	raw, err := p.TextAgentStreamParser.Result()
	if err != nil || len(raw) == 0 {
		return nil, err
	}
	var payload map[string]interface{}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	return payload, nil
}

// DecodeRawPayload 把 json.RawMessage 解成 map。
func DecodeRawPayload(raw json.RawMessage) (map[string]interface{}, error) {
	var payload map[string]interface{}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	return payload, nil
}
