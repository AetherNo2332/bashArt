package document

import (
	"encoding/json"
	"strings"
	"testing"
)

func decode(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("decode document: %v", err)
	}
	return doc
}

func nodesOf(t *testing.T, doc map[string]any) []map[string]any {
	t.Helper()
	raw, ok := doc["nodes"]
	if !ok {
		t.Fatal("document has no nodes")
	}
	list, ok := raw.([]any)
	if !ok {
		t.Fatalf("nodes is %T, want array", raw)
	}
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		node, isMap := item.(map[string]any)
		if !isMap {
			t.Fatalf("node is %T, want object", item)
		}
		out = append(out, node)
	}
	return out
}

func metadataOf(t *testing.T, node map[string]any) map[string]any {
	t.Helper()
	raw, ok := node["metadata"]
	if !ok {
		return map[string]any{}
	}
	meta, ok := raw.(map[string]any)
	if !ok {
		t.Fatalf("metadata is %T, want object", raw)
	}
	return meta
}

// TestCanonicalizeRetiredNodeTypes 覆盖四种退役节点被改成统一文本节点，
// 并带上正确的 textFormat。
func TestCanonicalizeRetiredNodeTypes(t *testing.T) {
	cases := map[string]string{
		"markdown": "markdown",
		"html":     "plain",
		"svg":      "plain",
		"chart":    "plain",
	}
	for kind, wantFormat := range cases {
		raw := []byte(`{"nodes":[{"id":"n1","type":"` + kind + `","metadata":{"content":"hello","chartKind":"bar"}}]}`)
		next, changed, err := Canonicalize(raw)
		if err != nil {
			t.Fatalf("%s: Canonicalize() error = %v", kind, err)
		}
		if !changed {
			t.Fatalf("%s: reported no change", kind)
		}
		node := nodesOf(t, decode(t, next))[0]
		if node["type"] != "text" {
			t.Fatalf("%s: type = %v, want text", kind, node["type"])
		}
		meta := metadataOf(t, node)
		if meta["textFormat"] != wantFormat {
			t.Fatalf("%s: textFormat = %v, want %s", kind, meta["textFormat"], wantFormat)
		}
		if meta["content"] != "hello" {
			t.Fatalf("%s: content lost: %v", kind, meta["content"])
		}
		if _, exists := meta["chartKind"]; exists {
			t.Fatalf("%s: chartKind was not removed", kind)
		}
	}
}

// TestCanonicalizeKeepsOtherNodes 覆盖未在迁移范围内的节点一律不动，
// 包括嵌套在其它节点里的同名字段。
func TestCanonicalizeKeepsOtherNodes(t *testing.T) {
	raw := []byte(`{"nodes":[{"id":"a","type":"image","metadata":{"content":"x"}},{"id":"b","type":"plugin","metadata":{"nested":{"type":"markdown"}}}]}`)
	next, changed, err := Canonicalize(raw)
	if err != nil {
		t.Fatalf("Canonicalize() error = %v", err)
	}
	if changed {
		t.Fatal("document without retired nodes reported a change")
	}
	if string(next) != string(raw) {
		t.Fatal("unchanged document was rewritten")
	}
}

// TestCanonicalizeCompareBuildsReference 覆盖空对比节点：把指向它的连线
// 合成为「对比参考」正文，并带上 @[node:] 引用。
func TestCanonicalizeCompareBuildsReference(t *testing.T) {
	raw := []byte(`{
		"nodes":[
			{"id":"src1","type":"image","title":"左图"},
			{"id":"src2","type":"image","title":""},
			{"id":"cmp","type":"compare","metadata":{"content":""}}
		],
		"connections":[
			{"fromNodeId":"src1","toNodeId":"cmp"},
			{"fromNodeId":"src2","toNodeId":"cmp"},
			{"fromNodeId":"src1","toNodeId":"other"}
		]}`)
	next, changed, err := Canonicalize(raw)
	if err != nil {
		t.Fatalf("Canonicalize() error = %v", err)
	}
	if !changed {
		t.Fatal("compare node was not migrated")
	}
	var cmp map[string]any
	for _, node := range nodesOf(t, decode(t, next)) {
		if node["id"] == "cmp" {
			cmp = node
		}
	}
	if cmp == nil {
		t.Fatal("compare node lost")
	}
	content, _ := metadataOf(t, cmp)["content"].(string)
	if !strings.Contains(content, "对比参考") {
		t.Fatalf("content = %q, want a reference list", content)
	}
	// 有标题的用标题，没标题的回落到节点 ID。
	if !strings.Contains(content, "左图 @[node:src1]") {
		t.Fatalf("content = %q, want titled reference", content)
	}
	if !strings.Contains(content, "src2 @[node:src2]") {
		t.Fatalf("content = %q, want id fallback", content)
	}
	if strings.Contains(content, "other") {
		t.Fatalf("content = %q, unrelated connection leaked", content)
	}
}

// TestCanonicalizeCompareWithoutConnections 覆盖空对比：写入占位文案。
func TestCanonicalizeCompareWithoutConnections(t *testing.T) {
	raw := []byte(`{"nodes":[{"id":"cmp","type":"compare","metadata":{}}]}`)
	next, _, err := Canonicalize(raw)
	if err != nil {
		t.Fatalf("Canonicalize() error = %v", err)
	}
	content, _ := metadataOf(t, nodesOf(t, decode(t, next))[0])["content"].(string)
	if content != EmptyComparisonText {
		t.Fatalf("content = %q, want the placeholder", content)
	}
}

// TestCanonicalizeDropsRemoteContentHash 覆盖缓存确认值清理。
func TestCanonicalizeDropsRemoteContentHash(t *testing.T) {
	raw := []byte(`{"remoteContentHash":"abc","nodes":[{"id":"n","type":"markdown","metadata":{}}]}`)
	next, changed, err := Canonicalize(raw)
	if err != nil {
		t.Fatalf("Canonicalize() error = %v", err)
	}
	if !changed {
		t.Fatal("no change reported")
	}
	if _, exists := decode(t, next)["remoteContentHash"]; exists {
		t.Fatal("remoteContentHash was not dropped")
	}
}

// TestCanonicalizeRejectsBrokenInput 覆盖错误输入：宁可报错也不要覆盖原文。
func TestCanonicalizeRejectsBrokenInput(t *testing.T) {
	for name, raw := range map[string]string{
		"not json":        `{`,
		"nodes not array": `{"nodes":{}}`,
		"null node":       `{"nodes":[null]}`,
		"content not str": `{"nodes":[{"id":"n","type":"markdown","metadata":{"content":123}}]}`,
		"bad metadata":    `{"nodes":[{"id":"n","type":"markdown","metadata":"text"}]}`,
	} {
		if _, _, err := Canonicalize([]byte(raw)); err == nil {
			t.Fatalf("%s: broken input was accepted", name)
		}
	}
	if _, changed, err := Canonicalize(nil); err != nil || changed {
		t.Fatalf("empty input = (%v, %v), want (false, nil)", changed, err)
	}
}

// TestSnapshotHashIgnoresPresentationFields 覆盖哈希契约：
// 视口、修订号、文档与节点时间戳不参与，未知业务字段参与。
func TestSnapshotHashIgnoresPresentationFields(t *testing.T) {
	base := map[string]any{
		"id": "c1", "title": "t", "revision": float64(1), "updatedAt": "2026-01-01",
		"viewport": map[string]any{"x": float64(1)},
		"nodes":    []any{map[string]any{"id": "n1", "type": "text", "createdAt": "a", "updatedAt": "b"}},
	}
	same := map[string]any{
		"id": "c2", "title": "t", "revision": float64(99), "updatedAt": "2027-01-01",
		"viewport": map[string]any{"x": float64(500)},
		"nodes":    []any{map[string]any{"id": "n1", "type": "text", "createdAt": "z", "updatedAt": "y"}},
	}
	if SnapshotHash(base) != SnapshotHash(same) {
		t.Fatal("presentation fields changed the snapshot hash")
	}
	changed := map[string]any{
		"id": "c1", "title": "t", "revision": float64(1), "updatedAt": "2026-01-01",
		"viewport": map[string]any{"x": float64(1)},
		"nodes":    []any{map[string]any{"id": "n1", "type": "image"}},
	}
	if SnapshotHash(base) == SnapshotHash(changed) {
		t.Fatal("business field change did not change the hash")
	}
	// 空 title/projectId 与缺失视为同一份内容。
	withEmpty := map[string]any{"title": "  ", "projectId": "", "nodes": []any{}}
	without := map[string]any{"nodes": []any{}}
	if SnapshotHash(withEmpty) != SnapshotHash(without) {
		t.Fatal("empty title/projectId should not affect the hash")
	}
}
