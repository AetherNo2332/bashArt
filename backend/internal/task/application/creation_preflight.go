package application

import (
	"context"
	"encoding/json"
	"errors"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
)

// This adapter is private: legacy Creator's maps never enter the exported port.
type creationHost struct {
	runtime   *Runtime
	intent    TaskIntent
	authority SubmissionAuthority
}

func (h creationHost) RequireFeatures(u, p, t, o, w string, input map[string]any) error {
	raw, e := json.Marshal(input)
	if e != nil {
		return e
	}
	return h.runtime.effects.RequireFeatures(u, p, t, o, w, raw)
}
func (h creationHost) PrepareEcommerceWorkbench(u string, input map[string]any, prompt string) (string, error) {
	raw, e := json.Marshal(input)
	if e != nil {
		return "", e
	}
	prompt, raw, e = h.runtime.effects.PrepareWorkbench(u, raw, prompt)
	if e != nil {
		return "", e
	}
	normalized, e := normalizeInput(raw)
	if e != nil {
		return "", e
	}
	clear(input)
	for k, v := range normalized {
		input[k] = v
	}
	return prompt, nil
}
func (h creationHost) PrepareEcommerceModel(input map[string]any) error {
	raw, e := json.Marshal(input)
	if e != nil {
		return e
	}
	raw, e = h.runtime.effects.PrepareEcommerce(h.intent, raw)
	if e != nil {
		return e
	}
	return replaceInput(input, raw)
}
func (h creationHost) PrepareVideoProcessing(u string, input map[string]any) (*taskmod.VideoProcessing, error) {
	raw, e := json.Marshal(input)
	if e != nil {
		return nil, e
	}
	prompt, raw, handled, e := h.runtime.effects.PrepareVideo(u, raw)
	if e != nil {
		return nil, e
	}
	if e := replaceInput(input, raw); e != nil {
		return nil, e
	}
	if !handled {
		return nil, nil
	}
	return &taskmod.VideoProcessing{Prompt: prompt}, nil
}
func (h creationHost) ValidatePromptMentions(u, t, prompt string, input map[string]any) error {
	return taskmod.ValidatePromptMentions(h, u, t, prompt, input)
}
func (h creationHost) ResolveToolMentionTokens(u, mode, prompt string) error {
	return h.runtime.effects.ResolveMentions(u, mode, prompt)
}
func (h creationHost) PrepareModelRoute(u, t string, input map[string]any) (*taskmod.Routing, map[string]any, error) {
	return h.runtime.prepareRoute(u, h.intent, h.authority, t, input)
}
func (h creationHost) IsTextReplay(input map[string]any) bool { return replayRequest(input) }
func (h creationHost) ValidateVideoConfig(input map[string]any) error {
	if executableVideo(input) {
		return nil
	}
	if stringValue(input["mode"]) != "video" {
		return errors.New("视频任务必须使用 video 模式")
	}
	return errors.New("视频任务缺少可执行的模型配置")
}
func (h creationHost) RequireCustomChannels(input map[string]any) error {
	if !customChannel(input) {
		return nil
	}
	return h.runtime.effects.RequireCustomChannels()
}
func (h creationHost) ValidateCapability(input map[string]any) error {
	raw, e := json.Marshal(input)
	if e != nil {
		return e
	}
	next, validationErr := h.runtime.models.ValidateTaskCapabilityRaw(raw)
	if len(next) > 0 {
		if e := replaceInput(input, next); e != nil {
			return e
		}
	}
	return validationErr
}
func (h creationHost) ActiveTaskLimit() (int, error) {
	p, e := h.runtime.effects.Policy(context.Background())
	return p.ActiveTaskLimit, e
}
func (h creationHost) ActiveTaskCount(u string) (int64, error) {
	return h.runtime.store.ActiveTaskCountForUser(u)
}
func (h creationHost) RequireStorageCapacity(u, t string) error {
	p, e := h.runtime.effects.Policy(context.Background())
	if e != nil {
		return e
	}
	return h.runtime.requireStorage(u, t, p, h.authority.CallerHoldsStorageMu)
}
func (h creationHost) EnsureProjectActive(u, p string) error {
	return h.runtime.effects.EnsureProject(u, p)
}

type replayCreationHost struct {
	runtime   *Runtime
	authority SubmissionAuthority
}

func (h replayCreationHost) NewTaskID() string                   { return h.runtime.effects.NewID() }
func (h replayCreationHost) HasCreationPrepare() bool            { return h.authority.Preparation != nil }
func (h replayCreationHost) CompleteCreationPrepare(*model.Task) { h.authority.Preparation.Order = nil }
func (h replayCreationHost) ProtectSecrets(input map[string]any) error {
	raw, e := json.Marshal(input)
	if e != nil {
		return e
	}
	raw, e = h.runtime.effects.ProtectSecrets(raw)
	if e != nil {
		return e
	}
	return replaceInput(input, raw)
}
func (h replayCreationHost) CreateWithinQuota(t *model.Task) error {
	p, e := h.runtime.effects.Policy(context.Background())
	if e != nil {
		return e
	}
	return h.runtime.createWithinQuota(t, nil, p, nil, nil, false)
}
func (h replayCreationHost) Log(u, t, l, m, p string) error {
	return h.runtime.effects.Log(u, t, l, m, p)
}
func (r *Runtime) createReplayTask(u string, req TaskIntent, a SubmissionAuthority, input map[string]any) (*model.Task, error) {
	value, err := taskmod.CreateTextReplay(replayCreationHost{r, a}, taskmod.TextReplayRequest{UserID: u, TraceID: req.TraceID, RequestID: req.RequestID, ProjectID: req.ProjectID, Type: req.Type, Prompt: req.Prompt, Operation: req.Operation, Provider: req.Provider, Model: req.Model, ClientOperationID: req.ClientOperationID, Input: input})
	if err != nil {
		return nil, err
	}
	return publicTask(*value), nil
}
