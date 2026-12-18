// Package slot 拥有参考/关联槽位的值模型与严格解析。
//
// 槽位只有 Kind / Label / Role / Source 四个字段，不带任何生成参数；本包只做
// 形状与词表解析，不做跨节点判定（那是 constraint 引擎的职责）。
// 本包零 IO、无状态、无构造实例：纯值 + 纯函数，只依赖标准库。
package slot

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

// SourceType 是槽位来源类别。
type SourceType string

const (
	// SourceNode 引用同一画布内的节点。
	SourceNode SourceType = "node"
	// SourceAsset 引用账号资产（钉住版本）。
	SourceAsset SourceType = "asset"
	// SourceLiteral 内联文本（仅允许用于 Kind=text 槽位）。
	SourceLiteral SourceType = "literal"
	// SourceEmpty 源已失效（节点被删等）：不携带额外来源字段。
	SourceEmpty SourceType = "empty"
)

// KindText 是文本槽位 Kind（literal 源只允许用于该 Kind）。
const KindText = "text"

// 槽位 Kind 词表；scope 槽位已禁止实现，不在词表内。
var slotKinds = map[string]struct{}{
	"media.image": {},
	"media.video": {},
	"media.audio": {},
	"character":   {},
	"text":        {},
}

// Source 是槽位来源。一个槽位只有一个来源；按 Type 取用对应身份字段。
type Source struct {
	// Type 是来源类别：node / asset / literal / empty。
	Type SourceType
	// NodeID 仅 node：引用节点的 id。
	NodeID string
	// AssetID 仅 asset：账号资产 id。
	AssetID string
	// AssetVersion 仅 asset：钉住的资产版本。
	AssetVersion int
	// Literal 仅 literal：内联文本。
	Literal string
}

// Slot 是一个参考/关联槽位。
type Slot struct {
	// Kind 是槽位类别（media.image / media.video / media.audio / character / text）。
	Kind string
	// Label 是槽位别名（提示词 @ 指向它）；可空。
	Label string
	// Role 是角色（"" / first_frame / last_frame / start_frame / style）；可空。
	Role string
	// Source 是槽位来源。
	Source Source
}

// 槽位对象允许出现的键（其余键一律拒绝：槽位不带生成参数）。
var slotKeys = map[string]struct{}{
	"kind": {}, "label": {}, "role": {}, "source": {},
}

// 来源对象允许出现的键。
var sourceKeys = map[string]struct{}{
	"type": {}, "nodeId": {}, "assetId": {}, "assetVersion": {}, "literal": {},
}

// ParseSlots 解析 references 字段值：槽位 map（槽位 ID → 槽位）。
// 非对象、null、未知字段、非法来源形状一律报错。
func ParseSlots(raw json.RawMessage) (map[string]Slot, error) {
	entries, err := decodeObject(raw)
	if err != nil {
		return nil, err
	}
	out := make(map[string]Slot, len(entries))
	for id, entry := range entries {
		s, err := ParseSlot(entry)
		if err != nil {
			return nil, fmt.Errorf("槽位 %q: %w", id, err)
		}
		out[id] = s
	}
	return out, nil
}

// ParseSlot 解析单个槽位对象。
func ParseSlot(raw json.RawMessage) (Slot, error) {
	fields, err := decodeObject(raw)
	if err != nil {
		return Slot{}, err
	}
	for key := range fields {
		if _, ok := slotKeys[key]; !ok {
			return Slot{}, fmt.Errorf("槽位含未知字段 %q（槽位只有 kind/label/role/source，不带生成参数）", key)
		}
	}

	kind, err := requireString(fields, "kind", true)
	if err != nil {
		return Slot{}, err
	}
	if _, ok := slotKinds[kind]; !ok {
		return Slot{}, fmt.Errorf("非法槽位 Kind %q（scope 槽位已禁止）", kind)
	}
	label, err := requireString(fields, "label", false)
	if err != nil {
		return Slot{}, err
	}
	role, err := requireString(fields, "role", false)
	if err != nil {
		return Slot{}, err
	}

	sourceRaw, ok := fields["source"]
	if !ok {
		return Slot{}, fmt.Errorf("槽位缺少 source")
	}
	src, err := parseSource(sourceRaw)
	if err != nil {
		return Slot{}, err
	}
	return Slot{Kind: kind, Label: label, Role: role, Source: src}, nil
}

// parseSource 严格解析来源对象。
func parseSource(raw json.RawMessage) (Source, error) {
	fields, err := decodeObject(raw)
	if err != nil {
		return Source{}, fmt.Errorf("source: %w", err)
	}
	for key := range fields {
		if _, ok := sourceKeys[key]; !ok {
			return Source{}, fmt.Errorf("source 含未知字段 %q", key)
		}
	}

	typeRaw, ok := fields["type"]
	if !ok {
		return Source{}, fmt.Errorf("source 缺少 type")
	}
	var typeStr string
	if err := json.Unmarshal(typeRaw, &typeStr); err != nil {
		return Source{}, fmt.Errorf("source.type 必须是字符串: %w", err)
	}
	src := Source{Type: SourceType(typeStr)}

	nodeID, _ := requireString(fields, "nodeId", false)
	assetID, _ := requireString(fields, "assetId", false)
	literal, _ := requireString(fields, "literal", false)
	assetVersion, err := optionalInt(fields, "assetVersion")
	if err != nil {
		return Source{}, err
	}

	switch src.Type {
	case SourceNode:
		if nodeID == "" {
			return Source{}, fmt.Errorf("node 来源必须带 nodeId")
		}
		if assetID != "" || assetVersion != 0 || literal != "" {
			return Source{}, fmt.Errorf("node 来源不得携带 assetId/assetVersion/literal")
		}
		src.NodeID = nodeID
	case SourceAsset:
		if assetID == "" {
			return Source{}, fmt.Errorf("asset 来源必须带 assetId")
		}
		if assetVersion <= 0 {
			return Source{}, fmt.Errorf("asset 来源必须带正的 assetVersion")
		}
		if nodeID != "" || literal != "" {
			return Source{}, fmt.Errorf("asset 来源不得携带 nodeId/literal")
		}
		src.AssetID = assetID
		src.AssetVersion = assetVersion
	case SourceLiteral:
		if literal == "" {
			return Source{}, fmt.Errorf("literal 来源必须带 literal 文本")
		}
		if nodeID != "" || assetID != "" || assetVersion != 0 {
			return Source{}, fmt.Errorf("literal 来源不得携带 nodeId/assetId/assetVersion")
		}
		src.Literal = literal
	case SourceEmpty:
		if nodeID != "" || assetID != "" || assetVersion != 0 || literal != "" {
			return Source{}, fmt.Errorf("empty 来源不得携带额外来源字段")
		}
	default:
		return Source{}, fmt.Errorf("非法来源类型 %q", src.Type)
	}
	return src, nil
}

// decodeObject 把 raw 解成对象 map；null / 数组 / 标量一律拒绝。
func decodeObject(raw json.RawMessage) (map[string]json.RawMessage, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("缺少值")
	}
	var head any
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&head); err != nil {
		return nil, fmt.Errorf("不是合法 JSON: %w", err)
	}
	var tail any
	if err := dec.Decode(&tail); err != io.EOF {
		return nil, fmt.Errorf("尾随垃圾: %w", err)
	}
	if head == nil {
		return nil, fmt.Errorf("不接受 null")
	}
	entries := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("必须是对象: %w", err)
	}
	return entries, nil
}

// requireString 取可选字符串字段；missingOK 控制缺键是否报错。
func requireString(fields map[string]json.RawMessage, key string, required bool) (string, error) {
	raw, ok := fields[key]
	if !ok {
		if required {
			return "", fmt.Errorf("缺少 %q", key)
		}
		return "", nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", fmt.Errorf("%q 必须是字符串: %w", key, err)
	}
	return s, nil
}

// optionalInt 取可选数字字段；缺键返回 0。
func optionalInt(fields map[string]json.RawMessage, key string) (int, error) {
	raw, ok := fields[key]
	if !ok {
		return 0, nil
	}
	var n int
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, fmt.Errorf("%q 必须是数字: %w", key, err)
	}
	return n, nil
}
