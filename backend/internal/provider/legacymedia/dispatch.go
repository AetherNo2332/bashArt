package legacymedia

import (
	"context"
	"errors"
	"fmt"

	"yingce/backend/internal/generation"
)

// Dispatch implements the generation legacy-mode port. Protocol selection and
// provider-specific execution stay in this package; product eligibility and the
// four mode runners are caller-injected callbacks.
type Dispatch struct {
	ShouldUseLegacy func(generation.Input) bool
	RunImage        func(context.Context, generation.Input) (map[string]interface{}, error)
	RunText         func(context.Context, string, generation.Input, string) (map[string]interface{}, error)
	RunVideo        func(context.Context, generation.Input) (map[string]interface{}, error)
	RunAudio        func(context.Context, generation.Input) (map[string]interface{}, error)
}

func (d Dispatch) ShouldUseLegacyMode(_ context.Context, input generation.Input) bool {
	if d.ShouldUseLegacy == nil {
		return false
	}
	return d.ShouldUseLegacy(input)
}

func (d Dispatch) RunLegacyMode(ctx context.Context, userID string, input generation.Input, promptTemplateOperation string) (map[string]interface{}, error) {
	switch input.Mode {
	case "image":
		if d.RunImage == nil {
			return nil, generation.ErrExecutionUnavailable
		}
		return d.RunImage(ctx, input)
	case "text":
		if d.RunText == nil {
			return nil, generation.ErrExecutionUnavailable
		}
		return d.RunText(ctx, userID, input, promptTemplateOperation)
	case "video":
		if d.RunVideo == nil {
			return nil, generation.ErrExecutionUnavailable
		}
		return d.RunVideo(ctx, input)
	case "audio":
		if d.RunAudio == nil {
			return nil, generation.ErrExecutionUnavailable
		}
		return d.RunAudio(ctx, input)
	default:
		return nil, fmt.Errorf("不支持的生成模式：%s", input.Mode)
	}
}

// SelectLegacy returns the legacy-mode selector. Product planning eligibility
// stays a caller callback; protocol and mode facts are owned here.
func SelectLegacy(batchable func(generation.Input) bool) func(generation.Input) bool {
	return func(input generation.Input) bool {
		if input.Mode == "image" && input.Config.InterfaceType == "openai-image" {
			return true
		}
		if input.Mode == "text" {
			if input.AgentRequests != nil {
				return true
			}
			if batchable != nil && batchable(input) {
				return true
			}
		}
		return false
	}
}

// ValidateAudioBinding keeps the character voice binding check independent of
// the bootstrap host. Resolved character versions require the matching voice key
// before a legacy audio request is submitted.
func ValidateAudioBinding(input generation.Input) error {
	if resolved, ok := input.Metadata["resolvedCharacterVersions"].([]interface{}); ok && len(resolved) > 0 {
		voiceKey := generation.MetadataString(input.Metadata, "resolvedCharacterVoiceKey")
		if voiceKey == "" || input.Config.AudioVoice != voiceKey {
			return errors.New("角色配音缺少已解析的声音绑定")
		}
	}
	return nil
}

var _ generation.LegacyDispatcher = Dispatch{}
