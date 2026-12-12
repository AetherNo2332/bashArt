package pi

import (
	"encoding/json"
	"yingce/backend/internal/kernel"
)

type NativeModelSelection struct {
	ChannelID       string
	ChannelModelKey string
	Model           string
}

// PlanNativeCall owns the single-active-call rule, fingerprint registration and
// tool-free non-streaming summary envelope. The caller enqueues this exact input
// using its existing task transaction and fills Calls[CallID].TaskID there.
func PlanNativeCall(native *NativeCompaction, input NativeModelRequest, fingerprint string, selection NativeModelSelection, read func(string) (NativeTask, error)) (json.RawMessage, error) {
	if err := CheckNativeCallsIdle(native, read); err != nil {
		return nil, err
	}
	type message struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	type canonical struct {
		SystemPrompt string            `json:"systemPrompt"`
		Messages     []message         `json:"messages"`
		Tools        []json.RawMessage `json:"tools"`
		ToolChoice   string            `json:"toolChoice"`
	}
	var envelope struct {
		Mode          string `json:"mode"`
		Prompt        string `json:"prompt"`
		AgentRequests struct {
			Canonical canonical `json:"canonical"`
		} `json:"agentRequests"`
		Config struct {
			ChannelID       string `json:"channelId"`
			ChannelModelKey string `json:"channelModelKey"`
			Model           string `json:"model"`
			SystemPrompt    string `json:"systemPrompt"`
		} `json:"config"`
		TextOptions struct {
			Stream          bool `json:"stream"`
			Thinking        bool `json:"thinking"`
			MaxOutputTokens int  `json:"maxOutputTokens"`
		} `json:"textOptions"`
	}
	envelope.Mode, envelope.Prompt = "text", input.Prompt
	envelope.AgentRequests.Canonical = canonical{SystemPrompt: input.SystemPrompt, Messages: []message{{Role: "user", Content: input.Prompt}}, Tools: []json.RawMessage{}, ToolChoice: "auto"}
	envelope.Config.ChannelID, envelope.Config.ChannelModelKey = selection.ChannelID, selection.ChannelModelKey
	envelope.Config.Model, envelope.Config.SystemPrompt = kernel.FirstNonEmpty(selection.ChannelModelKey, selection.Model), input.SystemPrompt
	envelope.TextOptions.MaxOutputTokens = input.MaxTokens
	raw, err := json.Marshal(envelope)
	if err != nil {
		return nil, err
	}
	if native.Calls == nil {
		native.Calls = make(map[string]NativeCall)
	}
	native.ActiveCall = input.CallID
	native.Calls[input.CallID] = NativeCall{Fingerprint: fingerprint}
	return raw, nil
}
