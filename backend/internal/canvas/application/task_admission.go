package application

import (
	"encoding/json"
	"strings"
	cp "yingce/backend/internal/creationplatform"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/provider/text"
	taskmod "yingce/backend/internal/task"
)

type TaskIntent struct {
	Mode           string
	Type           string
	Operation      string
	Prompt         string
	LogicalModelID string
	Input          json.RawMessage
}

func PrepareTaskInput(enabled bool, p identity.Principal, req TaskIntent) (cpapp.TaskRequest, error) {
	if !enabled || !p.HasScope("generation.submit") || p.Role == "viewer" {
		return cpapp.TaskRequest{}, kernel.Forbidden("没有生成权限")
	}
	if req.Mode == "previs" {
		return cpapp.TaskRequest{}, kernel.BadAuthRequest("服务端预演渲染已下线，请在导演台中预览")
	}
	var input map[string]any
	if err := json.Unmarshal(req.Input, &input); err != nil {
		return cpapp.TaskRequest{}, err
	}
	input, err := taskmod.NormalizeInput(input)
	if err != nil {
		return cpapp.TaskRequest{}, err
	}
	if unsafeTaskInput(input) || text.IsReplayRequest(input) {
		return cpapp.TaskRequest{}, kernel.BadAuthRequest("任务只能使用主机已配置的执行渠道")
	}
	config, _ := input["config"].(map[string]any)
	if req.LogicalModelID == "" && (config == nil || trimValue(config["channelId"]) == "" || trimValue(config["model"]) == "") {
		return cpapp.TaskRequest{}, kernel.InvalidModelSelection("请先选择主机配置的模型")
	}
	input["mode"], input["prompt"] = req.Mode, req.Prompt
	typ := cp.TaskType(cp.Capability(req.Mode))
	if typ == "" {
		return cpapp.TaskRequest{}, kernel.BadAuthRequest("不支持的任务类型")
	}
	if req.Type != "" && req.Type != typ {
		return cpapp.TaskRequest{}, kernel.BadAuthRequest("任务类型与生成模式不符")
	}
	if strings.HasPrefix(req.Operation, "cloud_agent") {
		return cpapp.TaskRequest{}, kernel.BadAuthRequest("不支持内置 Agent 任务")
	}
	raw, err := json.Marshal(input)
	return cpapp.TaskRequest{Type: typ, Operation: req.Operation, Prompt: req.Prompt, LogicalModelID: req.LogicalModelID, Input: raw}, err
}

func trimValue(v any) string { s, _ := v.(string); return strings.TrimSpace(s) }
func unsafeTaskInput(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		for key, child := range x {
			switch strings.ToLower(key) {
			case "apikey", "secretkey", "authorization", "password", "headers", "baseurl", "agentrequests", "cloudagent", "agentrunid", "generationid", "approvalid":
				return true
			}
			if unsafeTaskInput(child) {
				return true
			}
		}
	case []any:
		for _, child := range x {
			if unsafeTaskInput(child) {
				return true
			}
		}
	}
	return false
}
