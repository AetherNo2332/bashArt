// Package document 拥有画布持久化边界上的纯变换：把已退役的展示类节点
// 合并成统一文本节点，并计算 Agent 撤销使用的快照哈希。
//
// 这里只处理文档自己的 nodes 数组。节点里的工具载荷、媒体元数据和未知插件节点
// 一律视为不透明，绝不递归当成画布节点解释。
package document

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// EmptyComparisonText 是空对比节点合并后的占位文案（与上游一致）。
const EmptyComparisonText = "图片对比已移到预览：选中两张图片后使用“对比图片”。"

// Canonicalize 把退役的展示类节点（markdown/html/svg/chart/compare）改成统一文本节点。
// 返回新文档与是否发生变化；未变化时原样返回输入。
func Canonicalize(raw []byte) ([]byte, bool, error) {
	doc, nodes, done, err := decodeCanonicalNodes(raw)
	if err != nil || done {
		return raw, false, err
	}
	titles := collectNodeTitles(nodes)
	var connections []map[string]json.RawMessage
	connectionsRead := false
	changed := false
	for _, node := range nodes {
		migrated, err := canonicalizeNode(node, titles, doc, &connections, &connectionsRead)
		if err != nil {
			return nil, false, err
		}
		changed = changed || migrated
	}
	if !changed {
		return raw, false, nil
	}
	doc["nodes"], _ = json.Marshal(nodes)
	// 这是浏览器缓存确认值，不是服务端内容哈希；合并后必须清掉。
	delete(doc, "remoteContentHash")
	encoded, err := json.Marshal(doc)
	return encoded, true, err
}

// decodeCanonicalNodes 做解析与提前返回判断。done 为 true 表示文档不需要处理。
func decodeCanonicalNodes(raw []byte) (map[string]json.RawMessage, []map[string]json.RawMessage, bool, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil, true, nil
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil || doc == nil {
		return nil, nil, false, fmt.Errorf("画布文档不是有效的 JSON 对象")
	}
	if len(doc["nodes"]) == 0 || bytes.Equal(bytes.TrimSpace(doc["nodes"]), []byte("null")) {
		return doc, nil, true, nil
	}
	var nodes []map[string]json.RawMessage
	if err := json.Unmarshal(doc["nodes"], &nodes); err != nil {
		return nil, nil, false, fmt.Errorf("画布 nodes 格式无效：%w", err)
	}
	for _, node := range nodes {
		if node == nil {
			return nil, nil, false, fmt.Errorf("画布 nodes 包含无效节点")
		}
	}
	return doc, nodes, false, nil
}

// collectNodeTitles 建立 id → 标题映射，供对比节点合成引用文案使用。
func collectNodeTitles(nodes []map[string]json.RawMessage) map[string]string {
	titles := make(map[string]string, len(nodes))
	for _, node := range nodes {
		if id := stringField(node["id"]); id != "" {
			titles[id] = stringField(node["title"])
		}
	}
	return titles
}

// textFormatFor 返回退役节点合并后的文本格式；ok 为 false 表示该节点不在迁移范围内。
func textFormatFor(kind string) (string, bool) {
	switch kind {
	case "markdown":
		return "markdown", true
	case "html", "svg", "chart", "compare":
		return "plain", true
	default:
		return "", false
	}
}

// canonicalizeNode 就地改写单个节点，返回是否发生了变化。
func canonicalizeNode(
	node map[string]json.RawMessage,
	titles map[string]string,
	doc map[string]json.RawMessage,
	connections *[]map[string]json.RawMessage,
	connectionsRead *bool,
) (bool, error) {
	kind := stringField(node["type"])
	format, retired := textFormatFor(kind)
	if !retired {
		return false, nil
	}
	metadata, err := decodeMetadata(node)
	if err != nil {
		return false, err
	}
	if kind == "compare" && emptyContent(metadata["content"]) {
		if !*connectionsRead {
			if err := readConnections(doc, connections); err != nil {
				return false, err
			}
			*connectionsRead = true
		}
		metadata["content"], _ = json.Marshal(compareReferenceContent(node, titles, *connections))
	}
	delete(metadata, "chartKind")
	metadata["textFormat"], _ = json.Marshal(format)
	node["metadata"], _ = json.Marshal(metadata)
	node["type"] = json.RawMessage(`"text"`)
	return true, nil
}

// decodeMetadata 读取节点的 metadata 对象，并校验 content 必须是字符串。
// content 不是字符串时报错而不是覆盖原文。
func decodeMetadata(node map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	metadata := map[string]json.RawMessage{}
	if value := bytes.TrimSpace(node["metadata"]); len(value) != 0 && !bytes.Equal(value, []byte("null")) {
		if err := json.Unmarshal(value, &metadata); err != nil || metadata == nil {
			return nil, fmt.Errorf("待迁移节点 %q 的 metadata 格式无效", stringField(node["id"]))
		}
	}
	if value := bytes.TrimSpace(metadata["content"]); len(value) != 0 && !bytes.Equal(value, []byte("null")) {
		var content string
		if err := json.Unmarshal(value, &content); err != nil {
			return nil, fmt.Errorf("待迁移节点 %q 的 content 不是字符串，未覆盖原文", stringField(node["id"]))
		}
	}
	return metadata, nil
}

func readConnections(doc map[string]json.RawMessage, connections *[]map[string]json.RawMessage) error {
	value := bytes.TrimSpace(doc["connections"])
	if len(value) == 0 || bytes.Equal(value, []byte("null")) {
		return nil
	}
	if err := json.Unmarshal(value, connections); err != nil {
		return fmt.Errorf("画布 connections 格式无效：%w", err)
	}
	return nil
}

// compareReferenceContent 把指向该对比节点的连线合成为「对比参考」正文。
// 有标题用标题，没有标题回落到节点 ID。
func compareReferenceContent(
	node map[string]json.RawMessage,
	titles map[string]string,
	connections []map[string]json.RawMessage,
) string {
	id := stringField(node["id"])
	lines := []string{}
	for _, edge := range connections {
		from := stringField(edge["fromNodeId"])
		if id == "" || stringField(edge["toNodeId"]) != id || from == "" {
			continue
		}
		title := titles[from]
		if title == "" {
			title = from
		}
		lines = append(lines, title+" @[node:"+from+"]")
	}
	if len(lines) == 0 {
		return EmptyComparisonText
	}
	return "对比参考：\n" + strings.Join(lines, "\n")
}

func stringField(raw json.RawMessage) string {
	var value string
	_ = json.Unmarshal(raw, &value)
	return value
}

func emptyContent(raw json.RawMessage) bool {
	value := bytes.TrimSpace(raw)
	return len(value) == 0 || bytes.Equal(value, []byte("null")) || bytes.Equal(value, []byte(`""`))
}

// SnapshotHash 是既有的 Agent 变更/撤销哈希契约：展示性时间戳与视口不参与，
// 但未知的业务字段必须参与。
func SnapshotHash(doc map[string]any) string {
	content := make(map[string]any, len(doc))
	for key, value := range doc {
		switch key {
		case "id", "viewport", "updatedAt", "revision", "createdAt":
			continue
		case "title", "projectId":
			if text, ok := value.(string); ok && strings.TrimSpace(text) == "" {
				continue
			}
		}
		content[key] = value
	}
	for _, key := range []string{"nodes", "connections"} {
		if value, exists := content[key]; !exists || value == nil {
			content[key] = []any{}
		}
	}
	content["nodes"] = nodesWithoutTimestamps(content["nodes"])
	encoded, _ := json.Marshal(content)
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func nodesWithoutTimestamps(value any) any {
	items, ok := value.([]any)
	if !ok {
		if typed, isMaps := value.([]map[string]any); isMaps {
			items = make([]any, len(typed))
			for index, node := range typed {
				items[index] = node
			}
		} else {
			return value
		}
	}
	projected := make([]any, len(items))
	for index, item := range items {
		node, isMap := item.(map[string]any)
		if !isMap {
			projected[index] = item
			continue
		}
		copied := make(map[string]any, len(node))
		for key, field := range node {
			if key != "createdAt" && key != "updatedAt" {
				copied[key] = field
			}
		}
		projected[index] = copied
	}
	return projected
}
