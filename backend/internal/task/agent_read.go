package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	providertext "yingce/backend/internal/provider/text"
)

type AgentReadScope struct {
	Type, ID string
	Isolated bool
}
type AgentReadPort interface {
	ReadAgentTask(userID, taskID string) (*model.Task, error)
	ReadAgentDiagnostic(*model.Task) (json.RawMessage, error)
	AgentTaskCanvas(taskID string) (ownerID, canvasID string, err error)
}

// ReadAgentDiagnostic limits task facts to the current business scope. The
// caller resolves legacy run scope through its checkpoint codec.
func ReadAgentDiagnostic(port AgentReadPort, userID, arguments string, scope AgentReadScope, runScope func(string) (string, string, error)) (json.RawMessage, error) {
	if agentReadPortMissing(port) {
		return nil, errors.New("task: agent read port is unavailable")
	}
	var args struct {
		TaskID string `json:"taskId"`
	}
	if err := decodeTaskReadObject(arguments, &args); err != nil {
		return nil, err
	}
	value, err := port.ReadAgentTask(userID, args.TaskID)
	if err != nil {
		return nil, err
	}
	if value == nil {
		return nil, errors.New("task: agent task is unavailable")
	}
	allowed := value.ProjectID == scope.ID
	if allowed && scope.Isolated {
		if value.AgentRunID != "" {
			if runScope == nil {
				allowed = false
			} else {
				kind, id, e := runScope(value.AgentRunID)
				allowed = e == nil && kind == scope.Type && id == scope.ID
			}
		} else if scope.Type != "canvas" {
			allowed = false
		} else {
			owner, canvas, e := port.AgentTaskCanvas(value.ID)
			allowed = e == nil && owner == userID && canvas == scope.ID
		}
	}
	if !allowed {
		return nil, kernel.BadAuthRequest("不能读取其他业务对象的任务")
	}
	raw, err := port.ReadAgentDiagnostic(value)
	if err != nil {
		return nil, err
	}
	var result map[string]any
	if err = json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	if result == nil {
		return nil, errors.New("task: agent diagnostic is unavailable")
	}
	result["status"] = value.Status
	result["text"] = kernel.TruncateRunes(providertext.TaskResultText(value.ResultJSON), 4000)
	return json.Marshal(result)
}

// Keep the task boundary independent of Agent's tool registry while retaining
// its strict single-object contract, including unknown fields and trailing JSON.
func decodeTaskReadObject(raw string, target any) error {
	data := bytes.TrimSpace([]byte(raw))
	if len(data) == 0 || data[0] != '{' {
		return errors.New("参数必须是单个 JSON 对象")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("参数必须是单个 JSON 对象")
		}
		return err
	}
	return nil
}

func agentReadPortMissing(port AgentReadPort) bool {
	if port == nil {
		return true
	}
	value := reflect.ValueOf(port)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	}
	return false
}
