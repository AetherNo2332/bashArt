package refs

import (
	"encoding/json"
	"reflect"
	"testing"

	"bashart/backend/modules/canvas/slot"
)

// 本文件测**导出面轴**：refs.go 里的对外函数必须原样转发到各自轴实现的对应函数，
// 不能转发到别的轴、也不能自己长出规则。

// TestExportedSurfaceForwardsToAxisImplementations 逐个核对导出函数与其轴实现的对应关系。
func TestExportedSurfaceForwardsToAxisImplementations(t *testing.T) {
	snap := baseSnapshot()
	got, gotErr := Resolve(snap, "img")
	want, wantErr := normalize(snap, "img")
	if !reflect.DeepEqual(got, want) || (gotErr == nil) != (wantErr == nil) {
		t.Error("Resolve() 未转发到引用归一轴")
	}

	slots := map[string]slot.Slot{
		"s1": {Kind: "media.image", Label: "参考图", Source: slot.Source{Type: slot.SourceNode, NodeID: "a"}},
	}
	gotM, gotErr := ParseMentions("用 @参考图", slots)
	wantM, wantErr := parseMentions("用 @参考图", slots)
	if !reflect.DeepEqual(gotM, wantM) || (gotErr == nil) != (wantErr == nil) {
		t.Error("ParseMentions() 未转发到 @ 解析子集")
	}
	if err := ValidateMentions("用 @参考图", slots); err != nil {
		t.Errorf("ValidateMentions() 未转发到 @ 解析子集: %v", err)
	}
	if err := validateMentions("用 @不存在", slots); err == nil {
		t.Error("@ 解析子集未复用 mention_unresolved 失败语义")
	}

	rawSlots := json.RawMessage(`{"slot-a":{"kind":"media.image","label":"A","role":"style","source":{"type":"node","nodeId":"src"}}}`)
	gotS, gotErr := SlotsFromRaw(rawSlots)
	wantS, wantErr := slotsFromRaw(rawSlots)
	if !reflect.DeepEqual(gotS, wantS) || (gotErr == nil) != (wantErr == nil) {
		t.Error("SlotsFromRaw() 未转发到槽位取值")
	}
	if _, err := SlotsFromRaw(json.RawMessage(nil)); err != nil {
		t.Errorf("SlotsFromRaw() 空输入未转发到槽位取值: %v", err)
	}
}
