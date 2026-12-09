package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/platform"

	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/canvas/layout"
	"yingce/backend/internal/canvas/mediaversions"
	"yingce/backend/internal/canvas/references"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func canvasCommandHandleRead(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, services ...*Service) (any, error) {
	return canvasCommandHandleReadSnapshot(repo, userID, state, call, nil, services...)
}

// The observer receives the exact immutable document used to render the read.
// It must never reload the repository when recording delivered fields.
func canvasCommandHandleReadSnapshot(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, observe func(*canvasruntime.CanvasCommandFS, string), services ...*Service) (any, error) {
	var args struct {
		Command      string `json:"command"`
		SnapshotHash string `json:"snapshotHash"`
	}
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, canvasruntime.CloudAgentJSONArgumentError(err)
	}
	steps, err := canvasruntime.CanvasCommandCompile(args.Command)
	if err != nil {
		return nil, err
	}
	for _, step := range steps {
		if step.Sensitive() {
			return nil, canvasruntime.CanvasCommandError("command", "invalid_value", fmt.Sprintf("%s 是写命令，不能走只读通道；这是服务端分派缺陷，请报告", step.Name))
		}
	}
	canvas, _, doc, err := repo.CanvasDocumentMap(userID, state.Request.CanvasID)
	if err != nil {
		return nil, err
	}
	// 纵深防御：仓库已按 userID 取画布，这里再用画布域规则确认归属，空主体/跨用户 fail-closed。
	if err := agentadapter.AuthorizeCanvas(identity.Principal{ID: userID}, agentadapter.CanvasRef{CanvasID: canvas.ID, OwnerID: canvas.UserID}); err != nil {
		return nil, err
	}
	service := firstService(services...)
	var models *cloudAgentNodeModels
	if service != nil {
		models = newCloudAgentNodeModels(service, repo, userID)
	}
	fs, err := canvasruntime.NewCanvasCommandModelFS(state.Request.CanvasID, doc, canvas.Revision, models)
	if err != nil {
		return nil, err
	}
	outputs := make([]map[string]any, 0, len(steps))
	var combined strings.Builder
	runtime := canvasRuntimeContext(userID, state)
	for _, step := range steps {
		output, err := canvasruntime.CanvasCommandExecRead(repo, userID, &runtime, fs, step)
		if err != nil {
			return nil, err
		}
		outputs = append(outputs, map[string]any{"command": step.Name, "output": output})
		if combined.Len() > 0 {
			combined.WriteString("\n")
		}
		combined.WriteString(output)
	}
	text, _ := canvasruntime.CanvasCommandTruncate(combined.String(), 64<<10)
	if observe != nil {
		observe(fs, text)
	}
	return map[string]any{
		"canvasId": state.Request.CanvasID, "command": strings.TrimSpace(args.Command),
		"output": text, "steps": outputs, "snapshotHash": canvasruntime.CloudAgentCanvasHash(doc),
		"canvasRevision": canvas.Revision,
	}, nil
}

func firstService(services ...*Service) *Service {
	if len(services) > 0 {
		return services[0]
	}
	return nil
}

type canvasReadHost struct{}

var _ canvasruntime.ReadHost = canvasReadHost{}

func canvasReadAdapter() canvasruntime.ReadAdapter {
	return canvasruntime.ReadAdapter{Host: canvasReadHost{}}
}

func (canvasReadHost) CharacterView(repo *repository.Repository, userID, canvasID string, rawDoc, rawNode json.RawMessage, precise bool, view string) (json.RawMessage, error) {
	doc, node := canvasReadPortObject(rawDoc), canvasReadPortObject(rawNode)
	canvas, err := repo.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		return nil, err
	}
	character, err := cloudAgentResolveCharacter(repo, userID, canvas.ProjectID, node)
	if err != nil {
		return canvasReadPortJSON(map[string]any{"available": false, "issue": canvasruntime.CloudAgentSafeToolError(err)}), nil
	}
	result := character.read(precise && view != "catalog")
	if view == "references" {
		delete(result, "definition")
	}
	cloudAgentCharacterSourceCandidates(result, doc)
	if precise {
		_, imageErr := cloudAgentCharacterImageReference(repo, userID, stringValue(node["id"]), character)
		result["imageReference"] = map[string]any{"ready": imageErr == nil}
		if imageErr != nil {
			result["imageReference"].(map[string]any)["issue"] = canvasruntime.CloudAgentSafeToolError(imageErr)
		}
		_, audioErr := cloudAgentCharacterAudioReference(repo, userID, stringValue(node["id"]), character)
		result["audioReference"] = map[string]any{"ready": audioErr == nil}
		if audioErr != nil {
			result["audioReference"].(map[string]any)["issue"] = canvasruntime.CloudAgentSafeToolError(audioErr)
		}
	}
	return canvasReadPortJSON(result), nil
}

func (canvasReadHost) GenerationIssue(repo *repository.Repository, userID, canvasID string, rawNode json.RawMessage, nodeType, generationMode string) (string, string) {
	node := canvasReadPortObject(rawNode)
	reason, issue := cloudAgentMediaTargetIssue(node, nodeType)
	if mediaversions.Supported(generationMode) {
		return cloudAgentMediaVersionTargetIssue(repo, userID, canvasID, node,
			cloudAgentMediaArgs{Mode: generationMode, NodeID: stringValue(node["id"])})
	}
	return reason, issue
}

func (canvasReadHost) OutputReference(repo *repository.Repository, userID string, rawNode json.RawMessage) (json.RawMessage, error) {
	reference, _, err := cloudAgentReference(repo, userID, canvasReadPortObject(rawNode))
	if err != nil {
		return nil, err
	}
	return canvasReadPortJSON(reference), nil
}

func (canvasReadHost) ReferenceView(repo *repository.Repository, userID, canvasID string, doc, node json.RawMessage) json.RawMessage {
	return canvasReadPortJSON(cloudAgentNodeReferenceView(repo, userID, canvasID, canvasReadPortObject(doc), canvasReadPortObject(node)))
}

func (canvasReadHost) UsageView(node json.RawMessage) json.RawMessage {
	return canvasReadPortJSON(cloudAgentNodeUsageView(canvasReadPortObject(node)))
}

func canvasReadPortObject(raw json.RawMessage) map[string]any {
	var object map[string]any
	if err := json.Unmarshal(raw, &object); err != nil {
		panic(err)
	}
	return object
}

func canvasReadPortJSON(value any) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return raw
}

// Canvas metadata adapters encode once at the domain serialization boundary.
type canvasRuleWriter struct{ policy platform.RuntimePolicySetting }

func (writer canvasRuleWriter) SaveDocument(repo *repository.Repository, canvas *model.CanvasProject, raw json.RawMessage) error {
	return saveCloudAgentDocument(repo, canvas, canvasReadPortObject(raw), writer.policy)
}
func canvasRuleResult(raw json.RawMessage, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	var result any
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	return result, nil
}
func canvasRuleMust[T any](raw json.RawMessage, err error) T {
	if err != nil {
		panic(err)
	}
	var result T
	if err := json.Unmarshal(raw, &result); err != nil {
		panic(err)
	}
	return result
}

type cloudAgentCanvasMutationPlan struct {
	Args                           agentCanvasArgs
	Canvas                         *model.CanvasProject
	Document                       map[string]any
	BeforeJSON, BeforeSnapshotHash string
	Preview                        cloudAgentApprovalPreview
}

func canvasRulePlan(plan *canvasruntime.CanvasPlanSnapshot, err error) (*cloudAgentCanvasMutationPlan, error) {
	if err != nil {
		return nil, err
	}
	result := &cloudAgentCanvasMutationPlan{Canvas: plan.Canvas, Document: canvasReadPortObject(plan.Document), BeforeJSON: plan.BeforeJSON, BeforeSnapshotHash: plan.BeforeSnapshotHash, Preview: plan.Preview}
	if len(plan.Args) > 0 {
		if err := json.Unmarshal(plan.Args, &result.Args); err != nil {
			return nil, err
		}
	}
	return result, nil
}
func prepareCloudAgentCanvasMutation(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, contexts ...*cloudAgentCanvasWriteContext) (*cloudAgentCanvasMutationPlan, error) {
	return canvasRulePlan(canvasruntime.PrepareCanvasMutation(repo, userID, canvasID, call, contexts...))
}
func prepareCloudAgentDrawing(repo *repository.Repository, userID, canvasID string, call cloudAgentCall) (*cloudAgentCanvasMutationPlan, error) {
	return canvasRulePlan(canvasruntime.PrepareDrawing(repo, userID, canvasID, call))
}
func prepareCloudAgentBatchTableEdit(repo *repository.Repository, userID, canvasID string, call cloudAgentCall) (*cloudAgentCanvasMutationPlan, error) {
	return canvasRulePlan(canvasruntime.PrepareBatchTableEdit(repo, userID, canvasID, call))
}
func prepareCloudAgentArrangeNodes(repo *repository.Repository, userID, canvasID string, call cloudAgentCall) (*cloudAgentCanvasMutationPlan, error) {
	return canvasRulePlan(canvasruntime.PrepareArrangeNodes(repo, userID, canvasID, call))
}
func applyCloudAgentCanvasWithContext(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy platform.RuntimePolicySetting, writeCtx *cloudAgentCanvasWriteContext, recorder ...cloudAgentMutationRecorder) (any, error) {
	return canvasRuleResult(canvasruntime.ApplyCanvasWithContext(repo, userID, canvasID, call, canvasRuleWriter{policy}, writeCtx, recorder...))
}
func applyCloudAgentCanvasWithModels(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy platform.RuntimePolicySetting, models *cloudAgentNodeModels, recorder ...cloudAgentMutationRecorder) (any, error) {
	return applyCloudAgentCanvasWithContext(repo, userID, canvasID, call, policy, &cloudAgentCanvasWriteContext{Models: models}, recorder...)
}
func applyCloudAgentCanvas(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy platform.RuntimePolicySetting, recorder ...cloudAgentMutationRecorder) (any, error) {
	return applyCloudAgentCanvasWithModels(repo, userID, canvasID, call, policy, nil, recorder...)
}
func applyCloudAgentBatchTableMutation(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy platform.RuntimePolicySetting, recorder ...cloudAgentMutationRecorder) (any, error) {
	return canvasRuleResult(canvasruntime.ApplyBatchTableMutation(repo, userID, canvasID, call, canvasRuleWriter{policy}, recorder...))
}
func applyCloudAgentArrangeNodes(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy platform.RuntimePolicySetting, recorder ...cloudAgentMutationRecorder) (any, error) {
	return canvasRuleResult(canvasruntime.ApplyArrangeNodes(repo, userID, canvasID, call, canvasRuleWriter{policy}, recorder...))
}
func applyCloudAgentBuildBoard(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy platform.RuntimePolicySetting, recorder ...cloudAgentMutationRecorder) (any, error) {
	return canvasRuleResult(canvasruntime.ApplyBuildBoard(repo, userID, canvasID, call, canvasRuleWriter{policy}, recorder...))
}
func (canvasReadHost) ReferenceObservation(raw json.RawMessage) bool {
	cache, ok := decodeCloudAgentVisionCache(canvasReadPortObject(raw))
	return ok && !cache.Stale
}
func (canvasReadHost) ReferenceAvailability(repo *repository.Repository, userID, canvasID, mediaType string, raw json.RawMessage) (json.RawMessage, error) {
	node := canvasReadPortObject(raw)
	id := stringValue(node["id"])
	value := map[string]any{}
	if cloudAgentCharacterNode(node) {
		character, err := cloudAgentResolveCharacter(repo, userID, "", node)
		if err != nil {
			return nil, err
		}
		value["assetId"], value["versionId"], value["versionPolicy"] = character.AssetID, character.Card.VersionID, character.VersionPolicy
		value["version"], value["visualStatus"], value["voiceStatus"] = character.Card.Version, character.Card.VisualStatus, character.Card.VoiceStatus
		if mediaType == "audio" {
			_, err = cloudAgentCharacterAudioReference(repo, userID, id, character)
		} else {
			_, err = cloudAgentCharacterImageReference(repo, userID, id, character)
		}
		value["referenceReady"] = err == nil
		if err != nil {
			value["issue"] = cloudAgentSafeToolError(err)
		}
	} else {
		_, _, err := cloudAgentReference(repo, userID, node)
		value["referenceReady"] = err == nil
		if err != nil {
			value["issue"] = cloudAgentSafeToolError(err)
		}
	}
	return canvasReadPortJSON(value), nil
}

type cloudAgentCreativeAnchor = canvasruntime.CreativeAnchor
type cloudAgentReferenceAnchor = canvasruntime.ReferenceAnchor

const cloudAgentRuntimeReferenceAnchorVersion = 3

func cloudAgentCreativeAnchorForCanvas(repo *repository.Repository, userID string, canvas *model.CanvasProject, prompt string, inherited *cloudAgentCreativeAnchor) (cloudAgentCreativeAnchor, error) {
	return canvasruntime.CreativeAnchorForCanvas(repo, userID, canvas, prompt, inherited, canvasReadHost{})
}
func cloudAgentContentRead(repo *repository.Repository, userID, canvasID string, call cloudAgentCall) (any, error) {
	return canvasRuleResult(canvasruntime.ContentRead(repo, userID, canvasID, call, canvasReadHost{}))
}
func cloudAgentSearchNodes(repo *repository.Repository, userID, canvasID string, doc map[string]any, call cloudAgentCall) (any, error) {
	return canvasRuleResult(canvasruntime.SearchNodes(repo, userID, canvasID, canvasReadPortJSON(doc), call, canvasReadHost{}))
}
func cloudAgentNodeReferenceView(repo *repository.Repository, userID, canvasID string, doc, node map[string]any) map[string]any {
	return canvasRuleMust[map[string]any](canvasruntime.NodeReferenceView(repo, userID, canvasID, canvasReadPortJSON(doc), canvasReadPortJSON(node), canvasReadHost{}))
}

type cloudAgentReferenceReader struct {
	reader *canvasruntime.ReferenceReader
}

func newCloudAgentReferenceReader(repo *repository.Repository, userID, canvasID string, doc map[string]any) *cloudAgentReferenceReader {
	reader, err := canvasruntime.NewReferenceReader(repo, userID, canvasID, canvasReadPortJSON(doc), canvasReadHost{})
	if err != nil {
		panic(err)
	}
	return &cloudAgentReferenceReader{reader}
}
func (reader *cloudAgentReferenceReader) resolve(scope references.Scope) map[string]any {
	return canvasReadPortObject(reader.reader.Resolve(scope))
}
func cloudAgentStoryboardState(board map[string]any, offset int, mode cloudAgentProjectionMode, rows ...int) map[string]any {
	return canvasRuleMust[map[string]any](canvasruntime.StoryboardState(canvasReadPortJSON(board), offset, mode, rows...))
}
func cloudAgentConnectionComposer(script, row map[string]any, nodes []map[string]any, prompt string) string {
	value, err := canvasruntime.ConnectionComposer(canvasReadPortJSON(script), canvasReadPortJSON(row), canvasReadPortJSON(nodes), prompt)
	if err != nil {
		panic(err)
	}
	return value
}
func validateCloudAgentOwnedReferences(repo *repository.Repository, userID string, doc map[string]any) error {
	return canvasruntime.ValidateOwnedReferences(repo, userID, canvasReadPortJSON(doc))
}
func cloudAgentLayoutNodes(doc map[string]any) []layout.Node {
	value, err := canvasruntime.LayoutNodes(canvasReadPortJSON(doc))
	if err != nil {
		panic(err)
	}
	return value
}
func cloudAgentArrangeAddNodePosition(doc map[string]any, pending []layout.Node, op agentCanvasOp, hint *layout.Position) (layout.Position, bool) {
	value, ok, err := canvasruntime.ArrangeAddNodePosition(canvasReadPortJSON(doc), pending, canvasReadPortJSON(op), hint)
	if err != nil {
		panic(err)
	}
	return value, ok
}
func validateCloudAgentConnection(nodes []map[string]any, from, to string, existing ...[]map[string]any) error {
	var edges []map[string]any
	if len(existing) > 0 {
		edges = existing[0]
	}
	return canvasruntime.ValidateConnection(canvasReadPortJSON(nodes), from, to, canvasReadPortJSON(edges))
}
func batchTableNodeFromDocument(doc map[string]any, nodeID string) (map[string]any, map[string]any, []map[string]any, []map[string]any, error) {
	raw, err := canvasruntime.BatchTableNode(canvasReadPortJSON(doc), nodeID)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	var value struct {
		Node, Table   map[string]any
		Rows, Columns []map[string]any
	}
	if err = json.Unmarshal(raw, &value); err != nil {
		return nil, nil, nil, nil, err
	}
	return value.Node, value.Table, value.Rows, value.Columns, nil
}
func cloudAgentBatchTableReadResult(view any, nodeID string) (map[string]any, error) {
	raw, err := canvasruntime.BatchTableReadResult(canvasReadPortJSON(view), nodeID)
	if err != nil {
		return nil, err
	}
	return canvasReadPortObject(raw), nil
}
func cloudAgentBatchTablePatchSchema() map[string]any {
	return canvasReadPortObject(canvasruntime.BatchTablePatchSchema())
}
func cloudAgentNodeTypes() map[string]any { return canvasReadPortObject(canvasruntime.NodeTypes()) }
func cloudAgentNodeIndex(nodes []map[string]any, id string) int {
	index, err := canvasruntime.NodeIndex(canvasReadPortJSON(nodes), id)
	if err != nil {
		panic(err)
	}
	return index
}
func cloudAgentNodeMetadata(node map[string]any) map[string]any {
	meta, _ := node["metadata"].(map[string]any)
	if meta == nil {
		meta = map[string]any{}
		node["metadata"] = meta
	}
	return meta
}
func creationMaps(value any) []map[string]any {
	switch values := value.(type) {
	case []map[string]any:
		return values
	case []any:
		out := []map[string]any{}
		for _, entry := range values {
			if object, ok := entry.(map[string]any); ok {
				out = append(out, object)
			}
		}
		return out
	}
	return []map[string]any{}
}

type cloudAgentNodeCapability = capability.Descriptor

var canvasCapabilityRegistry = capability.BuiltinRegistry()

const cloudAgentCapabilitySetVersion = capability.SetVersion

var cloudAgentNodeCapabilityForType = canvasCapabilityRegistry.Resolve

func cloudAgentNodeCapabilityForNode(node map[string]any) (cloudAgentNodeCapability, bool) {
	meta, _ := node["metadata"].(map[string]any)
	return canvasCapabilityRegistry.ResolveNode(stringValue(node["type"]), stringValue(meta["workflowKind"]))
}

var cloudAgentNodeCapabilityForGenerationMode = canvasCapabilityRegistry.ResolveGenerationMode
var cloudAgentNodeTypeNames = canvasCapabilityRegistry.Types
var cloudAgentGenerationModeNames = canvasruntime.GenerationModeNames
var cloudAgentGenerationModeSupported = canvasruntime.GenerationModeSupported
var cloudAgentCapabilitySetHash = canvasruntime.CapabilitySetHash

type CloudAgentCapabilitySet = canvasruntime.CapabilitySet

var CloudAgentCapabilitySetInfo = canvasruntime.CapabilitySetInfo
var cloudAgentPreviewBuildBoard = canvasruntime.PreviewBuildBoard
var cloudAgentApprovalCallHash = canvasruntime.ApprovalCallHash
var cloudAgentLayoutLane = canvasruntime.LayoutLane
var cloudAgentAddedNodeSize = canvasruntime.AddedNodeSize
var cloudAgentSnapshotConflictError = canvasruntime.SnapshotConflictError
var cloudAgentSnapshotConflict = canvasruntime.SnapshotConflict
var cloudAgentMutationRecorderForRun = canvasruntime.MutationRecorderForRun
var recordCloudAgentCanvasMutation = canvasruntime.RecordCanvasMutation
var cloudAgentWriteCall = canvasruntime.WriteCall
var cloudAgentWrite = canvasruntime.WriteTool
var cloudAgentCanvasWriteTool = canvasruntime.CanvasWriteTool
var cloudAgentStrings = canvasruntime.CloudAgentStrings

type agentCanvasArgs = canvasruntime.CanvasArgs
type agentCanvasOp = canvasruntime.CanvasOp
type cloudAgentMutationInput = canvasruntime.Mutation
type cloudAgentMutationRecorder = canvasruntime.MutationRecorder
type cloudAgentApprovalPreview = agentadapter.MutationPreview
type cloudAgentApprovalPreviewItem = agentadapter.MutationPreviewItem

func cloudAgentSelectionAccess(repo *repository.Repository, userID string) (*logicalmodel.Access, error) {
	access, err := canvasruntime.SelectionAccess(repo, userID)
	if err != nil {
		return nil, err
	}
	snapshot := modelaccess.SelectionSnapshotAccess(access.UserID, access.Group, access.Admin, access.ChannelIDs)
	return &logicalmodel.Access{UserID: snapshot.UserID(), AllowsChannel: snapshot.AllowsChannel, Pricing: snapshot.Pricing}, nil
}

func cloudAgentModelReferenceLimits(mode string, config map[string]any) (map[string]int, error) {
	limit, err := canvasruntime.ModelReferenceLimit(mode, canvasReadPortJSON(config))
	if err != nil {
		return nil, err
	}
	values := map[string]int{}
	if mode == "image" {
		values["image"] = limit.Image
	}
	if mode == "video" {
		values["image"], values["video"], values["audio"] = limit.Image, limit.Video, limit.Audio
	}
	return values, nil
}
func agentModelRuntimeForStore(s *Service, repo *repository.Repository) (*logicalmodel.Runtime, error) {
	if s == nil || repo == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	if repo == s.repo && s.ModelRuntime != nil {
		return s.ModelRuntime, nil
	}
	if s.ModelRuntimeForStore == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	runtime, err := s.ModelRuntimeForStore(repo)
	if err != nil {
		return nil, err
	}
	if runtime == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	return runtime, nil
}

func agentSystemSnapshotAccess(repo *repository.Repository) (*logicalmodel.Access, error) {
	if repo == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	snapshot, err := modelaccess.SystemAccessFromStore(groupSnapshotStore{repo})
	if err != nil {
		return nil, err
	}
	return &logicalmodel.Access{AllowsChannel: snapshot.AllowsChannel, Pricing: snapshot.Pricing}, nil
}

type groupSnapshotStore struct{ *repository.Repository }

func (s groupSnapshotStore) User(id string) (*model.User, error) {
	user, err := s.Repository.User(id)
	if s.IsMissing(err) {
		return nil, modelaccess.ErrGroupNotFound
	}
	return user, err
}

func (s groupSnapshotStore) UserGroupByCode(code string) (*model.UserGroup, error) {
	group, err := s.Repository.UserGroupByCode(code)
	if s.IsMissing(err) {
		return nil, modelaccess.ErrGroupNotFound
	}
	return group, err
}

func cloudAgentConnectionReferenceLimits(repo *repository.Repository, services ...*Service) (map[string]map[string]int, error) {
	// 只读取连接容量上限，不做授权；放开渠道可见性，避免按用户分组漏掉已在画布上的模型。
	runtime, err := agentModelRuntimeForStore(firstService(services...), repo)
	if err != nil {
		return nil, err
	}
	access, err := agentSystemSnapshotAccess(repo)
	if err != nil {
		return nil, err
	}
	raw, err := runtime.PublicSystemChannelCatalogStateRaw(access, nil)
	if err != nil {
		return nil, err
	}
	catalog, err := logicalmodel.DecodeCatalogState(raw)
	if err != nil {
		return nil, err
	}
	limits := map[string]map[string]int{}
	for _, channel := range catalog.Channels {
		for _, m := range channel.Models {
			mode := analytics.NormalizeCapability(m.Capability)
			if !m.Available || mode != "image" && mode != "video" {
				continue
			}
			values, err := cloudAgentModelReferenceLimits(mode, m.CapabilityConfig)
			if err != nil {
				return nil, err
			}
			if limits[mode] == nil {
				limits[mode] = map[string]int{"image": 0, "video": 0, "audio": 0}
			}
			for kind, value := range values {
				if value > limits[mode][kind] {
					limits[mode][kind] = value
				}
			}
		}
	}
	return limits, nil
}
func validateCloudAgentConnectionCapacities(repo *repository.Repository, doc map[string]any, ops []agentCanvasOp, services ...*Service) error {
	targets := false
	for _, op := range ops {
		if op.Type == "connect_nodes" {
			targets = true
			break
		}
	}
	if !targets {
		return nil
	}
	limits, err := cloudAgentConnectionReferenceLimits(repo, services...)
	if err != nil {
		return err
	}
	values := []canvasruntime.ModeReferenceLimit{}
	for mode, counts := range limits {
		values = append(values, canvasruntime.ModeReferenceLimit{Mode: mode, Image: counts["image"], Video: counts["video"], Audio: counts["audio"]})
	}
	return canvasruntime.ValidateConnectionCapacities(canvasReadPortJSON(doc), canvasReadPortJSON(ops), values)
}
