package node

import (
	"encoding/json"
	"reflect"
	"testing"
)

// 本文件测**导出面轴**：node.go 里的对外函数必须原样转发到各自能力轴的实现，
// 不能转发到别的轴、也不能自己长出规则。

// TestExportedSurfaceForwardsToAxisImplementations 逐个核对导出函数与其轴实现的对应关系。
func TestExportedSurfaceForwardsToAxisImplementations(t *testing.T) {
	for _, typ := range Types() {
		got, ok := Fields(typ)
		want, wantOK := declaredFields(typ)
		if ok != wantOK || !reflect.DeepEqual(got, want) {
			t.Errorf("Fields(%q) 未转发到节点类型登记轴", typ)
		}
	}
	if !reflect.DeepEqual(Types(), declaredTypes()) {
		t.Error("Types() 未转发到节点类型登记轴")
	}
	declared, declOK := declaredFieldOf("image", KeyPrompt)
	f, ok := FieldOf("image", KeyPrompt)
	if !ok || !declOK || f.Path != declared.Path {
		t.Error("FieldOf() 未转发到节点类型登记轴")
	}
	if _, ok := FieldByPath("image", "content.prompt"); !ok {
		t.Error("FieldByPath() 未转发到节点类型登记轴")
	}
	if ScopePath() != declaredScopePath() {
		t.Error("ScopePath() 未转发到节点类型登记轴")
	}
	if IsContainer("frame") != isContainerType("frame") || IsContainer("text") != isContainerType("text") {
		t.Error("IsContainer() 未转发到节点类型登记轴")
	}
	if k, ok := OfferedKind("image"); k != "media.image" || !ok {
		t.Error("OfferedKind() 未转发到节点类型登记轴")
	}
	if c, ok := CapabilityOf("video"); c != "video" || !ok {
		t.Error("CapabilityOf() 未转发到节点类型登记轴")
	}

	if RoleRank("first_frame") != roleRankOf("first_frame") {
		t.Error("RoleRank() 未转发到参考关联轴")
	}

	raw := json.RawMessage(`[{"id":"a","assetId":"b","version":1}]`)
	got, gotErr := ParseOutputs(raw)
	want, wantErr := parseOutputs(raw)
	if !reflect.DeepEqual(got, want) || (gotErr == nil) != (wantErr == nil) {
		t.Error("ParseOutputs() 未转发到运行域产出轴")
	}

	if (Check() == nil) != (checkDeclarations() == nil) {
		t.Error("Check() 未转发到声明表守卫轴")
	}
}
