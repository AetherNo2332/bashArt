package mediaflow

import (
	"strings"
	"time"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/kernel"
)

func (r *Runtime) legacyMediaDocument(store DocumentStore, document Document, args Args, transient ...map[string]transientReference) (*Document, map[string]any, map[string]any, error) {
	doc, err := object(document.Raw)
	if err != nil {
		return nil, nil, nil, err
	}
	if err := r.checkDocumentFreshness(document, doc, args); err != nil {
		return nil, nil, nil, err
	}
	nodes, err := creationObjects(doc["nodes"])
	if err != nil {
		return nil, nil, nil, err
	}
	if err := r.checkDraftTarget(store, document, nodes, args); err != nil {
		return nil, nil, nil, err
	}
	if err := checkGraphAdmission(doc, nodes, args); err != nil {
		return nil, nil, nil, err
	}
	refs, err := r.resolveDocumentReferences(document, doc, nodes, args, transient...)
	if err != nil {
		return nil, nil, nil, err
	}
	return &document, doc, refs, nil
}
func (r *Runtime) checkDocumentFreshness(document Document, doc map[string]any, args Args) error {
	// Approval preparation and transactional admission share this gate, so undo
	// cannot restore a legacy canvas and revive the former edge-writing path.
	if err := validateCloudAgentReferenceMigration(doc); err != nil {
		return err
	}
	unchanged := args.SnapshotHash != "" && (cloudAgentCanvasHash(doc) == args.SnapshotHash || cloudAgentMediaContentHash(doc) == args.SnapshotHash)
	if args.Prepared != nil {
		dependency, err := r.deps.References.Dependency(document.UserID, document.CanvasID, document.Raw, args)
		if err != nil {
			return err
		}
		unchanged = dependency == args.Prepared.DependencyHash
	}
	if !unchanged {
		return canvasruntime.NewMediaAdmissionError("snapshot_conflict", args.NodeID, "", cpapp.CreationConflict("画布内容已变化，请重新读取画布并重新审批；未提交生成任务"))
	}
	return nil
}
func (r *Runtime) checkDraftTarget(store DocumentStore, document Document, nodes map[string]map[string]any, args Args) error {
	existing := nodes[args.NodeID]
	existingMeta, _ := existing["metadata"].(map[string]any)
	targetDescriptor, supported := cloudAgentNodeCapabilityForGenerationMode(args.Mode)
	if !supported {
		return kernel.BadAuthRequest("生成模式当前不受 Agent 支持")
	}
	if err := validateCloudAgentID(args.NodeID, "生成节点 ID", 80); err != nil {
		return err
	}
	if existing != nil {
		if err := r.checkExistingVersion(store, document, existing, args, targetDescriptor); err != nil {
			return err
		}
		if err := checkDraftOwner(store, document, existingMeta, args); err != nil {
			return err
		}
	}
	if args.Intent == "new_version" && existing == nil {
		return kernel.BadAuthRequest("新版本需要指定已有媒体节点")
	}
	if args.SourceNodeID != "" && nodes[args.SourceNodeID] == nil {
		return kernel.BadAuthRequest("来源镜头节点不在当前画布")
	}
	if source := nodes[args.SourceNodeID]; source != nil {
		descriptor, known := cloudAgentNodeCapabilityForNode(source)
		// 角色卡作为文本来源时只取其角色设定（由 cloudAgentMediaCharacters 校验非空）。
		if !known || !descriptor.Connection.CanSource || (descriptor.InputKind != "text" && descriptor.InputKind != "character") {
			return kernel.BadAuthRequest("sourceNodeId 仅接受可作为文本输入的节点；媒体资产请放入 referenceNodeIds，并将 sourceNodeId 留空，不要重复传入")
		}
	}
	return nil
}
func checkGraphAdmission(doc map[string]any, nodes map[string]map[string]any, args Args) error {
	existing := nodes[args.NodeID]
	targetDescriptor, _ := cloudAgentNodeCapabilityForGenerationMode(args.Mode)
	// Keep the media entry point subject to the same graph admission policy as
	// canvas_apply_ops. The old implementation only checked that references
	// existed, which allowed invalid edges (for example frame -> image) to be
	// smuggled in through generate_media.
	prospectiveConnections, err := cloudAgentMediaConnections(creationMaps(doc["connections"]), args)
	if err != nil {
		return err
	}
	target := existing
	if target == nil {
		target = map[string]any{"id": args.NodeID, "type": targetDescriptor.Type}
	}
	prospectiveNodes := make([]map[string]any, 0, len(nodes)+1)
	for _, node := range nodes {
		prospectiveNodes = append(prospectiveNodes, node)
	}
	if existing == nil {
		prospectiveNodes = append(prospectiveNodes, target)
	}
	prospectiveSources := append(append([]string{}, args.ReferenceNodeIDs...), args.SourceNodeID)
	prospectiveSeen := map[string]bool{}
	for _, sourceID := range prospectiveSources {
		if args.Intent == "new_version" && sourceID == args.NodeID {
			continue
		}
		if sourceID == "" || prospectiveSeen[sourceID] {
			continue
		}
		prospectiveSeen[sourceID] = true
		alreadyConnected := false
		for _, edge := range prospectiveConnections {
			if stringValue(edge["fromNodeId"]) == sourceID && stringValue(edge["toNodeId"]) == args.NodeID {
				alreadyConnected = true
				break
			}
		}
		if alreadyConnected {
			continue
		}
		if err := validateCloudAgentConnection(prospectiveNodes, sourceID, args.NodeID, prospectiveConnections); err != nil {
			return err
		}
		prospectiveConnections = append(prospectiveConnections, map[string]any{"fromNodeId": sourceID, "toNodeId": args.NodeID})
	}
	return nil
}
func (r *Runtime) resolveDocumentReferences(document Document, doc map[string]any, nodes map[string]map[string]any, args Args, transient ...map[string]transientReference) (map[string]any, error) {
	if args.Prepared != nil {
		refs, err := r.preparedReferences(document.UserID, args.Prepared)
		return refs, err
	}
	refs := map[string]any{}
	seen := map[string]bool{}
	for _, id := range args.ReferenceNodeIDs {
		if id == "" || seen[id] || nodes[id] == nil {
			return nil, kernel.BadAuthRequest("参考节点不存在或重复")
		}
		seen[id] = true
		ref, payloadField, e := r.reference(document.UserID, document.ProjectID, nodes[id])
		if e != nil {
			return nil, e
		}
		list, _ := refs[payloadField].([]any)
		refs[payloadField] = append(list, ref)
	}
	if len(args.ReferenceTransientIDs) > 0 && len(transient) > 0 {
		available := map[string]transientReference{}
		if len(transient) > 0 && transient[0] != nil {
			available = transient[0]
		}
		for _, id := range args.ReferenceTransientIDs {
			ref, ok := available[id]
			if !ok || !strings.HasPrefix(ref.MIMEType, "image/") || ref.ResourceID == "" || time.Now().After(ref.ExpiresAt) {
				return nil, kernel.BadAuthRequest("临时参考图不存在、类型不匹配或已过期，请重新渲染标注")
			}
			resolved, _, err := r.reference(document.UserID, document.ProjectID, map[string]any{"id": ref.ID, "type": "image", "title": ref.Name, "metadata": map[string]any{"storageKey": "resource:" + ref.ResourceID}})
			if err != nil {
				return nil, err
			}
			list, _ := refs["referenceImages"].([]any)
			refs["referenceImages"] = append(list, resolved)
		}
	}
	return refs, nil
}

func (r *Runtime) checkExistingVersion(store DocumentStore, document Document, existing map[string]any, args Args, targetDescriptor cloudAgentNodeCapability) error {
	existingMeta, _ := existing["metadata"].(map[string]any)
	if existing != nil {
		if aReason, aIssue := r.versionTargetIssue(store, document.UserID, document.CanvasID, existing, args); aReason != "" {
			original := stringValue(existingMeta["taskId"])
			if original == "" {
				original = stringValue(existingMeta["generationTaskId"])
			}
			return canvasruntime.NewMediaAdmissionError(aReason, args.NodeID, original, kernel.BadAuthRequest(aIssue))
		}
		if args.Intent != "new_version" {
			if reason, issue := cloudAgentMediaTargetIssue(existing, targetDescriptor.Type); reason != "" {
				return canvasruntime.NewMediaAdmissionError(reason, args.NodeID, "", kernel.BadAuthRequest(issue))
			}
		}
	}
	return nil
}
func checkDraftOwner(store DocumentStore, document Document, existingMeta map[string]any, args Args) error {

	if args.DraftRunID == "" {
		return kernel.BadAuthRequest("续用草稿缺少当前运行身份")
	}
	ownerID := stringValue(existingMeta["agentDraftRunId"])
	if args.Intent != "new_version" && ownerID != "" && ownerID != args.DraftRunID {
		owner, err := store.ReadOwnerRun(document.UserID, ownerID)
		if err != nil {
			return kernel.BadAuthRequest("无法确认草稿所属运行，请停止重试并检查原草稿")
		}
		if owner.CanvasID != document.CanvasID || !cloudAgentRunTerminal(owner.Status) || owner.CleanupPending {
			return kernel.BadAuthRequest("草稿仍由另一运行处理，请先完成或取消原运行；不要另建节点绕过审批")
		}
	}
	return nil
}
