package mediaflow

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/contract"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/kernel"
)

func decodeCallArguments(raw string) (Args, error) {
	var args Args
	if err := agenttool.DecodeJSONObject(raw, &args); err != nil {
		return args, cloudAgentJSONArgumentError(err)
	}
	args.ChannelModelID = ""
	args.Mode = strings.ToLower(strings.TrimSpace(args.Mode))
	return args, nil
}

// PrepareCall checks public arguments and explicit selections before reading a
// checkpoint. An omitted selection can still be resolved from run or project state.
func (r *Runtime) PrepareCall(userID string, call Call, snapshot func() (Run, error)) (TaskRequest, Plan, error) {
	raw := call.Function.Arguments
	args, err := decodeCallArguments(raw)
	if err != nil {
		return TaskRequest{}, Plan{}, err
	}
	provided := cloudAgentModelSelectionProvided(raw) || args.LogicalModelID != "" || args.ChannelID != "" || args.ChannelModelKey != ""
	if provided || r == nil {
		if _, err := r.ValidateSelection(userID, raw, args, false); err != nil {
			return TaskRequest{}, Plan{}, err
		}
	}
	if snapshot == nil {
		return TaskRequest{}, Plan{}, ErrUnavailable
	}
	run, err := snapshot()
	if err != nil {
		return TaskRequest{}, Plan{}, err
	}
	if run.UserID != userID {
		return TaskRequest{}, Plan{}, ErrUnavailable
	}
	state, err := decodeState(run.Checkpoint)
	if err != nil {
		return TaskRequest{}, Plan{}, err
	}
	return r.prepareCall(run, state, call, args)
}

func (r *Runtime) Prepare(run Run, call Call) (TaskRequest, Plan, error) {
	if r == nil {
		return TaskRequest{}, Plan{}, ErrUnavailable
	}
	state, err := decodeState(run.Checkpoint)
	if err != nil {
		return TaskRequest{}, Plan{}, err
	}
	args, err := decodeCallArguments(call.Function.Arguments)
	if err != nil {
		return TaskRequest{}, Plan{}, err
	}
	return r.prepareCall(run, state, call, args)
}

func (r *Runtime) prepareCall(run Run, state *mediaState, call Call, args Args) (TaskRequest, Plan, error) {
	args, err := r.deps.Storyboard.ResolveArguments(run, call, args)
	if err != nil {
		return TaskRequest{}, Plan{}, err
	}
	restored, err := r.restoreSelection(run, state, call, &args)
	if err != nil {
		return TaskRequest{}, Plan{}, err
	}
	defaulted := false
	if !restored {
		defaulted, err = r.projectDefault(run, call.Function.Arguments, &args)
		if err != nil {
			return TaskRequest{}, Plan{}, err
		}
	}
	if err := r.validateCloudAgentModelSelection(run.UserID, call.Function.Arguments, &args, defaulted || restored); err != nil {
		return TaskRequest{}, Plan{}, err
	}
	return r.prepareResolved(run, state, call, args)
}
func (r *Runtime) prepareResolved(run Run, state *mediaState, call Call, args Args) (TaskRequest, Plan, error) {
	if state == nil {
		return TaskRequest{}, Plan{}, kernel.BadAuthRequest("媒体生成缺少运行状态")
	}
	var err error
	args, err = r.prepareSelection(run, state, call, args)
	if err != nil {
		return TaskRequest{}, Plan{}, err
	}
	document, err := r.deps.Documents.ReadDocument(run.UserID, state.Request.CanvasID)
	if err != nil {
		return TaskRequest{}, Plan{}, err
	}
	doc, err := object(document.Raw)
	if err != nil {
		return TaskRequest{}, Plan{}, err
	}
	if args.SnapshotHash == "" {
		args.SnapshotHash = mediaContentHash(doc)
	}
	if err := validateCloudAgentMediaArgs(args, state); err != nil {
		return TaskRequest{}, Plan{}, err
	}
	if args.Intent == "new_version" {
		if err := r.deps.Documents.AuthorizeVersionRead(run); err != nil {
			return TaskRequest{}, Plan{}, err
		}
	}
	refs, err := r.admitDocument(r.deps.Documents, document, doc, args, state.TransientReferences)
	if err != nil {
		return TaskRequest{}, Plan{}, err
	}
	characters, err := r.deps.References.Characters(run.UserID, document.ProjectID, document.Raw, args)
	if err != nil {
		return TaskRequest{}, Plan{}, err
	}
	args, err = r.characterPrompt(args, characters, refs)
	if err != nil {
		return TaskRequest{}, Plan{}, err
	}
	spec, err := generationSettings(args, refs, nil)
	if err != nil {
		return TaskRequest{}, Plan{}, err
	}
	input, operation, err := r.prepareTaskInput(args, characters, refs, spec)
	if err != nil {
		return TaskRequest{}, Plan{}, err
	}
	plan := Plan{Args: args, CallID: call.ID, TransientReferences: state.TransientReferences}
	preview := canvasruntime.MediaVersionPreview(canvasruntime.MediaPreviewInput{Intent: args.Intent, NodeID: args.NodeID}, document.Raw)
	plan.CurrentTitle, plan.CurrentVersion, plan.Consumers = preview.CurrentTitle, preview.CurrentVersion, preview.Consumers
	raw, err := json.Marshal(input)
	if err != nil {
		return TaskRequest{}, Plan{}, err
	}
	return TaskRequest{ProjectID: state.Request.CanvasID, Type: "canvas_" + args.Mode, Operation: operation, Prompt: args.Prompt, LogicalModelID: args.LogicalModelID, Model: args.ChannelModelKey, Input: raw}, plan, nil
}
func (r *Runtime) characterPrompt(args Args, characters []Character, refs map[string]any) (Args, error) {
	args.Characters = characters
	if args.Prepared != nil {
		input, err := object(args.Prepared.Input)
		if err != nil {
			return args, err
		}
		args.Prompt = text(input["prompt"])
		return args, nil
	}
	for _, id := range append(append([]string{}, args.ReferenceNodeIDs...), args.SourceNodeID) {
		for _, character := range characters {
			if character.NodeID == id && character.Prompt != "" {
				args.Prompt += "\n\n" + character.Prompt
			}
		}
	}
	if utf8.RuneCountInString(args.Prompt) > 16000 {
		return args, kernel.BadAuthRequest("角色卡设定与生成提示词合计超过16000字符，请精简后重新提交")
	}
	var err error
	if args.StoryboardNodeID != "" {
		bindings, encodeErr := json.Marshal(args.ResolvedBindings)
		if encodeErr != nil {
			return args, encodeErr
		}
		references, encodeErr := json.Marshal(refs)
		if encodeErr != nil {
			return args, encodeErr
		}
		args.Prompt, err = r.deps.Storyboard.ComposePrompt(args.Prompt, bindings, references)
		if err != nil {
			return args, err
		}
	}
	args.Prompt, err = agenttool.MediaReferencePrompt(args.Prompt, promptReferences(refs))
	return args, err
}
func promptReferences(refs map[string]any) agenttool.MediaPromptReferences {
	project := func(value any) []agenttool.MediaPromptReference {
		result := []agenttool.MediaPromptReference{}
		for _, ref := range objects(value) {
			result = append(result, agenttool.MediaPromptReference{Name: text(ref["name"]), StorageKey: text(ref["storageKey"]), CanvasReferenceKind: text(ref["canvasReferenceKind"])})
		}
		return result
	}
	return agenttool.MediaPromptReferences{Images: project(refs["referenceImages"]), Videos: project(refs["referenceVideos"]), Audios: project(refs["referenceAudios"])}
}
func preparedMetadata(a Args, refs map[string]any) (map[string]any, error) {
	metadata := map[string]any{"nodeId": a.NodeID, "source": "cloud_agent"}
	if a.StoryboardNodeID != "" {
		metadata["storyboardNodeId"], metadata["storyboardRowId"] = a.StoryboardNodeID, a.StoryboardRowID
		m, err := json.Marshal(metadata)
		if err != nil {
			return nil, err
		}
		f, err := json.Marshal(refs)
		if err != nil {
			return nil, err
		}
		m, f, err = canvasapp.ApplyStoryboardBindingMetadataRaw(m, f, a.ResolvedBindings)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(m, &metadata); err != nil {
			return nil, err
		}
		var next map[string]any
		if err := json.Unmarshal(f, &next); err != nil {
			return nil, err
		}
		for key := range refs {
			delete(refs, key)
		}
		for key, value := range next {
			refs[key] = value
		}
	}
	versions := []string{}
	for _, c := range a.Characters {
		versions = append(versions, c.NodeID+":"+c.VersionID)
	}
	if len(versions) > 0 {
		metadata["resolvedCharacterVersions"] = versions
	}
	return metadata, nil
}
func characterVoice(a Args, characters []Character, config, metadata map[string]any) {
	if a.Mode != "audio" {
		return
	}
	for _, id := range append(append([]string{}, a.ReferenceNodeIDs...), a.SourceNodeID) {
		for _, c := range characters {
			if c.NodeID != id || strings.TrimSpace(c.VoiceKey) == "" {
				continue
			}
			if strings.TrimSpace(text(config["audioVoice"])) == "" {
				config["audioVoice"] = strings.TrimSpace(c.VoiceKey)
			}
			if strings.TrimSpace(text(config["audioInstructions"])) == "" && strings.TrimSpace(c.VoiceInstructions) != "" {
				config["audioInstructions"] = kernel.TruncateRunes(c.VoiceInstructions, 2000)
			}
			metadata["resolvedCharacterVoiceKey"] = strings.TrimSpace(c.VoiceKey)
			return
		}
	}
}
func extraOptions(config map[string]any, a Args) {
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
func generationSettings(a Args, refs, config map[string]any) (contract.GenerationSettings, error) {
	references, err := json.Marshal(refs)
	if err != nil {
		return contract.GenerationSettings{}, err
	}
	resolved, err := json.Marshal(config)
	if err != nil {
		return contract.GenerationSettings{}, err
	}
	raw, err := canvasruntime.GenerationSettings(canvasruntime.GenerationSettingsInput{Mode: a.Mode, Prompt: a.Prompt, ChannelID: a.ChannelID, ChannelModelKey: a.ChannelModelKey, LogicalModelID: a.LogicalModelID, Size: a.Size, Quality: a.Quality, ImageResolution: a.ImageResolution, Duration: a.Duration, VideoGenerateAudio: a.VideoGenerateAudio, ReferenceNodeIDs: a.ReferenceNodeIDs, ReferenceTransientIDs: a.ReferenceTransientIDs, SourceNodeID: a.SourceNodeID, ResolvedBindings: a.ResolvedBindings}, references, resolved)
	if err != nil {
		return contract.GenerationSettings{}, err
	}
	var spec contract.GenerationSettings
	err = json.Unmarshal(raw, &spec)
	return spec, err
}
func (r *Runtime) projectDefault(run Run, raw string, a *Args) (bool, error) {
	if cloudAgentModelSelectionProvided(raw) || (a.Mode != "image" && a.Mode != "video") || run.CanvasID == "" {
		return false, nil
	}
	value, err := r.deps.Models.ProjectDefault(run.UserID, run.CanvasID, a.Mode)
	if err != nil || value == "" {
		return false, err
	}
	if channel, key, ok := splitCloudAgentChannelModel(value); ok {
		catalog, err := r.catalog(run.UserID, false)
		if err != nil {
			return false, err
		}
		for _, c := range catalog.Channels {
			for _, m := range c.Models {
				if c.ID == channel && m.ModelKey == key && m.Available && normalizeCapability(m.Capability) == a.Mode {
					a.ChannelID, a.ChannelModelKey = channel, key
					return true, nil
				}
			}
		}
	} else {
		models, err := r.logicalModels(run.UserID, false)
		if err != nil {
			return false, err
		}
		for _, m := range models {
			if m.ID == value && m.Available && normalizeCapability(m.Capability) == a.Mode {
				a.LogicalModelID = value
				return true, nil
			}
		}
	}
	return false, fmt.Errorf("项目默认%s模型不可用或能力不匹配，请在项目设置中重新选择模型", modeLabel(a.Mode))
}
func preview(plan Plan, name string) (json.RawMessage, error) {
	a := plan.Args
	return rawJSON(canvasruntime.MediaApprovalPreview(canvasruntime.MediaApprovalInput{Mode: a.Mode, Title: a.Title, NodeID: a.NodeID, Intent: a.Intent, ReferenceNodeIDs: a.ReferenceNodeIDs, Duration: a.Duration, Size: a.Size, Quality: a.Quality, VideoGenerateAudio: a.VideoGenerateAudio, CurrentTitle: plan.CurrentTitle, CurrentVersion: plan.CurrentVersion, Consumers: plan.Consumers}, name))
}

var creationHash = cpapp.CreationHash

func (r *Runtime) prepareSelection(run Run, state *mediaState, call Call, args Args) (Args, error) {
	if err := r.bindSelection(run.UserID, &args); err != nil {
		return args, err
	}
	args.Mode = strings.ToLower(strings.TrimSpace(args.Mode))
	if err := r.applyCloudAgentMediaDefaults(run.UserID, &args); err != nil {
		return args, err
	}
	args.DraftRunID = run.RunID
	if state.Approval != nil && state.Approval.CallHash == callHash(call) {
		args.Prepared = state.Approval.Prepared
	} else if state.AutoPreparedMedia != nil && state.AutoPreparedCallHash == callHash(call) && time.Now().Before(state.AutoPreparedMedia.Quote.ExpiresAt) {
		args.Prepared = state.AutoPreparedMedia
	}
	return args, nil
}

func (r *Runtime) prepareTaskInput(args Args, characters []Character, refs map[string]any, spec contract.GenerationSettings) (map[string]any, string, error) {
	config := spec.Options.TaskConfig()
	extraOptions(config, args)
	if args.ChannelID != "" {
		config["channelId"], config["channelModelKey"], config["model"] = args.ChannelID, args.ChannelModelKey, args.ChannelModelKey
	}
	metadata, err := preparedMetadata(args, refs)
	if err != nil {
		return nil, "", err
	}
	characterVoice(args, characters, config, metadata)
	if err := validateCloudAgentMediaReferences(args.Mode, refs); err != nil {
		return nil, "", err
	}
	operation, err := r.mediaOperation(args, refs)
	if err != nil {
		return nil, "", err
	}
	if operation == "" {
		return nil, "", kernel.BadAuthRequest("生成模式尚未实现媒体任务适配器")
	}
	if args.Mode == "video" {
		metadata["videoEditOperation"] = operation
	}
	input := make(map[string]any, len(refs)+4)
	for key, value := range refs {
		input[key] = value
	}
	input["mode"], input["prompt"], input["config"], input["metadata"] = args.Mode, args.Prompt, config, metadata

	return input, operation, nil
}
