package bootstrap

import (
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/canvas/contract"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	projectagent "yingce/backend/internal/project/agentadapter"
	projectapplication "yingce/backend/internal/project/application"
	"yingce/backend/internal/repository"
)

func cloudAgentVideoOperation(operations []string, defaultOperation string, images, videos, audios int) string {
	return generation.SelectVideoOperation(operations, defaultOperation, images, videos, audios)
}
func cloudAgentVideoCatalogMatches(intent *logicalmodel.Intent, operations []string, defaultOperation string) bool {
	if intent == nil {
		return true
	}
	return runops.VideoCatalogMatches(runops.VideoOperationInput{Mode: intent.Capability, Images: intent.Inputs["image"], Videos: intent.Inputs["video"], Audios: intent.Inputs["audio"]}, operations, defaultOperation)
}
func (s *Host) resolveCloudAgentMediaOperation(a cloudAgentMediaArgs, refs map[string]any) (string, error) {
	input := runops.VideoOperationInput{Mode: a.Mode, LogicalModelID: a.LogicalModelID, ChannelID: a.ChannelID, ModelKey: a.ChannelModelKey, HasStartFrame: a.VideoStartFrameNodeID != "", HasEndFrame: a.VideoEndFrameNodeID != "", Images: lenAnySlice(refs["referenceImages"]), Videos: lenAnySlice(refs["referenceVideos"]), Audios: lenAnySlice(refs["referenceAudios"])}
	if input.Mode != "video" || input.HasStartFrame || input.HasEndFrame {
		return runops.ResolveMediaOperation(nil, input)
	}
	if s == nil || s.AgentCanvasNodeHosts == nil {
		return "", runops.ErrUnavailable
	}
	host, _, err := s.AgentCanvasNodeHosts(s.repo, "")
	if err != nil {
		return "", err
	}
	reader, ok := host.(runops.VideoProfileReader)
	if !ok || reader == nil {
		return "", runops.ErrUnavailable
	}
	return runops.ResolveMediaOperation(reader, input)
}
func cloudAgentResolveCharacter(repo *repository.Repository, userID, projectID string, node map[string]any) (*cloudAgentCharacter, error) {
	character, err := canvasruntime.ResolveMediaCharacter(repo, userID, mediaJSON(node), projectagent.CharacterReadHost{})
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(character)
	if err != nil {
		return nil, err
	}
	var result *cloudAgentCharacter
	err = json.Unmarshal(raw, &result)
	return result, err
}

func cloudAgentCharacterImageReference(repo *repository.Repository, userID, nodeID string, character *cloudAgentCharacter) (map[string]any, error) {
	raw, err := projectagent.ImageReference(repo, userID, nodeID, character.domain())
	if err != nil {
		return nil, err
	}
	var result map[string]any
	err = json.Unmarshal(raw, &result)
	return result, err
}

func cloudAgentCharacterAudioReference(repo *repository.Repository, userID, nodeID string, character *cloudAgentCharacter) (map[string]any, error) {
	raw, err := projectagent.AudioReference(repo, userID, nodeID, character.domain())
	if err != nil {
		return nil, err
	}
	var result map[string]any
	err = json.Unmarshal(raw, &result)
	return result, err
}

func prepareCloudAgentCharacterCreate(repo *repository.Repository, userID, canvasID string, call cloudAgentCall) (*cloudAgentCharacterCreatePlan, error) {
	raw, err := canvasruntime.PrepareMediaCharacterCreate(repo, userID, canvasID, call, projectagent.CharacterReadHost{})
	if err != nil {
		return nil, err
	}
	var result *cloudAgentCharacterCreatePlan
	err = json.Unmarshal(raw, &result)
	return result, err
}

func cloudAgentListAssets(repo *repository.Repository, userID string, call cloudAgentCall, allowed ...[]string) (any, error) {
	raw, err := canvasruntime.ListMediaAssets(repo, userID, call, allowed...)
	if err != nil {
		return nil, err
	}
	var result map[string]any
	err = json.Unmarshal(raw, &result)
	return result, err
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
	var canvas *model.CanvasProject
	if err := json.Unmarshal(plan.Canvas, &canvas); err != nil {
		return nil, err
	}
	return &cloudAgentCanvasMutationPlan{Canvas: canvas, Document: doc, BeforeJSON: plan.BeforeJSON, BeforeSnapshotHash: plan.BeforeSnapshotHash, Preview: plan.Preview}, nil
}

func applyCloudAgentAssetBinding(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy platform.RuntimePolicySetting, recorder cloudAgentMutationRecorder, isolated ...bool) (any, error) {
	return (*Host)(nil).applyCloudAgentAssetBinding(repo, userID, canvasID, call, policy, recorder, isolated...)
}
func cloudAgentGenerationSettings(a cloudAgentMediaArgs, refs, resolvedConfig map[string]any) (contract.GenerationSettings, error) {
	raw, err := canvasruntime.GenerationSettings(canvasruntime.GenerationSettingsInput{Mode: a.Mode, Prompt: a.Prompt, ChannelID: a.ChannelID, ChannelModelKey: a.ChannelModelKey, LogicalModelID: a.LogicalModelID, Size: a.Size, Quality: a.Quality, ImageResolution: a.ImageResolution, Duration: a.Duration, VideoGenerateAudio: a.VideoGenerateAudio, ReferenceNodeIDs: a.ReferenceNodeIDs, ReferenceTransientIDs: a.ReferenceTransientIDs, SourceNodeID: a.SourceNodeID, ResolvedBindings: a.ResolvedBindings}, mediaJSON(refs), mediaJSON(resolvedConfig))
	if err != nil {
		return contract.GenerationSettings{}, err
	}
	var spec contract.GenerationSettings
	err = json.Unmarshal(raw, &spec)
	return spec, err
}

type cloudAgentReferenceAdapter = mediaflow.ReferenceAdapter

func cloudAgentReferenceDescriptor(node map[string]any) (cloudAgentNodeCapability, cloudAgentReferenceAdapter, error) {
	raw, err := json.Marshal(node)
	if err != nil {
		return cloudAgentNodeCapability{}, cloudAgentReferenceAdapter{}, err
	}
	descriptor, adapter, err := mediaflow.ReferenceDescriptor(raw)
	if err != nil {
		return cloudAgentNodeCapability{}, adapter, err
	}
	var result cloudAgentNodeCapability
	err = json.Unmarshal(descriptor, &result)
	return result, adapter, err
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

func cloudAgentDirectorPreviewReceipt(preview *cloudAgentDirectorPreview, status string) map[string]any {
	return canvasReadPortObject(runops.DirectorReceipt(preview, status))
}

type cloudAgentDirectorArgs = canvasruntime.DirectorArgs

var cloudAgentDirectorPreviewTimeout = canvasruntime.DirectorPreviewTimeout
var cloudAgentDirectorDecode = canvasruntime.DirectorDecode
var cloudAgentDirectorRepairError = canvasruntime.DirectorRepairError

func cloudAgentDirectorResolveScene(doc map[string]any, args cloudAgentDirectorArgs) (map[string]any, string, error) {
	raw, nodeID, err := canvasruntime.DirectorResolveScene(canvasReadPortJSON(doc), args)
	if err != nil {
		return nil, "", err
	}
	if string(raw) == "null" {
		return nil, nodeID, nil
	}
	return canvasReadPortObject(raw), nodeID, nil
}
func cloudAgentDirectorRead(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, services ...*Host) (any, error) {
	owner, err := agentDirectorCanvas(firstService(services...), repo)
	if err != nil {
		return nil, err
	}
	return canvasRuleLegacyResult(owner.Read(userID, canvasID, call))
}
func prepareCloudAgentDirectorMutation(repo *repository.Repository, userID, canvasID, runID string, call cloudAgentCall, services ...*Host) (*cloudAgentDirectorPlan, error) {
	owner, err := agentDirectorCanvas(firstService(services...), repo)
	if err != nil {
		return nil, err
	}
	return owner.Plan(userID, canvasID, runID, call)
}

var cloudAgentDirectorApprovalPreview = canvasruntime.DirectorApprovalPreview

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

var cloudAgentMediaResultKey = canvasruntime.MediaResultKey

func emitCloudAgentMediaCompletion(repo *repository.Repository, run *model.CloudAgentExecution, state *cloudAgentRuntime, taskID, fallbackBefore string) error {
	return canvasruntime.EmitMediaCompletion(repo, run, canvasRuntimeContext(run.UserID, state), taskID, fallbackBefore)
}

func cloudAgentBoundAssetIDs(doc map[string]any) []string {
	return canvasruntime.BoundMediaAssetIDs(mediaJSON(doc))
}

func applyCloudAgentDirectorMutation(repo *repository.Repository, userID, canvasID, runID string, call cloudAgentCall, policy platform.RuntimePolicySetting, recorder cloudAgentMutationRecorder, services ...*Host) (*cloudAgentDirectorPlan, any, error) {
	return firstService(services...).applyCloudAgentDirectorMutation(repo, userID, canvasID, runID, call, policy, recorder)
}

const (
	cloudAgentDirectorPreviewDefault   = canvasruntime.DirectorPreviewDefault
	cloudAgentDirectorPreviewMax       = canvasruntime.DirectorPreviewMax
	cloudAgentDirectorViewportReason   = canvasruntime.DirectorViewportReason
	cloudAgentDirectorPreviewNotFound  = canvasruntime.DirectorPreviewNotFound
	cloudAgentDirectorPreviewErrorMax  = canvasruntime.DirectorPreviewErrorMax
	cloudAgentDirectorPreviewWaitKind  = canvasruntime.DirectorPreviewWaitKind
	cloudAgentDirectorPreviewWaitLabel = canvasruntime.DirectorPreviewWaitLabel
)
