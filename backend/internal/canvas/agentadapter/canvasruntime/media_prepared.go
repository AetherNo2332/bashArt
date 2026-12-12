package canvasruntime

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"yingce/backend/internal/canvas/contract"
	"yingce/backend/internal/canvas/mediaversions"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	projectagent "yingce/backend/internal/project/agentadapter"
	"yingce/backend/internal/repository"
)

func cloudAgentMediaDependencyHash(doc map[string]any, args MediaDependencyInput) (string, error) {
	nodes, err := creationObjects(doc["nodes"])
	if err != nil {
		return "", err
	}
	projectionNode := func(node map[string]any) (map[string]any, error) {
		metadata, _ := node["metadata"].(map[string]any)
		input, err := contract.NodeGenerationProjection(metadata)
		if err != nil {
			return nil, BadAuthRequest("生成依赖字段无效：" + err.Error())
		}
		return input, nil
	}
	resourceProjection := func(metadata map[string]any) map[string]any {
		resource := map[string]any{}
		for _, key := range []string{"storageKey", "assetId", "resourceId", "generationTaskId", "outputReference", "status", "mimeType", "naturalWidth", "naturalHeight", "width", "height", "durationMs", "etag", "characterAssetId", "characterVersionId", "characterVersionPolicy"} {
			if value, exists := metadata[key]; exists {
				resource[key] = value
			}
		}
		return resource
	}
	target := nodes[args.NodeID]
	var targetInput any
	if target != nil {
		input, err := projectionNode(target)
		if err != nil {
			return "", err
		}
		metadata, _ := target["metadata"].(map[string]any)
		for _, key := range []string{"locked", "taskId", "generationTaskId", "agentDraftRunId", "status", "currentMediaVersionId"} {
			input[key] = metadata[key]
		}
		targetInput = map[string]any{"id": target["id"], "type": target["type"], "locked": target["locked"], "input": input, "resource": resourceProjection(metadata)}
	}
	bindings := make([]any, 0, len(args.ReferenceNodeIDs))
	for _, id := range args.ReferenceNodeIDs {
		node := nodes[id]
		binding := map[string]any{"id": id, "exists": node != nil}
		if node != nil {
			input, err := projectionNode(node)
			if err != nil {
				return "", err
			}
			metadata, _ := node["metadata"].(map[string]any)
			binding["type"] = node["type"]
			binding["input"] = input
			binding["resource"] = resourceProjection(metadata)
		}
		bindings = append(bindings, binding)
	}
	var source any
	if args.SourceNodeID != "" {
		node := nodes[args.SourceNodeID]
		metadata, _ := node["metadata"].(map[string]any)
		source = map[string]any{"id": args.SourceNodeID, "type": node["type"], "content": metadata["content"], "prompt": metadata["prompt"], "characterAssetId": metadata["characterAssetId"], "characterVersionId": metadata["characterVersionId"], "characterVersionPolicy": metadata["characterVersionPolicy"]}
	}
	edges := []any{}
	for _, edge := range creationMaps(doc["connections"]) {
		if stringValue(edge["toNodeId"]) == args.NodeID {
			edges = append(edges, map[string]any{"fromNodeId": edge["fromNodeId"], "toNodeId": edge["toNodeId"], "fromPort": edge["fromPort"], "toPort": edge["toPort"], "role": edge["role"]})
		}
	}
	var storyboard any
	if args.StoryboardNodeID != "" {
		boardNode := nodes[args.StoryboardNodeID]
		metadata, _ := boardNode["metadata"].(map[string]any)
		board, _ := metadata["storyboard"].(map[string]any)
		var row any
		for _, r := range creationMaps(board["rows"]) {
			if stringValue(r["id"]) == args.StoryboardRowID {
				row = r
			}
		}
		storyboard = map[string]any{"nodeId": args.StoryboardNodeID, "rowId": args.StoryboardRowID, "mode": args.Mode, "row": row, "referenceNodeIds": board["referenceNodeIds"], "videoInputMode": metadata["storyboardVideoInputMode"]}
	}
	return creationHash(map[string]any{"version": 4, "intent": args.Intent, "target": targetInput, "bindings": bindings, "source": source, "edges": edges, "storyboard": storyboard}), nil
}
func scopedCloudAgentMediaDependency(repo *repository.Repository, userID, canvasID string, doc map[string]any, args MediaDependencyInput) (string, error) {
	dependency, err := cloudAgentMediaDependencyHash(doc, args)
	if err != nil || args.Intent != "new_version" {
		return dependency, err
	}
	scope, err := mediaversions.ScopeForNode(repo, userID, canvasID, args.NodeID)
	if errors.Is(err, mediaversions.ErrScopeNotInitialized) {
		scope, err = mediaversions.Scope{OwnerID: userID, CanvasID: canvasID, NodeID: args.NodeID}, nil
	}
	if err != nil {
		return "", creationConflict("目标节点生命周期已变化，请重新准备并批准")
	}
	return creationHash(map[string]any{"dependency": dependency, "scope": scope, "outputOwners": mediaversions.OutputOwners(creationMaps(doc["nodes"]), args.NodeID)}), nil
}
func cloudAgentResourceSignature(resource *model.Resource) string {
	return creationHash(map[string]any{"id": resource.ID, "userId": resource.UserID, "provider": resource.Provider, "endpoint": resource.Endpoint, "bucket": resource.Bucket, "objectKey": resource.ObjectKey, "storageSettingId": resource.StorageSettingID, "etag": resource.ETag, "size": resource.Size, "mimeType": resource.MimeType, "width": resource.Width, "height": resource.Height, "durationMs": resource.DurationMs})
}
func cloudAgentPreparedReferences[R any, S any, I any](repo *repository.Repository, userID string, prepared *PreparedMedia[R, S, I]) (map[string]any, error) {
	refs := map[string]any{}
	for _, field := range []string{"referenceImages", "referenceVideos", "referenceAudios"} {
		items := []any{}
		for _, ref := range creationMaps(mediaPreparedInput(prepared.Input)[field]) {
			id := strings.TrimPrefix(stringValue(ref["storageKey"]), "resource:")
			resource, err := repo.ResourceForUser(userID, id)
			if err != nil || resource.Status != model.ResourceStatusReady || prepared.ResourceSignatures[id] != cloudAgentResourceSignature(resource) {
				return nil, creationConflict("已批准的参考资源已失效或不再属于当前用户，请重新准备生成；未提交任务")
			}
			copy := map[string]any{}
			for key, value := range ref {
				copy[key] = value
			}
			items = append(items, copy)
		}
		if len(items) > 0 {
			refs[field] = items
		}
	}
	return refs, nil
}
func cloudAgentResolvedMediaHash(task *model.Task) (string, error) {
	var input map[string]any
	if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
		return "", err
	}
	config, _ := input["config"].(map[string]any)
	public := map[string]any{}
	for _, key := range []string{"channelId", "channelModelKey", "providerModelKey", "priceTierId", "model", "apiFormat", "interfaceType", "capabilityConfig", "size", "quality", "transparentBackground", "count", "videoSeconds", "vquality", "videoGenerateAudio", "videoWatermark", "audioVoice", "audioFormat", "audioSpeed", "audioInstructions"} {
		if value, exists := config[key]; exists {
			public[key] = value
		}
	}
	return creationHash(map[string]any{"mode": input["mode"], "prompt": input["prompt"], "config": public, "referenceImages": input["referenceImages"], "referenceVideos": input["referenceVideos"], "referenceAudios": input["referenceAudios"], "operation": task.Operation, "logicalModelId": task.LogicalModelID, "logicalModelRevisionId": task.LogicalModelRevisionID, "channelModelId": task.ChannelModelID}), nil
}
func cloudAgentQuoteHash(order *model.BillingOrder) string {
	if order == nil {
		return creationHash(nil)
	}
	quote := map[string]any{"amount": order.AmountMicrocredits, "billingMode": order.BillingMode, "priceVersion": order.PriceVersion, "priceTierId": order.PriceTierID, "priceTierVersion": order.PriceTierVersion, "quantity": order.Quantity, "unitPrice": order.UnitPriceMicrocredits, "inputTokenPrice": order.InputTokenPriceMicrocredits, "outputTokenPrice": order.OutputTokenPriceMicrocredits, "cachedTokenPrice": order.CachedTokenPriceMicrocredits, "multiplier": order.MultiplierBasisPoints}
	// 分时规则只在存在时参与哈希：跨时段后候选单价变化会让审批失效，没有规则的旧报价哈希保持不变。
	if order.TokenPriceRulesJSON != "" {
		quote["tokenPriceRules"] = order.TokenPriceRulesJSON
	}
	return creationHash(quote)
}
func pinCloudAgentPreparedMedia[R any, S any, I any](repo *repository.Repository, userID, runID, approvalID string, prepared *PreparedMedia[R, S, I]) error {
	ids := make([]string, 0, len(prepared.ResourceSignatures))
	for id := range prepared.ResourceSignatures {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return repo.UpsertCloudAgentResourceLeases(userID, runID, approvalID, ids, prepared.Quote.ExpiresAt)
}
func validateCloudAgentPreparedAdmission[R any, S any, I any](repo *repository.Repository, userID string, prepared *PreparedMedia[R, S, I], task *model.Task, order *model.BillingOrder, doc map[string]any, args MediaDependencyInput, host MediaCharacterHost) error {
	if prepared == nil || prepared.Version != 1 || prepared.Hash == "" || time.Now().After(prepared.Quote.ExpiresAt) {
		return creationConflict("生成报价已过期，请刷新报价并重新批准；未提交任务")
	}
	dependency, err := scopedCloudAgentMediaDependency(repo, userID, task.ProjectID, doc, args)
	if err != nil {
		return err
	}
	if dependency != prepared.DependencyHash {
		return creationConflict("画布生成依赖已变化，请重新准备并批准；未提交任务")
	}
	if len(prepared.CharacterVersions) > 0 {
		_, err := repo.CanvasProjectForUser(userID, task.ProjectID)
		if err != nil {
			return err
		}
		nodes, err := creationObjects(doc["nodes"])
		if err != nil {
			return err
		}
		for id, versionID := range prepared.CharacterVersions {
			node := nodes[id]
			if node == nil || !cloudAgentCharacterNode(node) {
				return creationConflict("角色卡已变化，请重新准备并批准；未提交任务")
			}
			character, err := projectagent.Resolve(repo, userID, mediaRaw(cloudAgentNodeMetadata(node)), host)
			if err != nil || character.Card.VersionID != versionID {
				return creationConflict("角色卡版本已变化，请重新准备并批准；未提交任务")
			}
		}
	}
	hash, err := cloudAgentResolvedMediaHash(task)
	if err != nil {
		return err
	}
	if hash != prepared.ResolvedHash || cloudAgentQuoteHash(order) != prepared.QuoteHash {
		return creationConflict("模型规格或价格已变化，请刷新报价并重新批准；未提交任务")
	}
	if _, err := cloudAgentPreparedReferences(repo, userID, prepared); err != nil {
		return err
	}
	return nil
}
func PrepareMediaApproval[R any, S any, I any](repo *repository.Repository, userID string, raw json.RawMessage, args MediaDependencyInput, input I, task *model.Task, order *model.BillingOrder, route *R, selection *S) (*PreparedMedia[R, S, I], error) {
	doc := mediaObject(raw)
	dependency, err := scopedCloudAgentMediaDependency(repo, userID, task.ProjectID, doc, args)
	if err != nil {
		return nil, err
	}
	resolved, err := cloudAgentResolvedMediaHash(task)
	if err != nil {
		return nil, err
	}
	prepared := &PreparedMedia[R, S, I]{Version: 1, GenerationID: kernel.NewID(), DependencyHash: dependency, ResolvedHash: resolved, QuoteHash: cloudAgentQuoteHash(order), PinnedRoute: route, Input: input, ResourceSignatures: map[string]string{}, Quote: MediaQuote{ID: kernel.NewID(), ExpiresAt: time.Now().UTC().Add(MediaQuoteLifetime)}}
	prepared.Selection = selection
	prepared.CharacterVersions = args.CharacterVersions
	if order != nil {
		prepared.Quote.AmountMicrocredits, prepared.Quote.BillingMode = order.AmountMicrocredits, order.BillingMode
		prepared.Quote.PriceVersion, prepared.Quote.PriceTierID, prepared.Quote.PriceTierVersion = order.PriceVersion, order.PriceTierID, order.PriceTierVersion
	}
	for _, field := range []string{"referenceImages", "referenceVideos", "referenceAudios"} {
		for _, ref := range creationMaps(mediaPreparedInput(input)[field]) {
			key := stringValue(ref["storageKey"])
			if !strings.HasPrefix(key, "resource:") {
				return nil, BadAuthRequest("生成引用必须先保存到资源库")
			}
			id := strings.TrimPrefix(key, "resource:")
			resource, err := repo.ResourceForUser(userID, id)
			if err != nil || resource.Status != model.ResourceStatusReady {
				return nil, BadAuthRequest("参考资源已失效")
			}
			prepared.ResourceSignatures[id] = cloudAgentResourceSignature(resource)
		}
	}
	prepared.Hash = creationHash(prepared)
	return prepared, nil
}

func mediaPreparedInput[I any](input I) map[string]any { return any(input).(map[string]any) }
