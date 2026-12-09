package canvasruntime

import (
	"encoding/json"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const (
	// 目录只回答“画布上有哪些节点”。正文、提示词和结构化表留给 canvas_get_state 按页读取，
	// 否则几千个节点的 JSON 会在每一次模型调用里重复出现。
	cloudAgentCanvasSummaryMaxNodes = 120
	// 单条目录约百字节量级；预算只兜住异常长的 id / 标题，不再为正文预留 60KB。
	cloudAgentCanvasSummaryBudgetBytes = 24 << 10
)

func cloudAgentCanvasSummaryForRepo(repo *repository.Repository, canvas *model.CanvasProject, focusNodeIDs ...string) (string, error) {
	if canvas == nil {
		return "", BadAuthRequest("服务端画布内容无法解析，请先重新同步")
	}
	raw, err := repo.CanvasDocumentJSON(canvas)
	if err != nil {
		return "", BadAuthRequest("服务端画布内容无法解析，请先重新同步")
	}
	return cloudAgentCanvasSummaryFromRaw(canvas.Title, raw, focusNodeIDs...)
}

func cloudAgentCanvasSummaryFromRaw(title string, raw []byte, focusNodeIDs ...string) (string, error) {
	var payload cloudAgentSummaryPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", BadAuthRequest("服务端画布内容无法解析，请先重新同步")
	}
	focus := make(map[string]bool, len(focusNodeIDs))
	for _, id := range focusNodeIDs {
		focus[id] = true
	}
	selectedFocus := make(map[string]bool, len(focus))
	for id := range focus {
		selectedFocus[id] = true
	}
	if err := cloudAgentSummaryExpandFocus(payload, focus); err != nil {
		return "", err
	}
	candidates := make([]struct {
		ID       string `json:"id"`
		Type     string `json:"type"`
		Title    string `json:"title"`
		Metadata struct {
			WorkflowKind     string `json:"workflowKind"`
			CharacterAssetID string `json:"characterAssetId"`
		} `json:"metadata"`
	}, 0, len(payload.Nodes))
	if len(focus) > 0 {
		// Always retain explicitly selected nodes before neighbors when a highly
		// connected node would otherwise exceed the bounded catalog.
		for _, node := range payload.Nodes {
			if selectedFocus[node.ID] {
				candidates = append(candidates, node)
			}
		}
		for _, node := range payload.Nodes {
			if focus[node.ID] && !selectedFocus[node.ID] {
				candidates = append(candidates, node)
			}
		}
	} else {
		candidates = payload.Nodes
	}
	nodes, err := cloudAgentSummaryNodes(candidates)
	if err != nil {
		return "", err
	}
	summary := map[string]any{
		"kind": "node_catalog", "title": truncateRunes(title, 240),
		"totalNodes": len(payload.Nodes), "includedNodes": len(nodes), "nodes": nodes,
		"read": "目录不含正文。用 canvas_get_state 按页读取；nodeIds 精读单节点，focusNodeIds+depth 读取关联子图，结构化节点用对应 read 工具。",
	}
	if len(focus) > 0 {
		selected := append([]string(nil), focusNodeIDs...)
		neighborCount := 0
		for _, node := range nodes {
			if !selectedFocus[stringValue(node["id"])] {
				neighborCount++
			}
		}
		summary["selection"] = map[string]any{"focusNodeIds": selected, "includedNeighbors": neighborCount, "nextReadDepth": 1}
	} else if omitted := len(payload.Nodes) - len(nodes); omitted > 0 {
		summary["omittedNodes"] = omitted
	}
	data, err := json.Marshal(summary)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

type cloudAgentSummaryPayload struct {
	Nodes []struct {
		ID       string `json:"id"`
		Type     string `json:"type"`
		Title    string `json:"title"`
		Metadata struct {
			WorkflowKind     string `json:"workflowKind"`
			CharacterAssetID string `json:"characterAssetId"`
		} `json:"metadata"`
	} `json:"nodes"`
	Connections []struct {
		FromNodeID string `json:"fromNodeId"`
		ToNodeID   string `json:"toNodeId"`
	} `json:"connections"`
}

func cloudAgentSummaryNodes(candidates []struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Title    string `json:"title"`
	Metadata struct {
		WorkflowKind     string `json:"workflowKind"`
		CharacterAssetID string `json:"characterAssetId"`
	} `json:"metadata"`
}) ([]map[string]any, error) {
	nodes := make([]map[string]any, 0)
	for index, node := range candidates {
		if index >= cloudAgentCanvasSummaryMaxNodes {
			break
		}
		item := map[string]any{"id": truncateRunes(node.ID, 100), "type": truncateRunes(node.Type, 40), "title": truncateRunes(node.Title, 80)}
		if node.Type == "text" && node.Metadata.WorkflowKind == "character" {
			item["kind"] = "character"
		}
		if _, known := canvasCapabilityRegistry.ResolveNode(node.Type, node.Metadata.WorkflowKind); !known {
			item["agentSupported"] = false
		}
		nodes = append(nodes, item)
		encoded, err := json.Marshal(nodes)
		if err != nil {
			return nil, err
		}
		if len(encoded) > cloudAgentCanvasSummaryBudgetBytes {
			nodes = nodes[:len(nodes)-1]
			break
		}
	}
	return nodes, nil
}

func cloudAgentSummaryExpandFocus(payload cloudAgentSummaryPayload, focus map[string]bool) error {
	known := make(map[string]bool, len(payload.Nodes))
	for _, node := range payload.Nodes {
		known[node.ID] = true
	}
	if len(focus) > 0 {
		for id := range focus {
			if !known[id] {
				return BadAuthRequest("画布焦点节点已不存在，请重新选择后发送")
			}
		}
		// The initial catalog follows the actual canvas selection instead of
		// injecting an unrelated global node list. Include one graph hop so the
		// model can identify the local working set before requesting node bodies.
		adjacent := make(map[string]bool, len(focus))
		for _, edge := range payload.Connections {
			if focus[edge.FromNodeID] && known[edge.ToNodeID] {
				adjacent[edge.ToNodeID] = true
			}
			if focus[edge.ToNodeID] && known[edge.FromNodeID] {
				adjacent[edge.FromNodeID] = true
			}
		}
		for id := range adjacent {
			focus[id] = true
		}
	}
	return nil
}
