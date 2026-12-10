package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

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
func applyCloudAgentCanvasWithContext(service *Host, repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy platform.RuntimePolicySetting, writeCtx *cloudAgentCanvasWriteContext, recorder ...cloudAgentMutationRecorder) (any, error) {
	return canvasRuleResult(canvasruntime.ApplyCanvasWithContext(repo, userID, canvasID, call, canvasRuleWriter{policy: policy, service: service}, writeCtx, recorder...))
}
func applyCloudAgentCanvasWithModels(service *Host, repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy platform.RuntimePolicySetting, models *cloudAgentNodeModels, recorder ...cloudAgentMutationRecorder) (any, error) {
	return applyCloudAgentCanvasWithContext(service, repo, userID, canvasID, call, policy, &cloudAgentCanvasWriteContext{Models: models}, recorder...)
}
func applyCloudAgentCanvas(service *Host, repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy platform.RuntimePolicySetting, recorder ...cloudAgentMutationRecorder) (any, error) {
	return applyCloudAgentCanvasWithModels(service, repo, userID, canvasID, call, policy, nil, recorder...)
}
func applyCloudAgentBatchTableMutation(service *Host, repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy platform.RuntimePolicySetting, recorder ...cloudAgentMutationRecorder) (any, error) {
	return canvasRuleResult(canvasruntime.ApplyBatchTableMutation(repo, userID, canvasID, call, canvasRuleWriter{policy: policy, service: service}, recorder...))
}
func applyCloudAgentArrangeNodes(service *Host, repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy platform.RuntimePolicySetting, recorder ...cloudAgentMutationRecorder) (any, error) {
	return canvasRuleLegacyArrangeResult(canvasruntime.ApplyArrangeNodes(repo, userID, canvasID, call, canvasRuleWriter{policy: policy, service: service}, recorder...))
}
func applyCloudAgentBuildBoard(service *Host, repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy platform.RuntimePolicySetting, recorder ...cloudAgentMutationRecorder) (any, error) {
	return canvasRuleResult(canvasruntime.ApplyBuildBoard(repo, userID, canvasID, call, canvasRuleWriter{policy: policy, service: service}, recorder...))
}
func cloudAgentStoryboardState(board map[string]any, offset int, mode cloudAgentProjectionMode, rows ...int) map[string]any {
	raw, err := canvasruntime.StoryboardState(canvasReadPortJSON(board), offset, mode, rows...)
	if err != nil {
		panic(err)
	}
	var value struct {
		VisibleColumns   []any            `json:"visibleColumns"`
		ReferenceNodeIDs []string         `json:"referenceNodeIds"`
		Rows             []map[string]any `json:"rows"`
		TotalRows        int              `json:"totalRows"`
		NextOffset       int              `json:"nextOffset"`
		HasMore          bool             `json:"hasMore"`
		RowIDSource      string           `json:"rowIdSource,omitempty"`
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		panic(err)
	}
	result := map[string]any{
		"visibleColumns": value.VisibleColumns, "referenceNodeIds": value.ReferenceNodeIDs,
		"rows": value.Rows, "totalRows": value.TotalRows, "nextOffset": value.NextOffset,
		"hasMore": value.HasMore,
	}
	if value.RowIDSource != "" {
		result["rowIdSource"] = value.RowIDSource
	}
	return result
}
func cloudAgentConnectionComposer(script, row map[string]any, nodes []map[string]any, prompt string) string {
	value, err := canvasruntime.ConnectionComposer(canvasReadPortJSON(script), canvasReadPortJSON(row), canvasReadPortJSON(nodes), prompt)
	if err != nil {
		panic(err)
	}
	return value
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
func cloudAgentNodeIndex(nodes []map[string]any, id string) int {
	index, err := canvasruntime.NodeIndex(canvasReadPortJSON(nodes), id)
	if err != nil {
		panic(err)
	}
	return index
}
func validateCloudAgentConnectionCapacities(repo *repository.Repository, doc map[string]any, ops []agentCanvasOp, services ...*Host) error {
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
func cloudAgentConnectionReferenceLimits(repo *repository.Repository, services ...*Host) (map[string]map[string]int, error) {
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
func agentModelRuntimeForStore(s *Host, repo *repository.Repository) (*logicalmodel.Runtime, error) {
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

type groupSnapshotStore struct{ *repository.Repository }

func canvasCommandHandleRead(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, services ...*Host) (any, error) {
	return cloudAgentReadCanvasCommand(repo, userID, state, call, services...)
}
