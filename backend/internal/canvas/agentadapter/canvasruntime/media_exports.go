package canvasruntime

import (
	"encoding/json"
	"errors"
	"yingce/backend/internal/canvas/layout"
	"yingce/backend/internal/model"
	projectagent "yingce/backend/internal/project/agentadapter"
	"yingce/backend/internal/repository"
)

func saveMediaDocument(writer DocumentWriter, repo *repository.Repository, canvas *model.CanvasProject, doc map[string]any) error {
	if writer == nil {
		return errors.New("media document writer is not configured")
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	return writer.SaveDocument(repo, canvas, raw)
}
func mediaFindLayoutNode(nodes []layout.Node, id string) (layout.Node, bool) {
	for _, node := range nodes {
		if node.ID == id {
			return node, true
		}
	}
	return layout.Node{}, false
}

func PrepareMediaAssetBinding(repo *repository.Repository, userID, canvasID string, call Call, isolated ...bool) (*MediaAssetPlan, error) {
	plan, err := prepareCloudAgentAssetBinding(repo, userID, canvasID, call, isolated...)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(plan.Document)
	if err != nil {
		return nil, err
	}
	return &MediaAssetPlan{Canvas: mediaRaw(plan.Canvas), Document: raw, BeforeJSON: plan.BeforeJSON, BeforeSnapshotHash: plan.BeforeSnapshotHash, Preview: plan.Preview}, nil
}

var (
	MediaResultKey      = cloudAgentMediaResultKey
	EmitMediaCompletion = emitCloudAgentMediaCompletion

	MediaResourceSignature = cloudAgentResourceSignature
	MediaResolvedHash      = cloudAgentResolvedMediaHash
	MediaQuoteHash         = cloudAgentQuoteHash
)

func PinPreparedMedia[R any, S any, I any](repo *repository.Repository, userID, runID, approvalID string, prepared *PreparedMedia[R, S, I]) error {
	return pinCloudAgentPreparedMedia(repo, userID, runID, approvalID, prepared)
}

func mediaRaw(value any) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return raw
}
func mediaObject(raw json.RawMessage) map[string]any {
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		panic(err)
	}
	return value
}
func mediaNodes(raw json.RawMessage) []map[string]any {
	var value []map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		panic(err)
	}
	return value
}
func mediaOperation(raw json.RawMessage) CanvasOp {
	var value CanvasOp
	if err := json.Unmarshal(raw, &value); err != nil {
		panic(err)
	}
	return value
}
func MediaDependencyHash(raw json.RawMessage, args MediaDependencyInput) (string, error) {
	return cloudAgentMediaDependencyHash(mediaObject(raw), args)
}
func ScopedMediaDependency(repo *repository.Repository, userID, canvasID string, raw json.RawMessage, args MediaDependencyInput) (string, error) {
	return scopedCloudAgentMediaDependency(repo, userID, canvasID, mediaObject(raw), args)
}
func PreparedMediaReferences[R any, S any, I any](repo *repository.Repository, userID string, prepared *PreparedMedia[R, S, I]) (json.RawMessage, error) {
	refs, err := cloudAgentPreparedReferences(repo, userID, prepared)
	if err != nil {
		return nil, err
	}
	return mediaRaw(refs), nil
}
func ValidatePreparedMediaAdmission[R any, S any, I any](repo *repository.Repository, userID string, prepared *PreparedMedia[R, S, I], task *model.Task, order *model.BillingOrder, raw json.RawMessage, args MediaDependencyInput, host MediaCharacterHost) error {
	return validateCloudAgentPreparedAdmission(repo, userID, prepared, task, order, mediaObject(raw), args, host)
}
func ResolveMediaCharacter(repo *repository.Repository, userID string, raw json.RawMessage, host MediaCharacterHost) (*projectagent.Character, error) {
	return projectagent.Resolve(repo, userID, mediaRaw(cloudAgentNodeMetadata(mediaObject(raw))), host)
}
func ListMediaScopedAssets(repo *repository.Repository, userID string, scope MediaAssetScope, call Call) (json.RawMessage, error) {
	value, err := cloudAgentListScopedAssets(repo, userID, scope, call)
	if err != nil {
		return nil, err
	}
	return mediaRaw(value), nil
}
func ListMediaAssets(repo *repository.Repository, userID string, call Call, allowed ...[]string) (json.RawMessage, error) {
	value, err := cloudAgentListAssets(repo, userID, call, allowed...)
	if err != nil {
		return nil, err
	}
	return mediaRaw(value), nil
}
func BoundMediaAssetIDs(raw json.RawMessage) []string {
	return cloudAgentBoundAssetIDs(mediaObject(raw))
}
func ApplyMediaAssetBinding(repo *repository.Repository, userID, canvasID string, call Call, writer DocumentWriter, recorder MutationRecorder, isolated ...bool) (json.RawMessage, error) {
	value, err := applyCloudAgentAssetBinding(repo, userID, canvasID, call, writer, recorder, isolated...)
	if err != nil {
		return nil, err
	}
	return mediaRaw(value), nil
}
func MediaNodeUsageStatus(raw json.RawMessage) string {
	return cloudAgentNodeUsageStatus(mediaObject(raw))
}
func MediaNodeUsageView(raw json.RawMessage) json.RawMessage {
	return mediaRaw(cloudAgentNodeUsageView(mediaObject(raw)))
}
func MediaVersionTargetIssue(repo *repository.Repository, userID, canvasID string, raw json.RawMessage, args MediaDependencyInput) (string, string) {
	return cloudAgentMediaVersionTargetIssue(repo, userID, canvasID, mediaObject(raw), args)
}
func MediaVersionPreview(input MediaPreviewInput, raw json.RawMessage) MediaPreview {
	return cloudAgentMediaPreviewContext(input, mediaObject(raw))
}
func MediaCharacterSourceCandidates(view, doc json.RawMessage) json.RawMessage {
	value := mediaObject(view)
	cloudAgentCharacterSourceCandidates(value, mediaObject(doc))
	return mediaRaw(value)
}
func MediaReference(repo *repository.Repository, userID, projectID string, raw json.RawMessage, host MediaCharacterHost) (json.RawMessage, string, error) {
	value, field, err := cloudAgentMediaReference(repo, userID, projectID, mediaObject(raw), host)
	if err != nil {
		return nil, "", err
	}
	return mediaRaw(value), field, nil
}
func MediaCharacters(repo *repository.Repository, userID, projectID string, raw json.RawMessage, args MediaDependencyInput, host MediaCharacterHost) (map[string]*projectagent.Character, error) {
	return cloudAgentMediaCharacters(repo, userID, projectID, mediaObject(raw), args, host)
}
func PrepareMediaCharacterCreate(repo *repository.Repository, userID, canvasID string, call Call, host MediaCharacterHost) (json.RawMessage, error) {
	value, err := prepareCloudAgentCharacterCreate(repo, userID, canvasID, call, host)
	if err != nil {
		return nil, err
	}
	return mediaRaw(value), nil
}
func ApplyMediaCharacterCreate(repo *repository.Repository, userID, canvasID string, call Call, writer DocumentWriter, host MediaCharacterHost, recorder ...MutationRecorder) (json.RawMessage, error) {
	value, err := applyCloudAgentCharacterCreate(repo, userID, canvasID, call, writer, host, recorder...)
	if err != nil {
		return nil, err
	}
	return mediaRaw(value), nil
}
func MediaPlainReference(repo *repository.Repository, userID string, raw json.RawMessage) (json.RawMessage, string, error) {
	value, field, err := cloudAgentReference(repo, userID, mediaObject(raw))
	if err != nil {
		return nil, "", err
	}
	return mediaRaw(value), field, nil
}
func MediaTargetIssue(raw json.RawMessage, nodeType string) (string, string) {
	return cloudAgentMediaTargetIssue(mediaObject(raw), nodeType)
}
func MediaConnections(raw json.RawMessage, args MediaDependencyInput) json.RawMessage {
	return mediaRaw(cloudAgentMediaConnections(mediaNodes(raw), args))
}
