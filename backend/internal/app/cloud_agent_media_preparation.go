package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
)

// Project the host's provider inputs into the prompt rule's typed reference facts.
func cloudAgentPromptReferences(refs map[string]any) agenttool.MediaPromptReferences {
	project := func(value any) []agenttool.MediaPromptReference {
		result := []agenttool.MediaPromptReference{}
		for _, ref := range creationMaps(value) {
			result = append(result, agenttool.MediaPromptReference{
				Name:                stringValue(ref["name"]),
				StorageKey:          stringValue(ref["storageKey"]),
				CanvasReferenceKind: stringValue(ref["canvasReferenceKind"]),
			})
		}
		return result
	}
	return agenttool.MediaPromptReferences{
		Images: project(refs["referenceImages"]),
		Videos: project(refs["referenceVideos"]),
		Audios: project(refs["referenceAudios"]),
	}
}

func (s *Service) prepareCloudAgentMedia(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall) (CreateTaskRequest, *cloudAgentMediaPlan, error) {
	var a cloudAgentMediaArgs
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &a); err != nil {
		return CreateTaskRequest{}, nil, cloudAgentJSONArgumentError(err)
	}
	a.ChannelModelID = ""
	a.Mode = strings.ToLower(strings.TrimSpace(a.Mode))
	var err error
	a, err = s.resolveCloudAgentStoryboardArgs(run, state, call.ID, call.Function.Arguments, a)
	if err != nil {
		return CreateTaskRequest{}, nil, err
	}
	restored, err := s.restoreCloudAgentPreparedSelection(run, state, call, &a)
	if err != nil {
		return CreateTaskRequest{}, nil, err
	}
	defaultedModel := false
	if !restored {
		defaultedModel, err = s.applyCloudAgentProjectDefaultModel(run, state, call.Function.Arguments, &a)
		if err != nil {
			return CreateTaskRequest{}, nil, err
		}
	}
	userID := ""
	if run != nil {
		userID = run.UserID
	}
	if err := s.validateCloudAgentModelSelection(userID, call.Function.Arguments, &a, defaultedModel || restored); err != nil {
		return CreateTaskRequest{}, nil, err
	}
	return s.prepareCloudAgentResolvedMedia(run, state, call, a)
}

func (s *Service) prepareCloudAgentResolvedMedia(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, a cloudAgentMediaArgs) (CreateTaskRequest, *cloudAgentMediaPlan, error) {
	if run == nil || state == nil {
		return CreateTaskRequest{}, nil, BadAuthRequest("媒体生成缺少运行状态")
	}
	if err := s.bindCloudAgentInternalSelection(run.UserID, &a); err != nil {
		return CreateTaskRequest{}, nil, err
	}
	a.Mode = strings.ToLower(strings.TrimSpace(a.Mode))
	if err := s.applyCloudAgentMediaDefaults(run.UserID, &a); err != nil {
		return CreateTaskRequest{}, nil, err
	}
	var err error
	a, err = s.cloudAgentMediaPreparationContext(run, state, call, a)
	if err != nil {
		return CreateTaskRequest{}, nil, err
	}
	canvas, doc, refs, err := cloudAgentMediaDocument(s.repo, run.UserID, state.Request.CanvasID, a, state.TransientReferences)
	if err != nil {
		return CreateTaskRequest{}, nil, err
	}
	characters, err := cloudAgentMediaCharacters(s.repo, run.UserID, canvas.ProjectID, doc, a)
	if err != nil {
		return CreateTaskRequest{}, nil, err
	}
	a, err = cloudAgentPrepareCharacterPrompt(a, characters, refs)
	if err != nil {
		return CreateTaskRequest{}, nil, err
	}
	spec, err := cloudAgentGenerationSpec(a, refs, nil)
	if err != nil {
		return CreateTaskRequest{}, nil, err
	}
	config := spec.Options.TaskConfig()
	applyCloudAgentExtraMediaOptions(config, a)
	if a.ChannelID != "" {
		config["channelId"], config["channelModelKey"], config["model"] = a.ChannelID, a.ChannelModelKey, a.ChannelModelKey
	}
	metadata := cloudAgentPreparedMediaMetadata(a, refs)
	cloudAgentApplyCharacterVoice(a, characters, config, metadata)
	if err := validateCloudAgentMediaReferences(a.Mode, refs); err != nil {
		return CreateTaskRequest{}, nil, err
	}
	operation, err := s.resolveCloudAgentMediaOperation(a, refs)
	if err != nil {
		return CreateTaskRequest{}, nil, err
	}
	if operation == "" {
		return CreateTaskRequest{}, nil, BadAuthRequest("生成模式尚未实现媒体任务适配器")
	}
	if a.Mode == "video" {
		metadata["videoEditOperation"] = operation
	}
	input := refs
	input["mode"], input["prompt"], input["config"], input["metadata"] = a.Mode, a.Prompt, config, metadata
	transientSnapshot := map[string]cloudAgentTransientReference{}
	for id, ref := range state.TransientReferences {
		transientSnapshot[id] = ref
	}
	plan := &cloudAgentMediaPlan{Args: a, CallID: call.ID, TransientReferences: transientSnapshot}
	cloudAgentMediaPreviewContext(plan, doc)
	return CreateTaskRequest{ProjectID: state.Request.CanvasID, Type: "canvas_" + a.Mode, Operation: operation, Prompt: a.Prompt, LogicalModelID: a.LogicalModelID, Model: a.ChannelModelKey, Input: input}, plan, nil
}

func (s *Service) cloudAgentMediaPreparationContext(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, a cloudAgentMediaArgs) (cloudAgentMediaArgs, error) {
	a.DraftRunID = run.ID
	if state.Approval != nil && state.Approval.Prepared != nil &&
		state.Approval.CallHash == cloudAgentApprovalCallHash(call) {
		a.Prepared = state.Approval.Prepared
	} else if state.AutoPreparedMedia != nil &&
		state.AutoPreparedCallHash == cloudAgentApprovalCallHash(call) &&
		time.Now().Before(state.AutoPreparedMedia.Quote.ExpiresAt) {
		a.Prepared = state.AutoPreparedMedia
	}
	if err := s.fillCloudAgentMediaSnapshotHash(run.UserID, state.Request.CanvasID, &a); err != nil {
		return a, err
	}
	if err := validateCloudAgentMediaArgs(a, state); err != nil {
		return a, err
	}
	if a.Intent == "new_version" {
		principal, err := cloudAgentPrincipal(s.repo, run, identity.CapabilityRead)
		if err != nil {
			return a, err
		}
		cs, _ := s.CanvasCommandServices()
		if _, err := cs.ReadSnapshot(context.Background(), principal, state.Request.CanvasID); err != nil {
			return a, err
		}
	}
	return a, nil
}

func cloudAgentPrepareCharacterPrompt(a cloudAgentMediaArgs, characters map[string]*cloudAgentCharacter, refs map[string]any) (cloudAgentMediaArgs, error) {
	a.CharacterVersions = map[string]string{}
	for _, id := range append(append([]string{}, a.ReferenceNodeIDs...), a.SourceNodeID) {
		if character := characters[id]; character != nil {
			a.CharacterVersions[id] = character.Card.VersionID
			a.CharacterLabels = append(a.CharacterLabels, fmt.Sprintf("%s（第%d版）", character.Name, character.Card.Version))
		}
	}
	if a.Prepared != nil {
		a.Prompt = stringValue(a.Prepared.Input["prompt"])
		return a, nil
	}
	for _, id := range append(append([]string{}, a.ReferenceNodeIDs...), a.SourceNodeID) {
		if character := characters[id]; character != nil {
			if text := character.prompt(); text != "" {
				a.Prompt += "\n\n" + text
			}
		}
	}
	if utf8.RuneCountInString(a.Prompt) > 16000 {
		return a, BadAuthRequest("角色卡设定与生成提示词合计超过16000字符，请精简后重新提交")
	}
	var err error
	if a.StoryboardNodeID != "" {
		a.Prompt, err = cloudAgentStoryboardProviderPrompt(a.Prompt, a.ResolvedBindings, refs)
		if err != nil {
			return a, err
		}
	}
	a.Prompt, err = agenttool.MediaReferencePrompt(a.Prompt, cloudAgentPromptReferences(refs))
	return a, err
}

func cloudAgentPreparedMediaMetadata(a cloudAgentMediaArgs, refs map[string]any) map[string]any {
	metadata := map[string]any{"nodeId": a.NodeID, "source": "cloud_agent"}
	if a.StoryboardNodeID != "" {
		metadata["storyboardNodeId"], metadata["storyboardRowId"] = a.StoryboardNodeID, a.StoryboardRowID
		applyStoryboardBindingMetadata(metadata, refs, a.ResolvedBindings)
	}
	if len(a.CharacterVersions) > 0 {
		resolvedVersions := make([]string, 0, len(a.CharacterVersions))
		for id, versionID := range a.CharacterVersions {
			resolvedVersions = append(resolvedVersions, id+":"+versionID)
		}
		metadata["resolvedCharacterVersions"] = resolvedVersions
	}
	return metadata
}

func cloudAgentApplyCharacterVoice(a cloudAgentMediaArgs, characters map[string]*cloudAgentCharacter, config, metadata map[string]any) {
	if a.Mode != "audio" {
		return
	}
	for _, id := range append(append([]string{}, a.ReferenceNodeIDs...), a.SourceNodeID) {
		character := characters[id]
		if character == nil || character.Card.Voice == nil {
			continue
		}
		voice := character.Card.Voice
		voiceKey := strings.TrimSpace(voice.Profile.VoiceKey)
		if voiceKey == "" {
			continue
		}
		if strings.TrimSpace(stringValue(config["audioVoice"])) == "" {
			config["audioVoice"] = voiceKey
		}
		if strings.TrimSpace(stringValue(config["audioInstructions"])) == "" && strings.TrimSpace(voice.Instructions) != "" {
			config["audioInstructions"] = truncateRunes(voice.Instructions, 2000)
		}
		metadata["resolvedCharacterVoiceKey"] = voiceKey
		break
	}
}

func applyCloudAgentExtraMediaOptions(config map[string]any, a cloudAgentMediaArgs) {
	if a.ImageResolution != "" {
		config["imageResolution"] = a.ImageResolution
	}
	if a.ImageParameters != "" {
		config["imageParameters"] = a.ImageParameters
	}
	if a.VideoWatermark != nil {
		config["videoWatermark"] = strconv.FormatBool(*a.VideoWatermark)
	}
	if a.VideoArkPrivateAssetUpload != nil {
		config["videoArkPrivateAssetUpload"] = strconv.FormatBool(*a.VideoArkPrivateAssetUpload)
	}
}
