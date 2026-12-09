package app

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/canvas/agentadapter"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/contract"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	projectagent "yingce/backend/internal/project/agentadapter"

	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/repository"
)

type canvasNodeFieldProjection = canvasruntime.NodeFieldProjection

func mediaJSON(value any) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(fmt.Errorf("encode media adapter value: %w", err))
	}
	return raw
}
func mediaDecode[T any](raw json.RawMessage, err error) T {
	if err != nil {
		panic(fmt.Errorf("media projection: %w", err))
	}
	var value T
	if err = logicalmodel.DecodeStateJSON(raw, &value); err != nil {
		panic(fmt.Errorf("decode media projection: %w", err))
	}
	return value
}

type cloudAgentNodeProjectionHost struct {
	service    *Service
	repo       *repository.Repository
	runtime    *logicalmodel.Runtime
	runtimeErr error
	userID     string
}

var _ canvasruntime.NodeProjectionHost = (*cloudAgentNodeProjectionHost)(nil)

type cloudAgentProjectionSelection struct {
	kind      string
	logicalID string
	channelID string
	modelKey  string
}

type cloudAgentProjectionCapability struct {
	mode     string
	spec     generation.CapabilitySpec
	image    *generation.ImageCapabilityConfig
	video    *generation.VideoCapabilityConfig
	defaults map[string]any
	known    bool
}

func newCanvasNodeFieldProjection(repo *repository.Repository, userID string, services ...*Service) *canvasNodeFieldProjection {
	host := newCloudAgentNodeProjectionHost(repo, userID, services...)
	return canvasruntime.NewNodeFieldProjection(nil, host)
}

func newCloudAgentNodeProjectionHost(repo *repository.Repository, userID string, services ...*Service) *cloudAgentNodeProjectionHost {
	var service *Service
	if len(services) > 0 {
		service = services[0]
	}
	host := &cloudAgentNodeProjectionHost{service: service, repo: repo, userID: userID}
	host.runtime, host.runtimeErr = agentModelRuntimeForStore(service, repo)
	return host
}

func (p *cloudAgentNodeProjectionHost) ModelDisplayName(selectionID string) string {
	if p == nil || p.service == nil || p.runtimeErr != nil || strings.TrimSpace(selectionID) == "" {
		return ""
	}
	selection, err := p.service.resolveCloudAgentSelectionID(p.userID, selectionID, p.repo)
	if err != nil {
		return ""
	}
	access, err := cloudAgentSelectionAccess(p.repo, p.userID)
	if err != nil {
		return ""
	}
	if selection.LogicalModelID != "" {
		raw, err := p.runtime.PublicLogicalModelsStateRaw(access, nil)
		if err != nil {
			return ""
		}
		var models []logicalmodel.PublicLogicalModel
		if logicalmodel.DecodeStateJSON(raw, &models) != nil {
			return ""
		}
		for _, model := range models {
			if model.ID == selection.LogicalModelID {
				return strings.TrimSpace(model.Name)
			}
		}
		return ""
	}
	raw, err := p.runtime.ModelCatalogStateRaw(access, nil)
	if err != nil {
		return ""
	}
	catalog, err := logicalmodel.DecodeCatalogState(raw)
	if err != nil {
		return ""
	}
	for _, channel := range catalog.Channels {
		if channel.ID != selection.ChannelID {
			continue
		}
		for _, model := range channel.Models {
			if model.ModelKey == selection.ChannelModelKey {
				return strings.TrimSpace(model.DisplayName)
			}
		}
	}
	return ""
}

func (p *cloudAgentNodeProjectionHost) ResolveCapability(selection canvasruntime.NodeModelSelection, mode string) (canvasruntime.NodeGenerationCapability, error) {
	resolved, err := p.resolveGenerationCapability(cloudAgentProjectionSelection{
		kind: selection.Kind, logicalID: selection.LogicalID,
		channelID: selection.ChannelID, modelKey: selection.ModelKey,
	}, mode)
	if err != nil {
		return nil, err
	}
	return json.Marshal(struct {
		Mode     string
		Spec     generation.CapabilitySpec
		Image    *generation.ImageCapabilityConfig
		Video    *generation.VideoCapabilityConfig
		Defaults map[string]any
		Known    bool
	}{
		Mode: resolved.mode, Spec: resolved.spec,
		Image: resolved.image, Video: resolved.video,
		Defaults: resolved.defaults, Known: resolved.known,
	})
}

func (p *cloudAgentNodeProjectionHost) ResolveImageParameterValues(parameters, values json.RawMessage) (json.RawMessage, error) {
	var schema []protocol.ImageParameter
	if err := json.Unmarshal(parameters, &schema); err != nil {
		return nil, fmt.Errorf("解码图片参数声明: %w", err)
	}
	if schema == nil {
		return nil, fmt.Errorf("图片参数声明必须是 JSON 数组")
	}
	input, err := decodeCloudAgentNodeObject(values)
	if err != nil {
		return nil, err
	}
	resolved, err := generation.ResolveImageParameterValues(schema, input)
	if err != nil {
		return nil, err
	}
	return json.Marshal(resolved)
}

func (p *cloudAgentNodeProjectionHost) VideoAspectRatioRead(node json.RawMessage, value string) (string, bool, error) {
	decoded, err := decodeCloudAgentNodeObject(node)
	if err != nil {
		return "", false, err
	}
	ratio, ok := p.videoAspectRatioRead(decoded, value)
	return ratio, ok, nil
}

func (p *cloudAgentNodeProjectionHost) VideoAspectRatioWrite(node json.RawMessage, width, height float64) (string, error) {
	decoded, err := decodeCloudAgentNodeObject(node)
	if err != nil {
		return "", err
	}
	return p.videoAspectRatioWrite(decoded, width, height)
}

func decodeCloudAgentNodeObject(raw json.RawMessage) (map[string]any, error) {
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, fmt.Errorf("解码节点字段对象: %w", err)
	}
	if decoded == nil {
		return nil, fmt.Errorf("节点字段必须是 JSON 对象")
	}
	return decoded, nil
}

func (p *cloudAgentNodeProjectionHost) generationCapability(node map[string]any) (cloudAgentProjectionCapability, error) {
	selection := cloudAgentProjectionModelSelectionOf(node)
	return p.resolveGenerationCapability(selection, canvasNodeGenerationMode(node))
}

func (p *cloudAgentNodeProjectionHost) resolveGenerationCapability(selection cloudAgentProjectionSelection, mode string) (cloudAgentProjectionCapability, error) {
	if selection.kind == "" {
		return cloudAgentProjectionCapability{}, nil
	}
	if p == nil || p.service == nil {
		return cloudAgentProjectionCapability{}, fmt.Errorf("模型能力解析服务不可用")
	}
	if p.runtimeErr != nil {
		return cloudAgentProjectionCapability{}, p.runtimeErr
	}
	access, err := cloudAgentSelectionAccess(p.repo, p.userID)
	if err != nil {
		return cloudAgentProjectionCapability{}, err
	}
	switch selection.kind {
	case "logical":
		return p.logicalGenerationCapability(selection, mode, access)
	case "channel":
		return p.channelGenerationCapability(selection, mode, access)
	default:
		return cloudAgentProjectionCapability{}, fmt.Errorf("未知模型选择类型 %q", selection.kind)
	}
}

func cloudAgentProjectionModelSelectionOf(node map[string]any) cloudAgentProjectionSelection {
	metadata, _ := node["metadata"].(map[string]any)
	spec, _ := metadata["generationSpec"].(map[string]any)
	selection, _ := spec["modelSelection"].(map[string]any)
	return cloudAgentProjectionSelection{
		kind:      strings.TrimSpace(stringValue(selection["kind"])),
		logicalID: strings.TrimSpace(stringValue(selection["logicalModelId"])),
		channelID: strings.TrimSpace(stringValue(selection["channelId"])),
		modelKey:  strings.TrimSpace(stringValue(selection["modelKey"])),
	}
}

func (p *cloudAgentNodeProjectionHost) logicalGenerationCapability(selection cloudAgentProjectionSelection, mode string, access *logicalmodel.Access) (cloudAgentProjectionCapability, error) {
	if selection.logicalID == "" {
		return cloudAgentProjectionCapability{}, fmt.Errorf("逻辑模型选择缺少 logicalModelId")
	}
	snapshot, err := agentRouteCatalog(p.runtime)
	if err != nil {
		return cloudAgentProjectionCapability{}, err
	}
	cached, ok := snapshot.Models[selection.logicalID]
	if !ok {
		return cloudAgentProjectionCapability{}, fmt.Errorf("逻辑模型 %s 不在路由目录中", selection.logicalID)
	}
	raw, err := p.runtime.PublicLogicalModelsStateRaw(access, nil)
	if err != nil {
		return cloudAgentProjectionCapability{}, err
	}
	var visible []logicalmodel.PublicLogicalModel
	if err := logicalmodel.DecodeStateJSON(raw, &visible); err != nil {
		return cloudAgentProjectionCapability{}, err
	}
	permitted := false
	for _, item := range visible {
		if item.ID == selection.logicalID {
			permitted = true
			break
		}
	}
	if !permitted {
		return cloudAgentProjectionCapability{}, kernel.Forbidden("当前逻辑模型不可用或无权访问")
	}
	return cloudAgentProjectionCapability{
		mode: mode, spec: cached.ProductSpec, defaults: cached.Defaults, known: true,
	}, nil
}

func (p *cloudAgentNodeProjectionHost) channelGenerationCapability(selection cloudAgentProjectionSelection, mode string, access *logicalmodel.Access) (cloudAgentProjectionCapability, error) {

	if selection.channelID == "" || selection.modelKey == "" {
		return cloudAgentProjectionCapability{}, fmt.Errorf("渠道模型选择缺少 channelId 或 modelKey")
	}
	if p.repo == nil {
		return cloudAgentProjectionCapability{}, fmt.Errorf("渠道模型解析缺少仓储")
	}
	item, err := p.repo.ChannelModelByKey(selection.channelID, selection.modelKey)
	if err != nil {
		return cloudAgentProjectionCapability{}, err
	}
	if !item.Enabled || (access == nil || access.AllowsChannel == nil || !access.AllowsChannel(item.ChannelID)) {
		return cloudAgentProjectionCapability{}, kernel.Forbidden("当前模型不可用或无权访问")
	}
	profile, err := agentNormalizedCapability(p.runtime, item)
	if err != nil {
		return cloudAgentProjectionCapability{}, err
	}
	spec, err := generation.CapabilitySpecFromModelCapabilityConfig(profile, item.Capability)
	if err != nil {
		return cloudAgentProjectionCapability{}, err
	}
	var image *generation.ImageCapabilityConfig
	var video *generation.VideoCapabilityConfig
	if profile != nil {
		image = profile.Image
		video = profile.Video
	}
	if mode == "" {
		mode = analytics.NormalizeCapability(item.Capability)
	}
	return cloudAgentProjectionCapability{
		mode: mode, spec: spec, image: image, video: video, known: true,
	}, nil
}

type canvasVideoDurationCapability = canvasruntime.VideoDurationCapability
type canvasVideoBooleanCapability = canvasruntime.VideoBooleanCapability
type canvasVideoNodeCapability = canvasruntime.VideoNodeCapability

var canvasVideoSemanticDuration = canvasruntime.CanvasVideoSemanticDuration
var canvasVideoSemanticAudio = canvasruntime.CanvasVideoSemanticAudio
var canvasVideoDurationFromConstraint = canvasruntime.CanvasVideoDurationFromConstraint
var canvasVideoDurationFromProfile = canvasruntime.CanvasVideoDurationFromProfile
var canvasVideoBooleanFromConstraint = canvasruntime.CanvasVideoBooleanFromConstraint
var canvasVideoClampDuration = canvasruntime.CanvasVideoClampDuration
var canvasVideoDurationValid = canvasruntime.CanvasVideoDurationValid
var canvasVideoResolveRatio = canvasruntime.CanvasVideoResolveRatio
var canvasVideoResolveResolution = canvasruntime.CanvasVideoResolveResolution
var canvasVideoResolutionKey = canvasruntime.CanvasVideoResolutionKey
var canvasVideoSemanticRatios = canvasruntime.CanvasVideoSemanticRatios
var canvasVideoSemanticRatio = canvasruntime.CanvasVideoSemanticRatio
var greatestCommonDivisor = canvasruntime.GreatestCommonDivisor
var optionStringValues = canvasruntime.OptionStringValues
var optionIntValues = canvasruntime.OptionIntValues
var canvasVideoStringValues = canvasruntime.CanvasVideoStringValues
var canvasVideoIntValues = canvasruntime.CanvasVideoIntValues
var canvasVideoBoolValues = canvasruntime.CanvasVideoBoolValues
var canvasVideoNumber = canvasruntime.CanvasVideoNumber
var canvasVideoIntValue = canvasruntime.CanvasVideoIntValue
var videoProfileDefaultRatio = canvasruntime.VideoProfileDefaultRatio
var videoProfileDefaultResolution = canvasruntime.VideoProfileDefaultResolution
var canvasVideoContainsInt = canvasruntime.CanvasVideoContainsInt
var acceptedSemanticRatio = canvasruntime.AcceptedSemanticRatio

func canvasVideoCapabilityFromSpec(spec generation.CapabilitySpec, defaults map[string]any, profile *generation.VideoCapabilityConfig) canvasVideoNodeCapability {
	names := []string{"size", "vquality", "videoSeconds", "videoGenerateAudio", "videoWatermark"}
	options := make([]canvasruntime.VideoModelOption, 0, len(names))
	for _, name := range names {
		options = append(options, canvasruntime.VideoModelOption{Name: name, Constraint: spec.Options[name], Default: defaults[name]})
	}
	return canvasruntime.VideoCapabilityFromOptions(options, profile)
}
func canvasVideoSemanticValues(spec map[string]any) map[string]any {
	if spec == nil {
		return nil
	}
	video, _ := spec["video"].(map[string]any)
	input := canvasruntime.VideoSemanticInput{Present: true, Wrapped: video != nil}
	var duration, audio map[string]any
	if video != nil {
		input.Ratios = canvasVideoStringValues(video["ratios"])
		input.Resolutions = canvasVideoStringValues(video["resolutions"])
		duration, _ = video["duration"].(map[string]any)
		audio, _ = video["generateAudio"].(map[string]any)
	} else {
		options, _ := spec["options"].(map[string]any)
		if options == nil {
			options = spec
		}
		size, _ := options["size"].(map[string]any)
		quality, _ := options["vquality"].(map[string]any)
		input.Ratios = canvasVideoStringValues(size["values"])
		input.Resolutions = canvasVideoStringValues(quality["values"])
		duration, _ = options["videoSeconds"].(map[string]any)
		audio, _ = options["videoGenerateAudio"].(map[string]any)
	}
	input.DurationValues = canvasVideoIntValues(duration["values"])
	if value, ok := canvasVideoNumber(duration["min"]); ok {
		input.Min = &value
	}
	if value, ok := canvasVideoNumber(duration["max"]); ok {
		input.Max = &value
	}
	if value, ok := canvasVideoNumber(duration["step"]); ok {
		input.Step = &value
	}
	input.Audio = canvasVideoBoolValues(audio["values"])
	input.AudioSupported, _ = audio["supported"].(bool)
	out := canvasruntime.ProjectVideoSemanticValues(input)
	values := map[string]any{}
	if len(out.Ratios) > 0 {
		values["aspectRatio"] = out.Ratios
	}
	if len(out.Resolutions) > 0 {
		values["vquality"] = out.Resolutions
	}
	if len(out.DurationValues) > 0 {
		values["seconds"] = out.DurationValues
	} else if out.Min != nil {
		seconds := map[string]any{"min": *out.Min}
		if out.Max != nil {
			seconds["max"] = *out.Max
		}
		if out.Step != nil {
			seconds["step"] = *out.Step
		}
		values["seconds"] = seconds
	}
	if out.Audio != nil {
		values["generateAudio"] = out.Audio
	}
	return values
}

func mapStringValue(values map[string]any, key string) string {
	if values == nil {
		return ""
	}
	text, _ := values[key].(string)
	return strings.TrimSpace(text)
}

func mapValue(values map[string]any, key string) any {
	if values == nil {
		return nil
	}
	return values[key]
}

var dedupeStrings = agentadapter.DedupeStrings

func (p *cloudAgentNodeProjectionHost) videoCapability(node map[string]any) (canvasVideoNodeCapability, error) {
	resolved, err := p.generationCapability(node)
	if err != nil {
		return canvasVideoNodeCapability{}, err
	}
	if !resolved.known || resolved.mode != "video" {
		return canvasVideoNodeCapability{}, nil
	}
	return canvasVideoCapabilityFromSpec(resolved.spec, resolved.defaults, resolved.video), nil
}

func (p *cloudAgentNodeProjectionHost) videoAspectRatioRead(node map[string]any, value string) (string, bool) {
	video, err := p.videoCapability(node)
	if err != nil || !video.Known {
		return "", false
	}
	ratio, ok := canvasVideoSemanticRatio(value)
	if ok && slices.Contains(video.Ratios, ratio) {
		return ratio, true
	}
	return "", false
}

func (p *cloudAgentNodeProjectionHost) videoAspectRatioWrite(node map[string]any, width, height float64) (string, error) {
	video, err := p.videoCapability(node)
	if err != nil {
		return "", err
	}
	if !video.Known {
		return normalizedAspectRatio(width, height), nil
	}
	if ratio, ok := acceptedSemanticRatio(video.Ratios, width, height); ok {
		return ratio, nil
	}
	return "", fmt.Errorf("当前模型不支持画幅比例 %s", normalizedAspectRatio(width, height))
}

func (character *cloudAgentCharacter) domain() *projectagent.Character {
	return mediaDecode[*projectagent.Character](json.Marshal(character))
}

func cloudAgentCharacterSourceCandidates(view, doc map[string]any) {
	raw := canvasruntime.MediaCharacterSourceCandidates(mediaJSON(view), mediaJSON(doc))
	var projected struct {
		Representations []map[string]any `json:"representations"`
		ResolvedImage   map[string]any   `json:"resolvedImage"`
	}
	if err := json.Unmarshal(raw, &projected); err != nil {
		panic(err)
	}
	if existing, ok := view["representations"].([]map[string]any); ok {
		for index, item := range existing {
			if index < len(projected.Representations) {
				for key, value := range projected.Representations[index] {
					item[key] = value
				}
			}
		}
	}
	if selected, ok := view["resolvedImage"].(map[string]any); ok {
		for key, value := range projected.ResolvedImage {
			selected[key] = value
		}
	}
}

// Codec adapters retain call-site map identity while the domain owns validation.
func creationObjects(value any) (map[string]map[string]any, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	indexed, err := canvasapp.DomainObjects(raw)
	if err != nil {
		return nil, err
	}
	var values map[string]map[string]any
	if err = logicalmodel.DecodeStateJSON(indexed, &values); err != nil {
		return nil, err
	}
	// Domain validated each object. Return original object pointers to preserve mutation writeback.
	objects := map[string]map[string]any{}
	for _, item := range value.([]any) {
		v := item.(map[string]any)
		objects[stringValue(v["id"])] = v
	}
	return objects, nil
}
func creationDocument(raw string) (map[string]any, error) {
	encoded, err := canvasapp.Document(json.RawMessage(raw))
	if err != nil {
		return nil, err
	}
	var value map[string]any
	err = logicalmodel.DecodeStateJSON(encoded, &value)
	return value, err
}
func creationAddedNode(op cpapp.CreationCanvasOp) map[string]any {
	raw, err := canvasapp.AddedNode(mediaJSON(op))
	if err != nil {
		panic(fmt.Errorf("canvas node codec: %w", err))
	}
	var node map[string]any
	if err = logicalmodel.DecodeStateJSON(raw, &node); err != nil {
		panic(err)
	}
	return node
}
func applyStoryboardBindingMetadata(metadata, refs map[string]any, bindings []contract.ReferenceBinding) {
	meta, resources, err := canvasapp.ApplyStoryboardBindingMetadataRaw(mediaJSON(metadata), mediaJSON(refs), bindings)
	if err != nil {
		panic(fmt.Errorf("storyboard binding codec: %w", err))
	}
	var nextMeta, nextRefs map[string]any
	if err = logicalmodel.DecodeStateJSON(meta, &nextMeta); err != nil {
		panic(err)
	}
	if err = logicalmodel.DecodeStateJSON(resources, &nextRefs); err != nil {
		panic(err)
	}
	for k := range metadata {
		delete(metadata, k)
	}
	for k, v := range nextMeta {
		metadata[k] = v
	}
	for k := range refs {
		delete(refs, k)
	}
	for k, v := range nextRefs {
		refs[k] = v
	}
}
