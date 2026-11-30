package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

// agentContextHTTPServer 在浏览器验收模式使用固定端口，避免 Qwen 连接已停止的旧 origin。
func agentContextHTTPServer(router *gin.Engine, fixed bool) *httptest.Server {
	if !fixed {
		return httptest.NewServer(router)
	}
	port := os.Getenv("AGENT_SDK_SERVE_PORT")
	if port == "" {
		port = "18080"
	}
	listener, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		panic(err)
	}
	server := &httptest.Server{Listener: listener, Config: &http.Server{Handler: router}}
	server.Start()
	return server
}

type agentContextCapture struct {
	Path string
	Body []byte
}

var (
	agentContextCaptureMu sync.Mutex
	agentContextCaptures  []agentContextCapture
)

func agentContextCaptureEnabled() bool { return os.Getenv("AGENT_CONTEXT_CAPTURE") == "1" }
func agentContextServeEnabled() bool   { return os.Getenv("AGENT_SDK_SERVE") == "1" }

func agentContextRecordRequest(path string, raw []byte) {
	if !agentContextCaptureEnabled() {
		return
	}
	agentContextCaptureMu.Lock()
	defer agentContextCaptureMu.Unlock()
	agentContextCaptures = append(agentContextCaptures, agentContextCapture{Path: path, Body: append([]byte(nil), raw...)})
}

func seedAgentContextResponsesChannel(t *testing.T, db *gorm.DB, upstreamURL string) {
	t.Helper()
	profile := service.DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceOpenAIResponse), "text-responses-e2e")
	profile.Text.References.MaxImages = 1
	capabilityJSON, _ := json.Marshal(profile)
	tier := model.ChannelModelPriceTier{ID: "sdk-tier-responses", ChannelModelID: "sdk-cm-responses", SelectorKey: "{}", SelectorJSON: "{}", BillingMode: "token", InputTokenPriceMicrocredits: 1000, OutputTokenPriceMicrocredits: 1000, PriceConfigured: true, Enabled: true}
	for _, row := range []any{
		&model.ModelChannel{ID: "sdk-responses", Scope: model.ChannelScopeSystem, Enabled: true, Name: "SDK responses", BaseURL: upstreamURL + "/v1", APIKey: "sdk-upstream-key", APIFormat: "openai"},
		&model.ChannelModel{ID: "sdk-cm-responses", ChannelID: "sdk-responses", ModelKey: "text-responses-e2e", ProviderModelKey: "text-responses-e2e", Capability: "text", Protocol: model.ChannelInterfaceOpenAIResponse, CapabilityConfigJSON: string(capabilityJSON), BillingMode: "token", UnitPriceMicrocredits: 10_000, PriceConfigured: true, Enabled: true},
		&tier,
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func agentSDKResponsesReply(w http.ResponseWriter, raw []byte) {
	text := string(raw)
	w.Header().Set("Content-Type", "text/event-stream")
	writeEvent := func(name string, payload map[string]any) {
		body, _ := json.Marshal(payload)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, body)
	}
	tool := !strings.Contains(text, `"function_call_output"`) && !strings.Contains(text, `"output_text":"CAPTURE_CHAT_DONE"`)
	output := []any{}
	if tool {
		item := map[string]any{"type": "function_call", "id": "fc-capture", "call_id": "call-capture-responses", "name": "canvas_read_content", "arguments": `{"nodeId":"cat"}`}
		output = append(output, item)
		writeEvent("response.output_item.added", map[string]any{"type": "response.output_item.added", "output_index": 0, "item": item})
		writeEvent("response.function_call_arguments.done", map[string]any{"type": "response.function_call_arguments.done", "output_index": 0, "arguments": `{"nodeId":"cat"}`})
	} else {
		output = append(output, map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": "CAPTURE_RESPONSES_DONE"}}})
		writeEvent("response.output_text.delta", map[string]any{"type": "response.output_text.delta", "delta": "CAPTURE_RESPONSES_DONE"})
	}
	writeEvent("response.completed", map[string]any{"type": "response.completed", "response": map[string]any{"id": "resp-capture", "status": "completed", "output": output, "usage": map[string]any{"input_tokens": 30, "output_tokens": 10}}})
}

func agentContextCreateRun(t *testing.T, server *httptest.Server, channelID, modelKey, prompt string) string {
	t.Helper()
	payload := map[string]any{
		"scope": map[string]string{"type": "canvas", "id": "sdk-canvas"}, "canvasId": "sdk-canvas",
		"channelId": channelID, "channelModelKey": modelKey, "permissionMode": "read_only",
		"contextScope": []string{"canvas"}, "prompt": prompt, "idempotencyKey": "capture-" + prompt,
		"budget": map[string]any{"maxCredits": 20, "maxSteps": 12},
	}
	body, _ := json.Marshal(payload)
	request, _ := http.NewRequest(http.MethodPost, server.URL+"/api/agent/runs", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Cookie", service.SessionCookieName+"=sdk-session.sdk-token")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(response.Body)
	var envelope struct {
		Code int `json:"code"`
		Data struct {
			Run struct {
				ID string `json:"id"`
			} `json:"run"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil || envelope.Data.Run.ID == "" {
		t.Fatalf("create run failed: %s", raw)
	}
	return envelope.Data.Run.ID
}

func agentContextWaitRun(t *testing.T, db *gorm.DB, id string) {
	t.Helper()
	deadline := time.Now().Add(150 * time.Second)
	last := "unknown"
	for time.Now().Before(deadline) {
		var run model.CloudAgentExecution
		if err := db.Select("id", "status", "failure_message", "runtime_phase", "wait_kind").Where("id = ?", id).First(&run).Error; err == nil {
			last = run.Status + " " + run.WaitKind + " " + run.FailureMessage
			if run.Status == "completed" {
				return
			}
			if run.Status == "failed" || run.Status == "cancelled" || run.Status == "rejected" {
				t.Fatalf("capture run %s ended %s: %s", id, run.Status, run.FailureMessage)
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	var tasks []model.Task
	db.Select("id", "status", "stage", "error").Where("agent_run_id = ?", id).Find(&tasks)
	t.Fatalf("capture run %s did not finish (last=%s tasks=%+v)", id, last, tasks)
}

func agentContextWaitCaptures(t *testing.T, wantChat, wantResponses int) {
	t.Helper()
	deadline := time.Now().Add(120 * time.Second)
	paths := ""
	for time.Now().Before(deadline) {
		agentContextCaptureMu.Lock()
		chat, responses := 0, 0
		var seen []string
		for _, capture := range agentContextCaptures {
			seen = append(seen, capture.Path)
			if strings.HasSuffix(capture.Path, "/chat/completions") {
				chat++
			}
			if strings.HasSuffix(capture.Path, "/responses") {
				responses++
			}
		}
		agentContextCaptureMu.Unlock()
		paths = strings.Join(seen, ",")
		if chat >= wantChat && responses >= wantResponses {
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("provider captures did not arrive: want chat=%d responses=%d got %s", wantChat, wantResponses, paths)
}

func agentContextBodyFor(raw []byte, marker string) map[string]any {
	var body map[string]any
	if json.Unmarshal(raw, &body) != nil {
		return nil
	}
	if strings.Contains(string(raw), marker) {
		return body
	}
	return nil
}

func agentContextTexts(body map[string]any, key string) []string {
	items, _ := body[key].([]any)
	texts := make([]string, 0, len(items))
	for _, item := range items {
		message, _ := item.(map[string]any)
		texts = append(texts, agentContextContent(message["content"]))
	}
	return texts
}

func agentContextContent(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case []any:
		var builder strings.Builder
		for _, part := range typed {
			block, _ := part.(map[string]any)
			if text, ok := block["text"].(string); ok {
				builder.WriteString(text)
			}
		}
		return builder.String()
	default:
		return ""
	}
}

func agentContextCount(texts []string, marker string) int {
	count := 0
	for _, text := range texts {
		if strings.Contains(text, marker) {
			count++
		}
	}
	return count
}

func agentContextWriteEvidence(t *testing.T, bodies map[string][]byte, summary string) string {
	t.Helper()
	dir := filepath.Join("..", "..", "..", ".local", "agent-context-evidence")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range bodies {
		if err := os.WriteFile(filepath.Join(dir, name), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "summary.txt"), []byte(summary+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	absolute, _ := filepath.Abs(dir)
	return absolute
}

func agentContextCaptureAcceptance(t *testing.T, db *gorm.DB, server *httptest.Server) {
	t.Helper()
	chatOff := agentContextCreateRun(t, server, "sdk-text", "text-e2e", "CAPTURE_CHAT_OFF")
	agentContextWaitRun(t, db, chatOff)
	responsesRun := agentContextCreateRun(t, server, "sdk-responses", "text-responses-e2e", "CAPTURE_RESPONSES_OFF")
	agentContextWaitRun(t, db, responsesRun)
	t.Setenv("CANVAS_AGENT_PROFILE_PROMPTS", "1")
	chatOn := agentContextCreateRun(t, server, "sdk-text", "text-e2e", "CAPTURE_CHAT_PROFILE")
	agentContextWaitRun(t, db, chatOn)
	agentContextWaitCaptures(t, 4, 2)

	agentContextCaptureMu.Lock()
	captures := append([]agentContextCapture(nil), agentContextCaptures...)
	agentContextCaptureMu.Unlock()
	chatBodies := map[string]map[string]any{}
	chatRaw := map[string][]byte{}
	responsesBodies := []map[string]any{}
	responsesRaw := [][]byte{}
	for _, capture := range captures {
		if strings.HasSuffix(capture.Path, "/chat/completions") {
			for _, marker := range []string{"CAPTURE_CHAT_OFF", "CAPTURE_CHAT_PROFILE"} {
				if body := agentContextBodyFor(capture.Body, marker); body != nil {
					chatBodies[marker] = body
					chatRaw[marker] = capture.Body
					break
				}
			}
			if body := agentContextBodyFor(capture.Body, `"role":"tool"`); body != nil {
				chatBodies["tool"] = body
				chatRaw["tool"] = capture.Body
			}
		}
		if strings.HasSuffix(capture.Path, "/responses") {
			responsesBodies = append(responsesBodies, func() map[string]any { var b map[string]any; _ = json.Unmarshal(capture.Body, &b); return b }())
			responsesRaw = append(responsesRaw, capture.Body)
		}
	}
	if len(chatBodies) < 3 || len(responsesBodies) < 2 {
		t.Fatalf("capture set incomplete: chat=%v responses=%d", keysOf(chatBodies), len(responsesBodies))
	}
	chatSystem := agentContextContent(chatBodies["CAPTURE_CHAT_OFF"]["messages"].([]any)[0].(map[string]any)["content"])
	profileSystem := agentContextContent(chatBodies["CAPTURE_CHAT_PROFILE"]["messages"].([]any)[0].(map[string]any)["content"])
	if strings.Contains(chatSystem, "（片段）") || !strings.Contains(profileSystem, "（片段）") {
		t.Fatalf("CANVAS_AGENT_PROFILE_PROMPTS did not switch policy branch")
	}
	for name, system := range map[string]string{"off": chatSystem, "on": profileSystem} {
		if strings.Contains(system, "ja-JP") || strings.Contains(system, "CAPTURE_CANVAS_RULE_MARKER") {
			t.Fatalf("%s system preamble contains user instructions", name)
		}
		if strings.Count(system, "<skills>") != 1 || strings.Count(system, "<available_skills>") != 1 {
			t.Fatalf("%s system lacks exactly one native skills section", name)
		}
	}
	chatMessages := chatBodies["CAPTURE_CHAT_OFF"]["messages"].([]any)
	var userTexts []string
	for _, item := range chatMessages {
		message, _ := item.(map[string]any)
		if message["role"] == "user" {
			userTexts = append(userTexts, agentContextContent(message["content"]))
		}
	}
	if agentContextCount(userTexts, "以下 JSON 是用户指令") != 1 || agentContextCount(userTexts, "以下是本轮执行快照") != 1 {
		t.Fatalf("chat layers are not unique: %v", userTexts)
	}
	if agentContextCount(userTexts, "ja-JP") != 1 || agentContextCount(userTexts, "CAPTURE_CANVAS_RULE_MARKER") != 1 {
		t.Fatalf("chat user instructions missing preferences or canvas rules")
	}
	if strings.Contains(string(chatRaw["CAPTURE_CHAT_OFF"]), "agentContextSource") {
		t.Fatal("internal context source leaked into provider payload")
	}
	if len(chatBodies["CAPTURE_CHAT_OFF"]["tools"].([]any)) == 0 {
		t.Fatal("chat payload has no tools")
	}
	var callID string
	for _, item := range chatBodies["tool"]["messages"].([]any) {
		message, _ := item.(map[string]any)
		if calls, ok := message["tool_calls"].([]any); ok && len(calls) > 0 {
			call, _ := calls[0].(map[string]any)
			callID, _ = call["id"].(string)
		}
		if callID != "" && message["role"] == "tool" && message["tool_call_id"] == callID {
			break
		}
	}
	if callID == "" {
		t.Fatal("chat tool call and result are not paired")
	}
	for _, body := range responsesBodies {
		input := body["input"].([]any)
		systemText := ""
		for _, item := range input {
			message, _ := item.(map[string]any)
			role, _ := message["role"].(string)
			if role == "system" || role == "developer" {
				systemText += agentContextContent(message["content"])
			}
		}
		if strings.Contains(systemText, "ja-JP") || strings.Contains(systemText, "CAPTURE_CANVAS_RULE_MARKER") {
			t.Fatal("responses system input contains user instructions")
		}
		if strings.Count(systemText, "<skills>") != 1 || strings.Count(systemText, "<available_skills>") != 1 {
			t.Fatalf("responses system input lacks exactly one native skills section (skills=%d available=%d snippet=%.240s)", strings.Count(systemText, "<skills>"), strings.Count(systemText, "<available_skills>"), systemText)
		}
	}
	input := responsesBodies[0]["input"].([]any)
	var inputTexts []string
	for _, item := range input {
		message, _ := item.(map[string]any)
		role, _ := message["role"].(string)
		if role == "user" {
			inputTexts = append(inputTexts, agentContextContent(message["content"]))
		}
	}
	if agentContextCount(inputTexts, "以下 JSON 是用户指令") != 1 || agentContextCount(inputTexts, "以下是本轮执行快照") != 1 {
		t.Fatal("responses input layers are not unique")
	}
	if !strings.Contains(string(responsesRaw[1]), "function_call_output") {
		t.Fatal("responses tool result is missing")
	}
	summary := fmt.Sprintf("chat requests=%d responses=%d profile branch on=%v", len(chatRaw), len(responsesRaw), strings.Contains(profileSystem, "（片段）"))
	dir := agentContextWriteEvidence(t, map[string][]byte{"chat-off.json": chatRaw["CAPTURE_CHAT_OFF"], "chat-tool.json": chatRaw["tool"], "chat-profile.json": chatRaw["CAPTURE_CHAT_PROFILE"], "responses-first.json": responsesRaw[0], "responses-second.json": responsesRaw[1]}, summary)
	t.Logf("agent context provider evidence: %s", dir)
}

func keysOf[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	return keys
}

func agentContextServeRoutes(router *gin.Engine) {
	webDist := filepath.Join("..", "..", "..", "web", "dist")
	router.Static("/assets", filepath.Join(webDist, "assets"))
	router.GET("/__test_login", func(c *gin.Context) {
		c.SetCookie(service.SessionCookieName, "sdk-session.sdk-token", 3600, "/", "", false, true)
		c.Redirect(http.StatusFound, "/canvas/sdk-canvas")
	})
	router.NoRoute(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api/") {
			c.Status(http.StatusNotFound)
			return
		}
		c.File(filepath.Join(webDist, "index.html"))
	})
}

func agentContextServeWait(t *testing.T, server *httptest.Server) {
	t.Helper()
	dir := filepath.Join("..", "..", "..", ".local", "agent-context-browser")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	info := fmt.Sprintf(`{"url":%q,"loginUrl":%q,"cookieName":%q,"canvasId":"sdk-canvas","prompt":"CAPTURE_BROWSER_RUN","doneFile":%q}`,
		server.URL, server.URL+"/__test_login", service.SessionCookieName, filepath.Join(dir, "done"))
	if err := os.WriteFile(filepath.Join(dir, "harness.json"), []byte(info), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("browser harness ready: %s", server.URL)
	deadline := time.Now().Add(25 * time.Minute)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(filepath.Join(dir, "done")); err == nil {
			return
		}
		time.Sleep(2 * time.Second)
	}
	t.Fatal("browser harness timed out waiting for done file")
}
