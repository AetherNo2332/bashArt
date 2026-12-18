// Package submission 是泛化提交快照合同：任何业务域在把"一次生成意图"交给
// task 控制面之前，都先冻成这一份纯值快照（内容 + 设定 + ref1..N + fingerprint）。
//
// 本包无业务语义、无 IO、无状态：
//   - 出域结构体（含 JSON tag）禁止出现画布字段名（nodeId / slotId / canvasId /
//     scopeId / edge）：画布语义留在 modules/canvas，快照只表达泛化事实；
//   - 唯一真源是字段声明本身：Fingerprint 由 ComputeFingerprint 从规范化字节算出，
//     产出方调用 Freeze 冻结，task 只存不比（重放判定按存下的指纹比对）；
//   - ref1..N 必须是连续序号（Index 从 1 开始、严格递增、无空洞、不重复）。
package submission

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// RefKind 是一条 reference 的媒体类别。只声明泛化媒体词汇，不绑定任何业务域。
type RefKind string

const (
	// RefImage 是图片引用。
	RefImage RefKind = "image"
	// RefVideo 是视频引用。
	RefVideo RefKind = "video"
	// RefAudio 是音频引用。
	RefAudio RefKind = "audio"
	// RefText 是文本引用（内联文本或文本产出）。
	RefText RefKind = "text"
)

// Valid 报告 kind 是否是已声明的引用类别。
func (k RefKind) Valid() bool {
	switch k {
	case RefImage, RefVideo, RefAudio, RefText:
		return true
	}
	return false
}

// SettingKind 是一条设定的值形状。
type SettingKind string

const (
	// SettingString 是字符串设定。
	SettingString SettingKind = "string"
	// SettingNumber 是数字设定。
	SettingNumber SettingKind = "number"
	// SettingBool 是布尔设定。
	SettingBool SettingKind = "bool"
	// SettingEnum 是静态枚举设定（值放在 Enum）。
	SettingEnum SettingKind = "enum"
)

// Valid 报告 kind 是否是已声明的设定形状。
func (k SettingKind) Valid() bool {
	switch k {
	case SettingString, SettingNumber, SettingBool, SettingEnum:
		return true
	}
	return false
}

// Media 是一条引用归一后的具体媒体事实（快照层存事实，不存意图）。
type Media struct {
	// AssetID 是账号资产 id；文本引用为空。
	AssetID string `json:"assetId,omitempty"`
	// Version 是钉住的资产版本；文本引用为 0。
	Version int `json:"version,omitempty"`
	// URL 是可选的可读地址；不猜串、不自拼，缺省为空由消费方按 AssetID+Version 解析。
	URL string `json:"url,omitempty"`
	// Text 是文本引用的内联文本（图片 / 视频 / 音频引用为空）。
	Text string `json:"text,omitempty"`
}

// Ref 是一条 reference。Index 是 ref1..N 的序号（从 1 开始连续）。
type Ref struct {
	Index int     `json:"index"`
	Kind  RefKind `json:"kind"`
	Role  string  `json:"role,omitempty"`
	Media Media   `json:"media"`
	Label string  `json:"label,omitempty"`
}

// Setting 是一条有序设定。Key 唯一；按 Kind 只填对应的那个值字段。
type Setting struct {
	Key    string      `json:"key"`
	Kind   SettingKind `json:"kind"`
	String string      `json:"string,omitempty"`
	Number float64     `json:"number,omitempty"`
	Bool   bool        `json:"bool,omitempty"`
	Enum   string      `json:"enum,omitempty"`
}

// Value 把设定投影成通用标量值（task 的 options 映射用）。
func (s Setting) Value() any {
	switch s.Kind {
	case SettingNumber:
		return s.Number
	case SettingBool:
		return s.Bool
	case SettingEnum:
		return s.Enum
	default:
		return s.String
	}
}

// Settings 是有序设定表。顺序是提交事实的一部分（同内容不同顺序是不同的冻结体）。
type Settings struct {
	Values []Setting `json:"values,omitempty"`
}

// Get 按 key 取一条设定。
func (s Settings) Get(key string) (Setting, bool) {
	for _, v := range s.Values {
		if v.Key == key {
			return v, true
		}
	}
	return Setting{}, false
}

// PartKind 是 Content.Parts 的片段类别。
type PartKind string

const (
	// PartText 是一段普通文本。
	PartText PartKind = "text"
	// PartRef 是一个引用占位（RefIndex 指向 Refs 的 Index）。
	PartRef PartKind = "ref"
)

// Valid 报告片段类别是否已声明。
func (k PartKind) Valid() bool {
	switch k {
	case PartText, PartRef:
		return true
	}
	return false
}

// Part 是内容的一个片段：文本或引用占位。
type Part struct {
	Kind     PartKind `json:"kind"`
	Text     string   `json:"text,omitempty"`
	RefIndex int      `json:"refIndex,omitempty"`
}

// Content 是已归一的内容：Text 是渲染后的正文（引用占位已替换为别名），
// Parts 保留结构化边界（哪一段是文本、哪一段是第几个 ref）。
type Content struct {
	Text  string `json:"text"`
	Parts []Part `json:"parts,omitempty"`
}

// Submission 是泛化提交快照。字段顺序即规范化序列化顺序。
type Submission struct {
	// Kind 是提交的种类（形如 "<capability>.generate"），只作路由标签，不承载业务规则。
	Kind string `json:"kind"`
	// OwnerScope 是归属账号 id（由认证边界铸造的主体所有者，不在域内反推）。
	OwnerScope string `json:"ownerScope"`
	// Content 是已归一的正文与片段。
	Content Content `json:"content"`
	// Settings 是有序设定。
	Settings Settings `json:"settings,omitempty"`
	// Refs 是 ref1..N 归一后的具体事实，Index 连续且有序。
	Refs []Ref `json:"refs,omitempty"`
	// Fingerprint 是产出方冻结的指纹（见 ComputeFingerprint / Freeze）。
	Fingerprint string `json:"fingerprint"`
}

// ComputeFingerprint 计算快照的确定性指纹：对除 Fingerprint 外的语义字段做
// 规范化 JSON（key 排序、无多余空白、数字保留字面量语义）后取 SHA-256。
// 同一内容二次计算必须字节相同。
func ComputeFingerprint(s Submission) (string, error) {
	type semantic struct {
		Kind       string   `json:"kind"`
		OwnerScope string   `json:"ownerScope"`
		Content    Content  `json:"content"`
		Settings   Settings `json:"settings,omitempty"`
		Refs       []Ref    `json:"refs,omitempty"`
	}
	raw, err := json.Marshal(semantic{
		Kind: s.Kind, OwnerScope: s.OwnerScope, Content: s.Content,
		Settings: s.Settings, Refs: s.Refs,
	})
	if err != nil {
		return "", fmt.Errorf("submission: fingerprint encode failed: %w", err)
	}
	canonical, err := canonicalJSON(raw)
	if err != nil {
		return "", fmt.Errorf("submission: fingerprint canonicalize failed: %w", err)
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

// Freeze 校验快照并冻结 Fingerprint 字段，返回新的快照值。
func Freeze(s Submission) (Submission, error) {
	if err := Validate(s); err != nil {
		return Submission{}, err
	}
	fp, err := ComputeFingerprint(s)
	if err != nil {
		return Submission{}, err
	}
	s.Fingerprint = fp
	return s, nil
}

// Validate 校验快照的泛化不变量：
//   - Kind 非空、OwnerScope 非空；
//   - Part 类别合法，PartRef 的 RefIndex 必须命中 Refs；
//   - Refs 的 Index 从 1 起连续、严格递增，Kind 合法，同 Index 唯一；
//   - Settings 的 key 非空且唯一、Kind 合法；
//   - 已冻结的 Fingerprint 必须与计算值一致（防止产出方与内容漂移）。
func Validate(s Submission) error {
	if strings.TrimSpace(s.Kind) == "" {
		return fmt.Errorf("submission: kind is required")
	}
	if strings.TrimSpace(s.OwnerScope) == "" {
		return fmt.Errorf("submission: ownerScope is required")
	}
	if err := ValidateRefs(s.Refs); err != nil {
		return err
	}
	byIndex := make(map[int]struct{}, len(s.Refs))
	for _, r := range s.Refs {
		byIndex[r.Index] = struct{}{}
	}
	for i, p := range s.Content.Parts {
		if !p.Kind.Valid() {
			return fmt.Errorf("submission: content.parts[%d] has unknown kind %q", i, p.Kind)
		}
		if p.Kind == PartRef {
			if _, ok := byIndex[p.RefIndex]; !ok {
				return fmt.Errorf("submission: content.parts[%d] refers to missing ref %d", i, p.RefIndex)
			}
		}
	}
	seenSetting := make(map[string]struct{}, len(s.Settings.Values))
	for i, setting := range s.Settings.Values {
		if strings.TrimSpace(setting.Key) == "" {
			return fmt.Errorf("submission: settings.values[%d] key is required", i)
		}
		if !setting.Kind.Valid() {
			return fmt.Errorf("submission: settings.values[%d] (%s) has unknown kind %q", i, setting.Key, setting.Kind)
		}
		if _, dup := seenSetting[setting.Key]; dup {
			return fmt.Errorf("submission: settings key %q is duplicated", setting.Key)
		}
		seenSetting[setting.Key] = struct{}{}
	}
	if s.Fingerprint != "" {
		fp, err := ComputeFingerprint(s)
		if err != nil {
			return err
		}
		if s.Fingerprint != fp {
			return fmt.Errorf("submission: fingerprint does not match content")
		}
	}
	return nil
}

// ValidateRefs 校验 ref1..N 的连续性与条目合法性。
func ValidateRefs(refs []Ref) error {
	for i, r := range refs {
		if r.Index != i+1 {
			return fmt.Errorf("submission: refs[%d].index = %d, want %d (ref1..N must be contiguous)", i, r.Index, i+1)
		}
		if !r.Kind.Valid() {
			return fmt.Errorf("submission: refs[%d].kind %q is not declared", i, r.Kind)
		}
	}
	return nil
}

func canonicalJSON(raw []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, err
	}
	return json.Marshal(sortValue(value))
}

func sortValue(v any) any {
	switch typed := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for k := range typed {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make(map[string]any, len(typed))
		for _, k := range keys {
			out[k] = sortValue(typed[k])
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i := range typed {
			out[i] = sortValue(typed[i])
		}
		return out
	default:
		return v
	}
}
