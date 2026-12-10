package application

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider/text"
	taskmod "yingce/backend/internal/task"
	workflowtools "yingce/backend/internal/tools/workflow"
)

func decodeObject(raw json.RawMessage) (map[string]any, error) {
	var value map[string]any
	if len(raw) == 0 {
		return map[string]any{}, nil
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&value); err != nil {
		return nil, err
	}
	var trailing json.RawMessage
	if err := d.Decode(&trailing); err != io.EOF {
		if err == nil {
			return nil, errors.New("JSON contains trailing data")
		}
		return nil, err
	}
	return value, nil
}
func normalizeInput(raw json.RawMessage) (map[string]any, error) {
	value, err := decodeObject(raw)
	if err != nil {
		return nil, err
	}
	value, err = taskmod.NormalizeInput(value)
	var invalid *taskmod.InvalidInputError
	if errors.As(err, &invalid) {
		return nil, kernel.BadAuthRequest(invalid.Message)
	}
	return value, err
}
func replaceInput(input map[string]any, raw json.RawMessage) error {
	next, err := decodeObject(raw)
	if err != nil {
		return err
	}
	clear(input)
	for k, v := range next {
		input[k] = v
	}
	return nil
}

// Preserve the original task input conversion, including numeric IDs/options
// and whitespace normalization. Missing values must never become "<nil>".
func stringValue(v any) string {
	text := strings.TrimSpace(fmt.Sprint(v))
	if text == "<nil>" {
		return ""
	}
	return text
}
func customChannel(input map[string]any) bool {
	if workflowInterface(input) {
		return false
	}
	config, _ := input["config"].(map[string]any)
	if strings.TrimSpace(stringValue(config["channelId"])) != "" || generation.SystemChannelIDFromBaseURL(stringValue(config["baseUrl"])) != "" {
		return false
	}
	return strings.TrimSpace(stringValue(config["baseUrl"])) != "" && strings.TrimSpace(stringValue(config["apiKey"])) != ""
}
func systemChannel(input map[string]any) bool {
	config, _ := input["config"].(map[string]any)
	return strings.TrimSpace(stringValue(config["channelId"])) != ""
}
func inputProtocol(input map[string]any) string {
	config, _ := input["config"].(map[string]any)
	return strings.TrimSpace(stringValue(config["interfaceType"]))
}
func workflowInterface(input map[string]any) bool {
	return !systemChannel(input) && workflowProtocol(inputProtocol(input))
}
func workflowProtocol(id string) bool { return workflowtools.IsRunningHubInterface(id) }
func executableVideo(input map[string]any) bool {
	config, ok := input["config"].(map[string]any)
	if stringValue(input["mode"]) != "video" || !ok {
		return false
	}
	if workflowProtocol(inputProtocol(input)) {
		if stringValue(config["workflowId"]) == "" && stringValue(config["webappId"]) == "" && stringValue(config["model"]) == "" {
			return false
		}
		return stringValue(config["baseUrl"]) != "" && stringValue(config["apiKey"]) != ""
	}
	return stringValue(config["model"]) != "" && (stringValue(config["channelId"]) != "" || (stringValue(config["baseUrl"]) != "" && stringValue(config["apiKey"]) != ""))
}

func CanRunProviderTask(t model.Task) bool {
	if !strings.HasPrefix(t.Type, "video_") && t.Type != "canvas_video" {
		return false
	}
	input, err := decodeObject(json.RawMessage(t.InputJSON))
	return err == nil && executableVideo(input)
}
func replayRequest(input map[string]any) bool { return text.IsReplayRequest(input) }
func ruleError(err error) error {
	var life *taskmod.LifecycleError
	if errors.As(err, &life) {
		return &kernel.AppError{Status: life.Status, Code: life.Code, Reason: kernel.ErrorReason(life.Reason), Message: life.Message, Retryable: life.Retryable, Cause: err}
	}
	var invalid *taskmod.InvalidInputError
	if errors.As(err, &invalid) {
		return kernel.WrapAppError(400, invalid.Message, err)
	}
	return err
}

func (r *Runtime) SubmissionKey(intent TaskIntent) (string, error) {
	v, e := decodeObject(intent.Input)
	if e != nil {
		return "", e
	}
	return taskmod.SubmissionKey(intent.IdempotencyKey, intent.ClientOperationID, v)
}
func (r *Runtime) SubmissionFingerprint(intent TaskIntent) (string, error) {
	input, err := normalizeInput(intent.Input)
	if err != nil {
		return "", err
	}
	return taskmod.Fingerprint(taskmod.FingerprintInput{ProjectID: intent.ProjectID, Type: intent.Type, Operation: intent.Operation, Prompt: intent.Prompt, Provider: intent.Provider, Model: intent.Model, LogicalModelID: intent.LogicalModelID, RouteKind: intent.RouteKind, Input: input})
}

func NormalizeTaskInputRaw(raw json.RawMessage) (json.RawMessage, error) {
	input, err := normalizeInput(raw)
	if err != nil {
		return nil, err
	}
	return json.Marshal(input)
}

func ResolveExplicitTaskRouteKind(intent TaskIntent) (string, error) {
	input, err := decodeObject(intent.Input)
	if err != nil {
		return "", err
	}
	return resolveExplicitTaskRouteKind(intent, input)
}

func UsesCustomChannel(raw json.RawMessage) (bool, error) {
	input, err := decodeObject(raw)
	return err == nil && customChannel(input), err
}
