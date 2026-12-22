package slot

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"bashart/backend/modules/canvas/node"
)

// kindTextConsumerType 用来钉住 KindText 的导出面：它必须仍是**未类型化**的
// 字符串常量（消费方按符号取值，类型与取值不随词表归位而改变）。
type kindTextConsumerType string

var _ kindTextConsumerType = KindText

func TestParseSlot_Valid(t *testing.T) {
	cases := map[string]struct {
		raw  string
		want Slot
	}{
		"node 源": {
			`{"kind":"media.image","label":"底图","role":"","source":{"type":"node","nodeId":"n1"}}`,
			Slot{Kind: "media.image", Label: "底图", Role: "", Source: Source{Type: SourceNode, NodeID: "n1"}},
		},
		"asset 源": {
			`{"kind":"character","source":{"type":"asset","assetId":"a1","assetVersion":3}}`,
			Slot{Kind: "character", Source: Source{Type: SourceAsset, AssetID: "a1", AssetVersion: 3}},
		},
		"literal 文本源": {
			`{"kind":"text","source":{"type":"literal","literal":"你好"}}`,
			Slot{Kind: "text", Source: Source{Type: SourceLiteral, Literal: "你好"}},
		},
		"empty 源": {
			`{"kind":"text","source":{"type":"empty"}}`,
			Slot{Kind: "text", Source: Source{Type: SourceEmpty}},
		},
		"仅必填字段": {
			`{"kind":"media.video","source":{"type":"node","nodeId":"n2"}}`,
			Slot{Kind: "media.video", Source: Source{Type: SourceNode, NodeID: "n2"}},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := ParseSlot(json.RawMessage(c.raw))
			if err != nil {
				t.Fatalf("期望通过，得到 %v", err)
			}
			if got != c.want {
				t.Fatalf("槽位 = %+v，期望 %+v", got, c.want)
			}
		})
	}
}

func TestParseSlots_Map(t *testing.T) {
	raw := `{"ref-1":{"kind":"media.image","source":{"type":"node","nodeId":"n1"}},"ref-2":{"kind":"text","source":{"type":"literal","literal":"hi"}}}`
	slots, err := ParseSlots(json.RawMessage(raw))
	if err != nil {
		t.Fatalf("期望通过，得到 %v", err)
	}
	if len(slots) != 2 {
		t.Fatalf("槽位数 = %d，期望 2", len(slots))
	}
	if slots["ref-1"].Source.NodeID != "n1" || slots["ref-2"].Source.Literal != "hi" {
		t.Fatalf("解析结果 = %+v", slots)
	}
}

func TestParseSlot_Invalid(t *testing.T) {
	cases := map[string]string{
		"null":             `null`,
		"数组":               `[]`,
		"字符串":              `"x"`,
		"数字":               `42`,
		"槽位未知字段":           `{"kind":"text","ratio":"1:1","source":{"type":"empty"}}`,
		"槽位生成参数":           `{"kind":"text","seed":7,"source":{"type":"empty"}}`,
		"未知 kind":          `{"kind":"blob","source":{"type":"empty"}}`,
		"scope kind":       `{"kind":"scope","source":{"type":"empty"}}`,
		"缺 kind":           `{"source":{"type":"empty"}}`,
		"缺 source":         `{"kind":"text"}`,
		"source 未知字段":      `{"kind":"text","source":{"type":"node","nodeId":"n1","transientId":"t1"}}`,
		"source 缺 type":    `{"kind":"text","source":{"nodeId":"n1"}}`,
		"source 非法 type":   `{"kind":"text","source":{"type":"http"}}`,
		"node 缺 nodeId":    `{"kind":"text","source":{"type":"node"}}`,
		"node 带 assetId":   `{"kind":"text","source":{"type":"node","nodeId":"n1","assetId":"a1"}}`,
		"asset 缺 assetId":  `{"kind":"character","source":{"type":"asset","assetVersion":3}}`,
		"asset 缺版本":        `{"kind":"character","source":{"type":"asset","assetId":"a1"}}`,
		"asset 版本为 0":      `{"kind":"character","source":{"type":"asset","assetId":"a1","assetVersion":0}}`,
		"asset 带 literal":  `{"kind":"character","source":{"type":"asset","assetId":"a1","assetVersion":3,"literal":"x"}}`,
		"literal 缺文本":      `{"kind":"text","source":{"type":"literal"}}`,
		"literal 带 nodeId": `{"kind":"text","source":{"type":"literal","literal":"x","nodeId":"n1"}}`,
		"empty 带 nodeId":   `{"kind":"text","source":{"type":"empty","nodeId":"n1"}}`,
		"label 非字符串":       `{"kind":"text","label":7,"source":{"type":"empty"}}`,
		"source 非对象":       `{"kind":"text","source":"n1"}`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseSlot(json.RawMessage(raw)); err == nil {
				t.Fatalf("期望拒绝，实际通过：%s", raw)
			}
		})
	}
}

// TestParseSlotKindFollowsNodeVocabulary 固定槽位 Kind 的判定入口只有一处：
// 解析侧按声明轴的槽位 Kind 词表（node.SlotKind*）判定，本包不另持一份枚举。
// 两侧对同一取值必须同判——这正是第二份词表会破坏的同一性。
func TestParseSlotKindFollowsNodeVocabulary(t *testing.T) {
	kinds := []string{
		node.SlotKindMediaImage,
		node.SlotKindMediaVideo,
		node.SlotKindMediaAudio,
		node.SlotKindCharacter,
		node.SlotKindText,
	}
	for _, kind := range kinds {
		raw := fmt.Sprintf(`{"kind":%q,"source":{"type":"empty"}}`, kind)
		if _, err := ParseSlot(json.RawMessage(raw)); err != nil {
			t.Errorf("已声明的槽位 Kind %q 被拒: %v", kind, err)
		}
	}
	for _, kind := range []string{"blob", "scope"} {
		raw := fmt.Sprintf(`{"kind":%q,"source":{"type":"empty"}}`, kind)
		if _, err := ParseSlot(json.RawMessage(raw)); err == nil {
			t.Errorf("词表外的槽位 Kind %q 必须被拒", kind)
		}
	}
}

func TestParseSlots_InvalidShape(t *testing.T) {
	for _, raw := range []string{`null`, `[]`, `"x"`, `42`, `true`} {
		if _, err := ParseSlots(json.RawMessage(raw)); err == nil {
			t.Fatalf("期望拒绝非对象值 %s", raw)
		}
	}
}

func TestParseSlot_RejectsTrailingGarbage(t *testing.T) {
	raw := `{"kind":"text","source":{"type":"empty"}} "extra"`
	if _, err := ParseSlot(json.RawMessage(raw)); err == nil {
		t.Fatal("尾随垃圾必须报错")
	} else if !strings.Contains(err.Error(), "尾随垃圾") {
		t.Fatalf("错误应为尾随垃圾: %v", err)
	}
}
