package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/contract"
	"yingce/backend/internal/canvas/layout"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/platform"
	projectagent "yingce/backend/internal/project/agentadapter"
	projectapplication "yingce/backend/internal/project/application"
	"yingce/backend/internal/repository"

	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/logicalmodel"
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
		return CreateTaskRequest{}, nil, kernel.BadAuthRequest("媒体生成缺少运行状态")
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
		return CreateTaskRequest{}, nil, kernel.BadAuthRequest("生成模式尚未实现媒体任务适配器")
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
		return a, kernel.BadAuthRequest("角色卡设定与生成提示词合计超过16000字符，请精简后重新提交")
	}
	var err error
	if a.StoryboardNodeID != "" {
		a.Prompt, err = storyboardAdapter().ProviderPrompt(a.Prompt, a.ResolvedBindings, refs)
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
			config["audioInstructions"] = kernel.TruncateRunes(voice.Instructions, 2000)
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

type cloudAgentMediaArgs = canvasruntime.MediaArgs[cloudAgentPreparedMedia]
type cloudAgentMediaQuote = canvasruntime.MediaQuote
type cloudAgentPreparedInput = map[string]any
type cloudAgentPreparedMedia canvasruntime.PreparedMedia[pinnedLogicalRoute, cloudAgentMediaSelection, cloudAgentPreparedInput]

const cloudAgentMediaQuoteLifetime = canvasruntime.MediaQuoteLifetime

type cloudAgentCharacter struct {
	AssetID       string
	Name          string
	VersionPolicy string
	Card          projectapplication.CharacterCardSummary
}
type cloudAgentCharacterDefinitionArgs = projectagent.DefinitionArgs
type cloudAgentCharacterCreateArgs struct {
	NodeID                string
	Name                  string
	ImageNodeID           string
	PrimaryImageNodeID    string
	TurnaroundImageNodeID string
	AudioNodeID           string
	Definition            projectagent.DefinitionArgs
	X                     *float64
	Y                     *float64
}
type cloudAgentCharacterCreatePlan struct {
	Args            cloudAgentCharacterCreateArgs
	Definition      map[string]any
	ImageResourceID string
	Representations []projectapplication.CharacterRepresentationInput
	AudioResourceID string
	VoiceName       string
	Position        layout.Position
	Preview         cloudAgentApprovalPreview
}

const cloudAgentCharacterNodeWidth = 264.0
const cloudAgentCharacterNodeHeight = 352.0

func mediaDependencyArgs(a cloudAgentMediaArgs) canvasruntime.MediaDependencyInput {
	b := canvasruntime.MediaArgs[struct{}]{ImageResolution: a.ImageResolution, ImageParameters: a.ImageParameters, VideoWatermark: a.VideoWatermark, VideoArkPrivateAssetUpload: a.VideoArkPrivateAssetUpload, VideoStartFrameNodeID: a.VideoStartFrameNodeID, VideoEndFrameNodeID: a.VideoEndFrameNodeID, Intent: a.Intent, StoryboardNodeID: a.StoryboardNodeID, StoryboardRowID: a.StoryboardRowID, ResolvedBindings: a.ResolvedBindings, DraftRunID: a.DraftRunID, CharacterVersions: a.CharacterVersions, CharacterLabels: a.CharacterLabels, Mode: a.Mode, Prompt: a.Prompt, SelectionID: a.SelectionID, ChannelModelID: a.ChannelModelID, LogicalModelID: a.LogicalModelID, ChannelID: a.ChannelID, ChannelModelKey: a.ChannelModelKey, Duration: a.Duration, Size: a.Size, Quality: a.Quality, VideoGenerateAudio: a.VideoGenerateAudio, SnapshotHash: a.SnapshotHash, NodeID: a.NodeID, Title: a.Title, SourceNodeID: a.SourceNodeID, ReferenceNodeIDs: a.ReferenceNodeIDs, ReferenceTransientIDs: a.ReferenceTransientIDs}
	return b
}
func (p *cloudAgentPreparedMedia) domain() *canvasruntime.PreparedMedia[pinnedLogicalRoute, cloudAgentMediaSelection, cloudAgentPreparedInput] {
	return (*canvasruntime.PreparedMedia[pinnedLogicalRoute, cloudAgentMediaSelection, cloudAgentPreparedInput])(p)
}
func (p *cloudAgentPreparedMedia) publicView() *cloudAgentPreparedMedia {
	return (*cloudAgentPreparedMedia)(p.domain().PublicView())
}
func cloudAgentApprovalOutput(approval *cloudAgentApproval) *cloudAgentApproval {
	if approval == nil {
		return nil
	}
	copy := *approval
	copy.Prepared = approval.Prepared.publicView()
	return &copy
}
func cloudAgentMediaDependencyHash(doc map[string]any, args cloudAgentMediaArgs) (string, error) {
	return canvasruntime.MediaDependencyHash(mediaJSON(doc), mediaDependencyArgs(args))
}
func scopedCloudAgentMediaDependency(repo *repository.Repository, userID, canvasID string, doc map[string]any, args cloudAgentMediaArgs) (string, error) {
	return canvasruntime.ScopedMediaDependency(repo, userID, canvasID, mediaJSON(doc), mediaDependencyArgs(args))
}

var cloudAgentResourceSignature = canvasruntime.MediaResourceSignature
var cloudAgentResolvedMediaHash = canvasruntime.MediaResolvedHash
var cloudAgentQuoteHash = canvasruntime.MediaQuoteHash

func cloudAgentPreparedReferences(repo *repository.Repository, userID string, prepared *cloudAgentPreparedMedia) (map[string]any, error) {
	raw, err := canvasruntime.PreparedMediaReferences(repo, userID, prepared.domain())
	if err != nil {
		return nil, err
	}
	return mediaDecode[map[string]any](raw, nil), nil
}
func prepareCloudAgentMediaApproval(repo *repository.Repository, userID string, doc map[string]any, plan *cloudAgentMediaPlan, request CreateTaskRequest, task *model.Task, order *model.BillingOrder) (*cloudAgentPreparedMedia, error) {
	prepared, err := canvasruntime.PrepareMediaApproval(repo, userID, mediaJSON(doc), mediaDependencyArgs(plan.Args), request.Input, task, order, logicalmodel.PinnedRouteFromPreparedTask(task, order), &cloudAgentMediaSelection{LogicalModelID: plan.Args.LogicalModelID, ChannelModelID: plan.Args.ChannelModelID})
	return (*cloudAgentPreparedMedia)(prepared), err
}
func pinCloudAgentPreparedMedia(repo *repository.Repository, userID, runID, approvalID string, prepared *cloudAgentPreparedMedia) error {
	return canvasruntime.PinPreparedMedia(repo, userID, runID, approvalID, prepared.domain())
}
func validateCloudAgentPreparedAdmission(repo *repository.Repository, userID string, prepared *cloudAgentPreparedMedia, task *model.Task, order *model.BillingOrder, doc map[string]any, args cloudAgentMediaArgs) error {
	return canvasruntime.ValidatePreparedMediaAdmission(repo, userID, prepared.domain(), task, order, mediaJSON(doc), mediaDependencyArgs(args), mediaCharacterHost{})
}

type mediaCharacterHost struct {
	writerForStore func(*repository.Repository) (*projectapplication.Runtime, error)
}

func (mediaCharacterHost) CardVersion(repo *repository.Repository, userID string, versionID string) (projectagent.CharacterCardSummary, error) {
	if repo == nil {
		return projectagent.CharacterCardSummary{}, projectapplication.ErrUnavailable
	}
	version, err := repo.AssetVersion(versionID)
	if err != nil {
		return projectagent.CharacterCardSummary{}, err
	}
	card, err := projectapplication.ReadCharacterCardVersion(repo, userID, version, func(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) })
	if err != nil {
		return projectagent.CharacterCardSummary{}, err
	}
	raw, err := json.Marshal(card)
	if err != nil {
		return projectagent.CharacterCardSummary{}, err
	}
	var projected projectagent.CharacterCardSummary
	err = json.Unmarshal(raw, &projected)
	return projected, err
}
func (h mediaCharacterHost) Create(repo *repository.Repository, userID string, input projectagent.CreateRequest) (projectagent.Created, error) {
	if repo == nil || h.writerForStore == nil {
		return projectagent.Created{}, projectapplication.ErrUnavailable
	}
	writer, err := h.writerForStore(repo)
	if err != nil {
		return projectagent.Created{}, err
	}
	if writer == nil {
		return projectagent.Created{}, projectapplication.ErrUnavailable
	}
	request := projectapplication.CreateCharacterRequest{Name: input.Name, Definition: input.Definition, AudioResourceID: input.AudioResourceID, VoiceName: input.VoiceName}
	if input.Representations != nil {
		request.Representations = make([]projectapplication.CharacterRepresentationInput, len(input.Representations))
		for index, item := range input.Representations {
			request.Representations[index] = projectapplication.CharacterRepresentationInput{Role: item.Role, ResourceID: item.ResourceID, Metadata: item.Metadata}
		}
	}
	created, err := writer.CreateCharacter(userID, request)
	if err != nil {
		return projectagent.Created{}, err
	}
	raw, err := json.Marshal(created.Character)
	if err != nil {
		return projectagent.Created{}, err
	}
	var card projectagent.CharacterCardSummary
	if err := json.Unmarshal(raw, &card); err != nil {
		return projectagent.Created{}, err
	}
	return projectagent.Created{AssetID: created.Asset.ID, Character: card}, nil
}
func (mediaCharacterHost) VoiceSampleSupported(mime string) bool {
	return projectapplication.IsSupportedVoiceSampleMimeType(mime)
}
func (character *cloudAgentCharacter) definition() map[string]any {
	return mediaDecode[map[string]any](character.domain().Definition(), nil)
}
func (character *cloudAgentCharacter) read(precise bool) map[string]any {
	raw := character.domain().Read(precise)
	view := mediaDecode[map[string]any](raw, nil)
	if precise {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			panic(err)
		}
		view["representationRoles"] = mediaDecode[[]string](fields["representationRoles"], nil)
		view["representations"] = mediaDecode[[]map[string]any](fields["representations"], nil)
	}
	return view
}
func (character *cloudAgentCharacter) prompt() string { return character.domain().Prompt() }
func (character *cloudAgentCharacter) imageRepresentation() *projectapplication.CharacterRepresentationSummary {
	value := character.domain().ImageRepresentation()
	if value == nil {
		return nil
	}
	converted := projectapplication.CharacterRepresentationSummary(*value)
	return &converted
}

var cloudAgentCharacterNode = canvasruntime.CloudAgentCharacterNode

var cloudAgentCharacterText = projectagent.Text

func cloudAgentCharacterReferencePrompt(name string, definition map[string]any) string {
	return projectagent.ReferencePrompt(name, mediaJSON(definition))
}
func cloudAgentCharacterCreateSchema() map[string]any {
	return mediaDecode[map[string]any](projectagent.CreateSchema(), nil)
}
func cloudAgentResolveCharacter(repo *repository.Repository, userID, projectID string, node map[string]any) (*cloudAgentCharacter, error) {
	character, err := canvasruntime.ResolveMediaCharacter(repo, userID, mediaJSON(node), mediaCharacterHost{})
	if err != nil {
		return nil, err
	}
	return mediaDecode[*cloudAgentCharacter](json.Marshal(character)), nil
}
func cloudAgentCharacterImageReference(repo *repository.Repository, userID, nodeID string, character *cloudAgentCharacter) (map[string]any, error) {
	raw, err := projectagent.ImageReference(repo, userID, nodeID, character.domain())
	if err != nil {
		return nil, err
	}
	return mediaDecode[map[string]any](raw, nil), nil
}
func cloudAgentCharacterAudioReference(repo *repository.Repository, userID, nodeID string, character *cloudAgentCharacter) (map[string]any, error) {
	raw, err := projectagent.AudioReference(repo, userID, nodeID, character.domain())
	if err != nil {
		return nil, err
	}
	return mediaDecode[map[string]any](raw, nil), nil
}
func cloudAgentCharacterRepresentationView(representation projectapplication.CharacterRepresentationSummary) map[string]any {
	return mediaDecode[map[string]any](projectagent.RepresentationView(projectagent.CharacterRepresentationSummary(representation)), nil)
}
func cloudAgentMediaReference(repo *repository.Repository, userID, projectID string, node map[string]any) (map[string]any, string, error) {
	raw, field, err := canvasruntime.MediaReference(repo, userID, projectID, mediaJSON(node), mediaCharacterHost{})
	if err != nil {
		return nil, "", err
	}
	return mediaDecode[map[string]any](raw, nil), field, nil
}
func cloudAgentMediaCharacters(repo *repository.Repository, userID, projectID string, doc map[string]any, args cloudAgentMediaArgs) (map[string]*cloudAgentCharacter, error) {
	characters, err := canvasruntime.MediaCharacters(repo, userID, projectID, mediaJSON(doc), mediaDependencyArgs(args), mediaCharacterHost{})
	if err != nil {
		return nil, err
	}
	result := map[string]*cloudAgentCharacter{}
	for id, c := range characters {
		result[id] = mediaDecode[*cloudAgentCharacter](json.Marshal(c))
	}
	return result, nil
}
func prepareCloudAgentCharacterCreate(repo *repository.Repository, userID, canvasID string, call cloudAgentCall) (*cloudAgentCharacterCreatePlan, error) {
	raw, err := canvasruntime.PrepareMediaCharacterCreate(repo, userID, canvasID, call, mediaCharacterHost{})
	if err != nil {
		return nil, err
	}
	return mediaDecode[*cloudAgentCharacterCreatePlan](raw, nil), nil
}
func applyCloudAgentCharacterCreate(svc *Service, repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy platform.RuntimePolicySetting, recorder ...cloudAgentMutationRecorder) (any, error) {
	if svc == nil || svc.ProjectWriterForStore == nil || repo == nil {
		return nil, projectapplication.ErrUnavailable
	}
	host := mediaCharacterHost{writerForStore: svc.ProjectWriterForStore}
	raw, err := canvasruntime.ApplyMediaCharacterCreate(repo, userID, canvasID, call, canvasDocumentWriter{policy: policy}, host, recorder...)
	if err != nil {
		return nil, err
	}
	return mediaDecode[map[string]any](raw, nil), nil
}

func cloudAgentNodeUsageStatus(node map[string]any) string {
	return canvasruntime.MediaNodeUsageStatus(mediaJSON(node))
}
func cloudAgentNodeUsageView(node map[string]any) map[string]any {
	return mediaDecode[map[string]any](canvasruntime.MediaNodeUsageView(mediaJSON(node)), nil)
}

var cloudAgentMediaVersionRetryable = func(reason string) bool { return reason == "media_version_loading" }

func cloudAgentMediaVersionTargetIssue(repo *repository.Repository, userID, canvasID string, node map[string]any, args cloudAgentMediaArgs) (string, string) {
	return canvasruntime.MediaVersionTargetIssue(repo, userID, canvasID, mediaJSON(node), mediaDependencyArgs(args))
}
func cloudAgentMediaPreviewContext(plan *cloudAgentMediaPlan, doc map[string]any) {
	view := canvasruntime.MediaVersionPreview(canvasruntime.MediaPreviewInput{Intent: plan.Args.Intent, NodeID: plan.Args.NodeID}, mediaJSON(doc))
	if plan.Args.Intent != "new_version" {
		return
	}
	plan.CurrentTitle, plan.CurrentVersion = view.CurrentTitle, view.CurrentVersion
	plan.Consumers = append(plan.Consumers, view.Consumers...)
}

var cloudAgentMediaResultKey = canvasruntime.MediaResultKey

func emitCloudAgentMediaCompletion(repo *repository.Repository, run *model.CloudAgentExecution, state *cloudAgentRuntime, taskID, fallbackBefore string) error {
	return canvasruntime.EmitMediaCompletion(repo, run, canvasRuntimeContext(run.UserID, state), taskID, fallbackBefore)
}
func cloudAgentListAssets(repo *repository.Repository, userID string, call cloudAgentCall, allowed ...[]string) (any, error) {
	raw, err := canvasruntime.ListMediaAssets(repo, userID, call, allowed...)
	if err != nil {
		return nil, err
	}
	return mediaDecode[map[string]any](raw, nil), nil
}
func cloudAgentBoundAssetIDs(doc map[string]any) []string {
	return canvasruntime.BoundMediaAssetIDs(mediaJSON(doc))
}
func cloudAgentListScopedAssets(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall) (any, error) {
	scope := canvasruntime.MediaAssetScope{}
	if state != nil {
		scope.CanvasID = state.Request.CanvasID
		scope.Isolated = state.Context != nil
	}
	raw, err := canvasruntime.ListMediaScopedAssets(repo, userID, scope, call)
	if err != nil {
		return nil, err
	}
	return mediaDecode[map[string]any](raw, nil), nil
}
func prepareCloudAgentAssetBinding(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, isolated ...bool) (*cloudAgentCanvasMutationPlan, error) {
	plan, err := canvasruntime.PrepareMediaAssetBinding(repo, userID, canvasID, call, isolated...)
	if err != nil {
		return nil, err
	}
	doc, err := creationDocument(string(plan.Document))
	if err != nil {
		return nil, err
	}
	return &cloudAgentCanvasMutationPlan{Canvas: mediaDecode[*model.CanvasProject](plan.Canvas, nil), Document: doc, BeforeJSON: plan.BeforeJSON, BeforeSnapshotHash: plan.BeforeSnapshotHash, Preview: plan.Preview}, nil
}
func applyCloudAgentAssetBinding(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy platform.RuntimePolicySetting, recorder cloudAgentMutationRecorder, isolated ...bool) (any, error) {
	raw, err := canvasruntime.ApplyMediaAssetBinding(repo, userID, canvasID, call, canvasDocumentWriter{policy: policy}, recorder, isolated...)
	if err != nil {
		return nil, err
	}
	return mediaDecode[map[string]any](raw, nil), nil
}

func cloudAgentGenerationSpec(a cloudAgentMediaArgs, refs, resolvedConfig map[string]any) (contract.GenerationSpec, error) {
	raw, err := canvasruntime.GenerationSpec(canvasruntime.GenerationSpecInput{Mode: a.Mode, Prompt: a.Prompt, ChannelID: a.ChannelID, ChannelModelKey: a.ChannelModelKey, LogicalModelID: a.LogicalModelID, Size: a.Size, Quality: a.Quality, ImageResolution: a.ImageResolution, Duration: a.Duration, VideoGenerateAudio: a.VideoGenerateAudio, ReferenceNodeIDs: a.ReferenceNodeIDs, ReferenceTransientIDs: a.ReferenceTransientIDs, SourceNodeID: a.SourceNodeID, ResolvedBindings: a.ResolvedBindings}, mediaJSON(refs), mediaJSON(resolvedConfig))
	if err != nil {
		return contract.GenerationSpec{}, err
	}
	var spec contract.GenerationSpec
	err = json.Unmarshal(raw, &spec)
	return spec, err
}
func cloudAgentMediaApprovalPreview(plan *cloudAgentMediaPlan, modelName string) cloudAgentApprovalPreview {
	a := plan.Args
	return canvasruntime.MediaApprovalPreview(canvasruntime.MediaApprovalInput{Mode: a.Mode, Title: a.Title, NodeID: a.NodeID, Intent: a.Intent, ReferenceNodeIDs: a.ReferenceNodeIDs, Duration: a.Duration, Size: a.Size, Quality: a.Quality, VideoGenerateAudio: a.VideoGenerateAudio, CurrentTitle: plan.CurrentTitle, CurrentVersion: plan.CurrentVersion, Consumers: plan.Consumers}, modelName)
}

func cloudAgentReferenceDescriptor(node map[string]any) (cloudAgentNodeCapability, cloudAgentReferenceAdapter, error) {
	descriptor, known := cloudAgentNodeCapabilityForNode(node)
	if !known || !descriptor.Connection.CanReference || descriptor.InputKind == "" {
		return cloudAgentNodeCapability{}, cloudAgentReferenceAdapter{}, kernel.BadAuthRequest("该节点不能作为媒体参考资产")
	}
	adapter, supported := cloudAgentReferenceAdapters[descriptor.InputKind]
	if !supported {
		return cloudAgentNodeCapability{}, cloudAgentReferenceAdapter{}, kernel.BadAuthRequest("该节点的参考输入类型尚未接入媒体生成")
	}
	return descriptor, adapter, nil
}
