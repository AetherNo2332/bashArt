package text

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
)

var toolMentionPattern = regexp.MustCompile(`@\[tool:(\w+):(\d+):([^:\]]+):([^\]]+)\]`)

// ReadableToolMentions 把发给模型的文本里 @[tool:type:ID:label:icon] 的标签从
// encodeURIComponent 形式还原成可读文字。部分 Claude 中转（Kiro）会把百分号编码的
// 中文标签误判为非法工具参数名并整单 400；令牌结构所需的 % : ] 以及 JSON 文本里的
// " \ 仍保持转义，还原后的令牌照样能被前后端解析。
func ReadableToolMentions(value string) string {
	return toolMentionPattern.ReplaceAllStringFunc(value, func(token string) string {
		match := toolMentionPattern.FindStringSubmatch(token)
		label, err := url.PathUnescape(match[3])
		if err != nil {
			return token
		}
		var readable strings.Builder
		for _, r := range label {
			if r < 0x20 || strings.ContainsRune(`%:]"\`, r) {
				fmt.Fprintf(&readable, "%%%02X", r)
				continue
			}
			readable.WriteRune(r)
		}
		return fmt.Sprintf("@[tool:%s:%s:%s:%s]", match[1], match[2], readable.String(), match[4])
	})
}

// ReadableMessages 复制消息并把文本内容里的工具标签还原成可读文字。
func ReadableMessages(messages []map[string]interface{}) []map[string]interface{} {
	result := make([]map[string]interface{}, len(messages))
	for index, message := range messages {
		copied := make(map[string]interface{}, len(message))
		for key, value := range message {
			copied[key] = value
		}
		switch content := message["content"].(type) {
		case string:
			copied["content"] = ReadableToolMentions(content)
		case []interface{}:
			parts := make([]interface{}, len(content))
			for partIndex, value := range content {
				part, _ := value.(map[string]interface{})
				if stringField(part, "type") != "text" {
					parts[partIndex] = value
					continue
				}
				copiedPart := make(map[string]interface{}, len(part))
				for key, item := range part {
					copiedPart[key] = item
				}
				copiedPart["text"] = ReadableToolMentions(stringField(part, "text"))
				parts[partIndex] = copiedPart
			}
			copied["content"] = parts
		}
		result[index] = copied
	}
	return result
}

// ExpandCanonicalAgentRequest 校验协议中立请求并展开成各协议请求体。
func ExpandCanonicalAgentRequest(source *generation.CanonicalAgentRequest, config generation.Config, declarative bool) (*generation.AgentToolRequests, error) {
	if len(source.Messages) == 0 {
		return nil, errors.New("画布 Agent 请求缺少会话内容")
	}
	if err := validateCanonicalAgentMessages(source.Messages); err != nil {
		return nil, err
	}
	if err := validateCanonicalAgentTools(source.Tools); err != nil {
		return nil, err
	}
	if err := validateCanonicalAgentToolChoice(source.ToolChoice); err != nil {
		return nil, err
	}
	request := *source
	request.Messages = ReadableMessages(withCanonicalSystemPrompt(source.Messages, source.SystemPrompt))
	return buildCanonicalAgentRequests(&request, config, declarative), nil
}

func validateCanonicalAgentMessages(messages []map[string]interface{}) error {
	for _, message := range messages {
		if stringField(message, "type") == "function_call" {
			if stringField(message, "call_id") == "" || stringField(message, "name") == "" {
				return errors.New("画布 Agent 工具调用缺少标识或名称")
			}
			if _, ok := message["arguments"].(string); !ok {
				return errors.New("画布 Agent 工具调用参数无效")
			}
			continue
		}
		if stringField(message, "type") != "" {
			return errors.New("画布 Agent 会话条目类型无效")
		}
		switch stringField(message, "role") {
		case "system", "user", "assistant":
		case "tool":
			if stringField(message, "tool_call_id") == "" {
				return errors.New("画布 Agent 工具结果缺少调用标识")
			}
			if _, ok := message["content"].(string); !ok {
				return errors.New("画布 Agent 工具结果内容无效")
			}
		default:
			return errors.New("画布 Agent 会话角色无效")
		}
		if err := ValidateCanonicalAgentContent(message["content"]); err != nil {
			return err
		}
	}
	return nil
}

func validateCanonicalAgentTools(tools []map[string]interface{}) error {
	for _, tool := range tools {
		function, ok := tool["function"].(map[string]interface{})
		if !ok || stringField(function, "name") == "" {
			return errors.New("画布 Agent 工具定义缺少名称")
		}
	}
	return nil
}

func validateCanonicalAgentToolChoice(value interface{}) error {
	switch choice := value.(type) {
	case string:
		if choice != "auto" && choice != "required" {
			return errors.New("画布 Agent 工具选择无效")
		}
	case map[string]interface{}:
		if stringField(choice, "type") != "function" || stringField(choice, "name") == "" {
			return errors.New("画布 Agent 工具选择缺少名称")
		}
	default:
		return errors.New("画布 Agent 请求缺少工具选择")
	}
	return nil
}

// withCanonicalSystemPrompt 把系统提示补到会话最前面；已存在相同角色提示时不重复插入。
func withCanonicalSystemPrompt(messages []map[string]interface{}, systemPrompt string) []map[string]interface{} {
	prompt := strings.TrimSpace(systemPrompt)
	if prompt == "" {
		return messages
	}
	for _, message := range messages {
		if stringField(message, "role") == "system" && strings.TrimSpace(stringField(message, "content")) == prompt {
			return messages
		}
	}
	return append([]map[string]interface{}{{"role": "system", "content": prompt}}, messages...)
}

func buildCanonicalAgentRequests(request *generation.CanonicalAgentRequest, config generation.Config, declarative bool) *generation.AgentToolRequests {
	result := &generation.AgentToolRequests{}
	if declarative {
		result.ChatCompletion = CanonicalAgentChatBody(request, false)
		result.Responses = CanonicalAgentResponsesBody(request)
		result.Claude = ClaudeAgentBody(CanonicalAgentChatBody(request, true))
		result.Claude["model"] = config.Model
		result.Gemini = CanonicalAgentGeminiBody(request)
		return result
	}
	switch config.InterfaceType {
	case string(model.ChannelInterfaceOpenAIResponse):
		result.Responses = CanonicalAgentResponsesBody(request)
	case string(model.ChannelInterfaceClaudeAPI):
		result.Claude = ClaudeAgentBody(CanonicalAgentChatBody(request, true))
	default:
		result.ChatCompletion = CanonicalAgentChatBody(request, false)
	}
	return result
}

// CanonicalAgentChatBody 生成 Chat Completions / Claude 的会话与工具定义。
func CanonicalAgentChatBody(source *generation.CanonicalAgentRequest, claude bool) map[string]interface{} {
	messages := make([]interface{}, 0, len(source.Messages))
	format := "chat"
	if claude {
		format = "claude"
	}
	for index := 0; index < len(source.Messages); {
		message := source.Messages[index]
		if stringField(message, "type") == "function_call" {
			calls := []interface{}{}
			for index < len(source.Messages) && stringField(source.Messages[index], "type") == "function_call" {
				call := source.Messages[index]
				arguments := call["arguments"]
				if claude {
					arguments = canonicalAgentJSONObject(arguments)
				}
				calls = append(calls, map[string]interface{}{
					"id": call["call_id"], "type": "function",
					"function": map[string]interface{}{"name": call["name"], "arguments": arguments},
				})
				index++
			}
			messages = append(messages, map[string]interface{}{"role": "assistant", "content": nil, "tool_calls": calls})
			continue
		}
		converted := map[string]interface{}{"role": message["role"], "content": canonicalAgentContent(message["content"], format)}
		if calls := CanonicalAgentToolCalls(message["tool_calls"]); len(calls) > 0 {
			// Runtime calls are protocol-neutral; materialize the wire discriminator here.
			wireCalls := make([]interface{}, 0, len(calls))
			for _, call := range calls {
				call["type"] = "function"
				if function, ok := call["function"].(map[string]interface{}); claude && ok {
					// Only Claude history requires object input; retain the raw
					// canonical arguments for validation and other protocols.
					function["arguments"] = canonicalAgentJSONObject(function["arguments"])
				}
				wireCalls = append(wireCalls, call)
			}
			converted["tool_calls"] = wireCalls
		}
		if claude && stringField(message, "role") == "system" {
			converted["content"] = CanonicalAgentText(message["content"])
		}
		if source.PassReasoning && stringField(message, "role") == "assistant" {
			AttachCanonicalAgentReasoning(converted, message, claude)
		}
		if stringField(message, "role") == "tool" {
			converted["tool_call_id"] = message["tool_call_id"]
		}
		messages = append(messages, converted)
		index++
	}
	tools := make([]interface{}, 0, len(source.Tools))
	for _, tool := range source.Tools {
		tools = append(tools, tool)
	}
	choice := source.ToolChoice
	if named, ok := choice.(map[string]interface{}); ok {
		choice = map[string]interface{}{"type": "function", "function": map[string]interface{}{"name": named["name"]}}
	}
	// 允许多个独立工具调用在同一个响应里返回：实测模型会主动规划"4 张图一次性并行读"，
	// 而执行侧本来就按 state.Calls 数组逐个执行（同批内不产生模型往返）。写死 false 时
	// 每个工具调用都独占一次模型往返，等于把 Agent 的步数放大数倍。
	body := map[string]interface{}{"messages": messages, "tools": tools, "tool_choice": choice, "parallel_tool_calls": true}
	if !claude && source.PromptCacheKey != "" {
		body["prompt_cache_key"] = source.PromptCacheKey
	}
	return body
}

// CanonicalAgentResponsesBody 生成 Responses API 请求体。
func CanonicalAgentResponsesBody(source *generation.CanonicalAgentRequest) map[string]interface{} {
	messages := make([]interface{}, 0, len(source.Messages))
	for _, message := range source.Messages {
		switch {
		case stringField(message, "type") == "function_call":
			messages = append(messages, map[string]interface{}{
				"type": "function_call", "call_id": message["call_id"], "name": message["name"], "arguments": message["arguments"],
			})
		case stringField(message, "role") == "tool":
			messages = append(messages, map[string]interface{}{"type": "function_call_output", "call_id": message["tool_call_id"], "output": message["content"]})
		default:
			messages = append(messages, map[string]interface{}{"role": message["role"], "content": canonicalAgentContent(message["content"], "responses")})
			for _, call := range CanonicalAgentToolCalls(message["tool_calls"]) {
				function, _ := call["function"].(map[string]interface{})
				messages = append(messages, map[string]interface{}{"type": "function_call", "call_id": call["id"], "name": function["name"], "arguments": function["arguments"]})
			}
		}
	}
	tools := make([]interface{}, 0, len(source.Tools))
	for _, tool := range source.Tools {
		function, _ := tool["function"].(map[string]interface{})
		converted := CloneStringAnyMap(function)
		converted["type"] = "function"
		tools = append(tools, converted)
	}
	body := map[string]interface{}{"input": messages, "tools": tools, "tool_choice": source.ToolChoice, "parallel_tool_calls": true}
	if source.PromptCacheKey != "" {
		body["prompt_cache_key"] = source.PromptCacheKey
	}
	return body
}

// CanonicalAgentGeminiBody 生成 Gemini generateContent 请求体。
func CanonicalAgentGeminiBody(source *generation.CanonicalAgentRequest) map[string]interface{} {
	contents := make([]interface{}, 0, len(source.Messages))
	var system []string
	callNames := map[string]string{}
	previousFunctionCall, previousToolResult := false, false
	for _, message := range source.Messages {
		role := "user"
		var parts interface{}
		switch {
		case stringField(message, "type") == "function_call":
			id, name := stringField(message, "call_id"), stringField(message, "name")
			callNames[id] = name
			part := map[string]interface{}{"functionCall": map[string]interface{}{"id": id, "name": name, "args": canonicalAgentJSONObject(message["arguments"])}}
			if signature := stringField(message, "thoughtSignature"); signature != "" {
				part["thoughtSignature"] = signature
			}
			role, parts = "model", []interface{}{part}
		case stringField(message, "role") == "system":
			if text := CanonicalAgentText(message["content"]); text != "" {
				system = append(system, text)
			}
			continue
		case stringField(message, "role") == "tool":
			id := stringField(message, "tool_call_id")
			name := callNames[id]
			if name == "" {
				name = "tool_result"
			}
			parts = []interface{}{map[string]interface{}{"functionResponse": map[string]interface{}{
				"id": id, "name": name, "response": map[string]interface{}{"result": canonicalAgentJSONValue(message["content"])},
			}}}
		default:
			if stringField(message, "role") == "assistant" {
				role = "model"
			}
			parts = canonicalAgentContent(message["content"], "gemini")
			if role == "model" {
				parts = canonicalAgentGeminiAssistantParts(message, parts, callNames)
			}
		}
		functionCall := stringField(message, "type") == "function_call"
		toolResult := stringField(message, "role") == "tool"
		// Keep parallel calls and their results in one ordered model/user turn.
		if len(contents) > 0 && ((functionCall && previousFunctionCall) || (toolResult && previousToolResult)) {
			previous := contents[len(contents)-1].(map[string]interface{})
			previous["parts"] = append(InterfaceSlice(previous["parts"]), InterfaceSlice(parts)...)
		} else {
			contents = append(contents, map[string]interface{}{"role": role, "parts": parts})
		}
		previousFunctionCall, previousToolResult = functionCall, toolResult
	}
	body := map[string]interface{}{"contents": contents}
	if len(system) > 0 {
		body["systemInstruction"] = map[string]interface{}{"parts": []interface{}{map[string]interface{}{"text": strings.Join(system, "\n\n")}}}
	}
	if len(source.Tools) > 0 {
		declarations := make([]interface{}, 0, len(source.Tools))
		for _, tool := range source.Tools {
			function, _ := tool["function"].(map[string]interface{})
			declaration := CloneStringAnyMap(function)
			delete(declaration, "strict")
			declarations = append(declarations, declaration)
		}
		choice := map[string]interface{}{"mode": "AUTO"}
		if named, ok := source.ToolChoice.(map[string]interface{}); ok {
			choice["mode"], choice["allowedFunctionNames"] = "ANY", []interface{}{named["name"]}
		} else if source.ToolChoice == "required" {
			choice["mode"] = "ANY"
		}
		body["tools"] = []interface{}{map[string]interface{}{"functionDeclarations": declarations}}
		body["toolConfig"] = map[string]interface{}{"functionCallingConfig": choice}
	}
	return body
}

func canonicalAgentContent(content interface{}, format string) interface{} {
	items, array := content.([]interface{})
	if !array {
		if content == nil {
			content = ""
		}
		if format == "gemini" {
			return []interface{}{map[string]interface{}{"text": content}}
		}
		return content
	}
	result := make([]interface{}, 0, len(items))
	for _, value := range items {
		item, _ := value.(map[string]interface{})
		if stringField(item, "type") == "text" {
			result = append(result, canonicalAgentTextPart(item, format))
			continue
		}
		result = append(result, canonicalAgentMediaPart(item, format))
	}
	return result
}

func canonicalAgentTextPart(item map[string]interface{}, format string) map[string]interface{} {
	part := map[string]interface{}{"text": item["text"]}
	if format == "gemini" {
		return part
	}
	part["type"] = "text"
	if format == "responses" {
		part["type"] = "input_text"
	}
	return part
}

func canonicalAgentMediaPart(item map[string]interface{}, format string) map[string]interface{} {
	kind := stringField(item, "type")
	file, _ := item[kind].(map[string]interface{})
	url := stringField(file, "url")
	mimeType := stringField(file, "mimeType")
	if kind == "image_url" {
		mimeType = "image/png"
	}
	inlineMIME, inlineData, inline := canonicalAgentDataURL(url)
	switch format {
	case "responses":
		return canonicalAgentResponsesMediaPart(kind, file, url)
	case "claude":
		return canonicalAgentClaudeMediaPart(kind, file, url, inlineMIME, inlineData, inline)
	case "gemini":
		if inline {
			return map[string]interface{}{"inlineData": map[string]interface{}{"mimeType": inlineMIME, "data": inlineData}}
		}
		return map[string]interface{}{"fileData": map[string]interface{}{"fileUri": url, "mimeType": mimeType}}
	default:
		if kind == "file_url" {
			return map[string]interface{}{"type": "file", "file": canonicalAgentFilePayload(file, url)}
		}
		return item
	}
}

func canonicalAgentResponsesMediaPart(kind string, file map[string]interface{}, url string) map[string]interface{} {
	if kind != "file_url" {
		return map[string]interface{}{"type": "input_image", "image_url": url}
	}
	part := map[string]interface{}{"type": "input_file", "filename": file["name"]}
	if strings.HasPrefix(url, "data:") {
		part["file_data"] = url
	} else {
		part["file_url"] = url
	}
	return part
}

func canonicalAgentClaudeMediaPart(kind string, file map[string]interface{}, url, inlineMIME, inlineData string, inline bool) map[string]interface{} {
	if inline {
		blockType := "image"
		if kind == "file_url" && inlineMIME == "application/pdf" {
			blockType = "document"
		}
		return map[string]interface{}{"type": blockType, "source": map[string]interface{}{"type": "base64", "media_type": inlineMIME, "data": inlineData}}
	}
	if kind == "image_url" {
		return map[string]interface{}{"type": "image", "source": map[string]interface{}{"type": "url", "url": url}}
	}
	return map[string]interface{}{"type": "text", "text": stringField(file, "name") + ": " + url}
}

func canonicalAgentFilePayload(file map[string]interface{}, url string) map[string]interface{} {
	payload := map[string]interface{}{"filename": file["name"]}
	if strings.HasPrefix(url, "data:") {
		payload["file_data"] = url
	} else {
		payload["file_url"] = url
	}
	return payload
}

func canonicalAgentDataURL(value string) (string, string, bool) {
	if !strings.HasPrefix(value, "data:") {
		return "", "", false
	}
	mimeType, data, ok := strings.Cut(strings.TrimPrefix(value, "data:"), ";base64,")
	return mimeType, data, ok && mimeType != "" && data != ""
}

// ValidateCanonicalAgentContent 校验 canonical 消息内容只含允许的文本与素材块。
func ValidateCanonicalAgentContent(content interface{}) error {
	if _, ok := content.(string); ok {
		return nil
	}
	parts, ok := content.([]interface{})
	if !ok {
		return errors.New("画布 Agent 消息内容无效")
	}
	for _, value := range parts {
		part, _ := value.(map[string]interface{})
		switch kind := stringField(part, "type"); kind {
		case "text":
			if _, ok := part["text"].(string); !ok {
				return errors.New("画布 Agent 文本内容无效")
			}
		case "image_url", "file_url":
			file, _ := part[kind].(map[string]interface{})
			if stringField(file, "url") == "" {
				return errors.New("画布 Agent 素材地址为空")
			}
			if kind == "file_url" && (stringField(file, "name") == "" || stringField(file, "mimeType") == "") {
				return errors.New("画布 Agent 文件缺少名称或类型")
			}
		default:
			return errors.New("画布 Agent 消息内容类型无效")
		}
	}
	return nil
}

func canonicalAgentJSONValue(value interface{}) interface{} {
	if raw, ok := value.(string); ok {
		var parsed interface{}
		if json.Unmarshal([]byte(raw), &parsed) == nil {
			return parsed
		}
	}
	return value
}

// CanonicalAgentToolCalls 把 canonical 工具调用数组统一解码成 map 列表。
func CanonicalAgentToolCalls(value interface{}) []map[string]interface{} {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	var calls []map[string]interface{}
	if json.Unmarshal(raw, &calls) != nil {
		return nil
	}
	return calls
}

func canonicalAgentJSONObject(value interface{}) map[string]interface{} {
	if parsed, ok := canonicalAgentJSONValue(value).(map[string]interface{}); ok {
		return parsed
	}
	return map[string]interface{}{}
}

// CanonicalAgentText 取 canonical 消息内容里的纯文本。
func CanonicalAgentText(content interface{}) string {
	if text, ok := content.(string); ok {
		return text
	}
	var texts []string
	if parts, ok := content.([]interface{}); ok {
		for _, value := range parts {
			part, _ := value.(map[string]interface{})
			if stringField(part, "type") == "text" {
				texts = append(texts, stringField(part, "text"))
			} else if image, ok := part["image_url"].(map[string]interface{}); ok {
				texts = append(texts, stringField(image, "url"))
			} else if file, ok := part["file_url"].(map[string]interface{}); ok {
				texts = append(texts, stringField(file, "name")+": "+stringField(file, "url"))
			}
		}
	}
	return strings.Join(texts, "\n")
}

func canonicalAgentGeminiAssistantParts(message map[string]interface{}, parts interface{}, callNames map[string]string) interface{} {
	converted := InterfaceSlice(parts)
	if message["content"] == nil || message["content"] == "" {
		converted = nil
	}
	for _, call := range CanonicalAgentToolCalls(message["tool_calls"]) {
		function, _ := call["function"].(map[string]interface{})
		id, name := stringField(call, "id"), stringField(function, "name")
		callNames[id] = name
		part := map[string]interface{}{"functionCall": map[string]interface{}{"id": id, "name": name, "args": canonicalAgentJSONObject(function["arguments"])}}
		if signature := stringField(call, "thoughtSignature"); signature != "" {
			part["thoughtSignature"] = signature
		}
		converted = append(converted, part)
	}
	return converted
}
