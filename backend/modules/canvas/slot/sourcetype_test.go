package slot

import (
	"encoding/json"
	"testing"
)

// TestSourceTypeVocabulary 固定来源类别值域的取值：四个平行成员各自是什么，
// 不多不少。取值是词表内容，写错一个就是解析侧认不出的来源类别。
func TestSourceTypeVocabulary(t *testing.T) {
	cases := map[SourceType]string{
		SourceNode:    "node",
		SourceAsset:   "asset",
		SourceLiteral: "literal",
		SourceEmpty:   "empty",
	}
	for kind, want := range cases {
		if string(kind) != want {
			t.Errorf("来源类别 %q 的取值 = %q，期望 %q", kind, string(kind), want)
		}
	}
}

// TestSourceTypeVocabularyIsClosed 固定来源类别值域的封闭性：四个成员之外的值
// 一律不是合法来源类别。词表外再写一份枚举就是第二份词表。
func TestSourceTypeVocabularyIsClosed(t *testing.T) {
	for _, raw := range []string{`""`, `"http"`, `"Node"`, `"asset "`, `"literal\n"`} {
		body := `{"kind":"text","source":{"type":` + raw + `}}`
		if _, err := ParseSlot(json.RawMessage(body)); err == nil {
			t.Errorf("词表外的来源类别 %s 必须被拒", raw)
		}
	}
}

// TestSourceTypeVocabularyMembersAreReachable 固定词表的另一半：四个成员各自
// 都是解析侧认得的来源类别（各自带一条最小合法的来源身份字段）。
func TestSourceTypeVocabularyMembersAreReachable(t *testing.T) {
	cases := map[SourceType]string{
		SourceNode:    `{"type":"node","nodeId":"n1"}`,
		SourceAsset:   `{"type":"asset","assetId":"a1","assetVersion":1}`,
		SourceLiteral: `{"type":"literal","literal":"x"}`,
		SourceEmpty:   `{"type":"empty"}`,
	}
	for kind, source := range cases {
		body := `{"kind":"text","source":` + source + `}`
		got, err := ParseSlot(json.RawMessage(body))
		if err != nil {
			t.Errorf("来源类别 %q 必须是合法来源类别，得到 %v", kind, err)
			continue
		}
		if got.Source.Type != kind {
			t.Errorf("来源类别 = %q，期望 %q", got.Source.Type, kind)
		}
	}
}
