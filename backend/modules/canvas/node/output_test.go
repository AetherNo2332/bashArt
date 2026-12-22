package node

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// 本文件测**运行域产出轴**：outputs[] 的元素形状与它的严格解析。
// 被测规则实现在 output.go。

// TestRuntimeKeyConstantsMatchDeclarations 固定运行域字段 key 常量与声明表的一致：
// 导出的 key 必须能在声明表里查到（否则消费方按常量写会撞"字段不存在"），
// 存储路径仍是 runtime.* 命名，域仍是运行域。
func TestRuntimeKeyConstantsMatchDeclarations(t *testing.T) {
	cases := []struct {
		key  string
		path string
	}{
		{KeyOutputs, "runtime.outputs"},
		{KeyCurrentOutputID, "runtime.currentOutputId"},
		{KeyStatus, "runtime.status"},
		{KeyProgress, "runtime.progress"},
		{KeyError, "runtime.error"},
		{KeyLastTaskID, "runtime.lastTaskId"},
	}
	for _, c := range cases {
		f, ok := FieldOf("image", c.key)
		if !ok {
			t.Fatalf("image 节点没有声明字段 %q", c.key)
		}
		if f.Path != c.path {
			t.Fatalf("字段 %q 的存储路径 = %q，期望 %q", c.key, f.Path, c.path)
		}
		if f.Domain != DomainRuntime {
			t.Fatalf("字段 %q 的域 = %q，期望运行域", c.key, f.Domain)
		}
	}
}

// TestParseOutputsAccepted 固定产出元素的主路径：合法数组按输入顺序解析，
// 可选键透传，params 原样保留。
func TestParseOutputsAccepted(t *testing.T) {
	raw := json.RawMessage(`[
		{"id":"out-1","assetId":"asset-1","version":1},
		{"id":"out-2","assetId":"asset-2","version":3,"url":"https://example.test/a","kind":"image","taskId":"t-1","createdAt":"2026-12-22T00:00:00Z","params":{"size":"512x512"}}
	]`)
	got, err := ParseOutputs(raw)
	if err != nil {
		t.Fatalf("合法 outputs 被拒: %v", err)
	}
	want := []Output{
		{ID: "out-1", AssetID: "asset-1", Version: 1},
		{
			ID: "out-2", AssetID: "asset-2", Version: 3,
			URL: "https://example.test/a", Kind: "image", TaskID: "t-1",
			CreatedAt: "2026-12-22T00:00:00Z", Params: json.RawMessage(`{"size":"512x512"}`),
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseOutputs = %+v，期望 %+v", got, want)
	}
	// 空数组是合法的空产出列表（不是 null）。
	empty, err := ParseOutputs(json.RawMessage(`[]`))
	if err != nil {
		t.Fatalf("空数组被拒: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("空数组解析出 %d 条", len(empty))
	}
}

// TestParseOutputsRejected 固定产出值的失败语义：不是数组、null、未知键、
// 必填为空、version 非正、id 重复都要被拒，且错误要指到具体下标。
func TestParseOutputsRejected(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"缺少值", "", "缺少值"},
		{"不是数组", `{"id":"out-1"}`, "必须是数组"},
		{"null", `null`, "不接受 null"},
		{"未知字段", `[{"id":"a","assetId":"b","version":1,"extra":1}]`, "含未知字段"},
		{"id 为空", `[{"id":"","assetId":"b","version":1}]`, "id 不能为空"},
		{"assetId 为空", `[{"id":"a","assetId":" ","version":1}]`, "assetId 不能为空"},
		{"version 非正", `[{"id":"a","assetId":"b","version":0}]`, "version 必须为正整数"},
		{"id 重复", `[{"id":"a","assetId":"b","version":1},{"id":"a","assetId":"c","version":1}]`, "重复"},
		{"params 为 null", `[{"id":"a","assetId":"b","version":1,"params":null}]`, "params 必须是合法且非 null"},
	}
	for _, c := range cases {
		_, err := ParseOutputs(json.RawMessage(c.raw))
		if err == nil {
			t.Fatalf("%s: 期望被拒，实际通过", c.name)
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s: 错误 %q 未包含 %q", c.name, err.Error(), c.want)
		}
	}
}
