package node

import (
	"encoding/json"
	"testing"

	"bashart/backend/modules/canvas/api"
)

// 本文件测**字段形状轴**：一条字段的形状、读写面与静态取值规则。
// 被测规则实现在 field.go。

func TestFieldValidate(t *testing.T) {
	strField := Field{Key: "content", Kind: KindString}
	numField := Field{Key: "x", Kind: KindNumber}
	boolField := Field{Key: "locked", Kind: KindBool}
	enumField := Field{Key: "ratio", Kind: KindEnum, Values: []string{"1:1", "16:9"}}
	jsonField := Field{Key: "outputs", Kind: KindJSON}

	cases := []struct {
		name  string
		field Field
		value string
		ok    bool
	}{
		{"string ok", strField, `"hello"`, true},
		{"string empty", strField, `""`, true},
		{"string reject number", strField, `1`, false},
		{"string reject null", strField, `null`, false},
		{"string reject object", strField, `{"a":1}`, false},
		{"string reject array", strField, `[]`, false},
		{"number ok int", numField, `42`, true},
		{"number ok float", numField, `1.5`, true},
		{"number reject numeric string", numField, `"42"`, false},
		{"number reject bool", numField, `true`, false},
		{"bool ok", boolField, `true`, true},
		{"bool reject string", boolField, `"true"`, false},
		{"enum ok", enumField, `"16:9"`, true},
		{"enum reject unknown", enumField, `"9:16"`, false},
		{"enum reject number", enumField, `16`, false},
		{"json ok array", jsonField, `[{"id":"a"}]`, true},
		{"json ok object", jsonField, `{"a":1}`, true},
		{"json ok number", jsonField, `42`, true},
		{"json ok string", jsonField, `"x"`, true},
		{"json ok bool", jsonField, `true`, true},
		{"json reject null", jsonField, `null`, false},
		{"empty value", strField, ``, false},
		{"invalid json", strField, `{`, false},
		{"trailing garbage", strField, `"a" "b"`, false},
	}
	for _, c := range cases {
		err := c.field.Validate(json.RawMessage(c.value))
		if c.ok && err != nil {
			t.Fatalf("%s: 期望通过，得到 %v", c.name, err)
		}
		if !c.ok && err == nil {
			t.Fatalf("%s: 期望拒绝，实际通过", c.name)
		}
	}
}

func TestStructuralFieldsStayOffAgentSurface(t *testing.T) {
	for _, key := range []string{"x", "y", "width", "height", "locked", "scopeId"} {
		f, ok := FieldOf("text", key)
		if !ok {
			t.Fatalf("缺少结构字段 %q", key)
		}
		if f.Domain != DomainStructural {
			t.Fatalf("%s 的 domain = %q，期望 structural", key, f.Domain)
		}
		if f.ReadableBy(api.SurfaceAgent) || f.WritableBy(api.SurfaceAgent) {
			t.Fatalf("%s 默认不得进入 agent 面（要进就显式改声明）", key)
		}
		if !f.ReadableBy(api.SurfaceUser) || !f.WritableBy(api.SurfaceUser) {
			t.Fatalf("%s 必须属于 user 面", key)
		}
		if !f.WritableBy(api.SurfaceProgram) {
			t.Fatalf("%s 必须属于 program 面（回写要能落位）", key)
		}
	}
}

func TestCapabilitySettingsAreExternalCandidates(t *testing.T) {
	for _, typ := range []string{"image", "video"} {
		for _, key := range []string{"ratio", "resolution", "quality"} {
			f, ok := FieldOf(typ, key)
			if !ok {
				t.Fatalf("%s 缺少 %s", typ, key)
			}
			if f.Kind != KindString {
				t.Fatalf("%s/%s kind = %q，期望 string（候选来自模型能力）", typ, key, f.Kind)
			}
			if f.OptionsFrom != OptionsSourceCapability {
				t.Fatalf("%s/%s optionsFrom = %q，期望 capability", typ, key, f.OptionsFrom)
			}
			if len(f.Values) != 0 {
				t.Fatalf("%s/%s 不得声明静态候选 values：%v", typ, key, f.Values)
			}
		}
		ratio, _ := FieldOf(typ, "ratio")
		if ratio.Default != "1:1" || !ratio.Required {
			t.Fatalf("%s/ratio 默认值/Required = %q/%v", typ, ratio.Default, ratio.Required)
		}
	}
	voice, ok := FieldOf("audio", "voice")
	if !ok || voice.OptionsFrom != OptionsSourceCapability || len(voice.Values) != 0 {
		t.Fatalf("audio/voice 应声明为能力候选字段，实际 %+v (ok=%v)", voice, ok)
	}
	for _, key := range []string{"ratio", "size", "resolution", "quality"} {
		if _, ok := FieldOf("audio", key); ok {
			t.Fatalf("audio 不应有 %s", key)
		}
	}
	for _, typ := range []string{"image", "video", "audio"} {
		model, ok := FieldOf(typ, KeyModel)
		if !ok || model.OptionsFrom != OptionsSourceModelCatalog || model.Control != ControlSelect {
			t.Fatalf("%s/model 应声明为 modelCatalog 候选，实际 %+v (ok=%v)", typ, model, ok)
		}
	}
}

// TestDeclaredControlShapes 固定"真实声明表里每条字段用哪种控件"的取值口径——
// 面板只按 control 分派，所以这层口径必须有测试，不能靠前端猜 key。
func TestDeclaredControlShapes(t *testing.T) {
	want := map[string]map[string]Control{
		"text": {
			"content": ControlLongText,
			"x":       ControlNumber,
			"y":       ControlNumber,
			"width":   ControlNumber,
			"height":  ControlNumber,
			"locked":  ControlSwitch,
			"scopeId": ControlNone,
		},
		"draw": {
			"drawing": ControlNone,
			"locked":  ControlSwitch,
			"scopeId": ControlNone,
		},
		"frame": {
			"title":  ControlText,
			"locked": ControlSwitch,
		},
		"image": {
			"prompt":          ControlLongText,
			"count":           ControlStepper,
			"model":           ControlSelect,
			"ratio":           ControlRatio,
			"resolution":      ControlSelect,
			"quality":         ControlSelect,
			"size":            ControlText,
			"seed":            ControlNumber,
			"outputs":         ControlNone,
			"status":          ControlNone,
			"currentOutputId": ControlNone,
		},
	}
	for typ, wantFields := range want {
		for key, wantControl := range wantFields {
			f, ok := FieldOf(typ, key)
			if !ok {
				t.Fatalf("%s 缺少字段 %q", typ, key)
			}
			if f.Control != wantControl {
				t.Fatalf("%s/%s control = %q，期望 %q", typ, key, f.Control, wantControl)
			}
		}
	}
	// 运行域一律不编辑；归属事实一律不编辑。
	for _, typ := range Types() {
		for _, f := range mustFields(t, typ) {
			if f.Domain == DomainRuntime && f.Control != ControlNone {
				t.Fatalf("%s/%s 运行域字段的 control 必须是 none，实际 %q", typ, f.Key, f.Control)
			}
			if f.Key == KeyScopeID && f.Control != ControlNone {
				t.Fatalf("%s/%s scopeId 的 control 必须是 none，实际 %q", typ, f.Key, f.Control)
			}
		}
	}
}

// TestFieldKeyConstantsAreStable 固定字段 key 字面量：它们是对外合同
// （Command.Path、refs 解析、提交装配都按这些字符串找字段），改动即破坏兼容。
func TestFieldKeyConstantsAreStable(t *testing.T) {
	want := map[string]string{
		"prompt":          KeyPrompt,
		"model":           KeyModel,
		"content":         KeyContent,
		"count":           KeyCount,
		"scopeId":         KeyScopeID,
		"references":      KeyReferences,
		"outputs":         KeyOutputs,
		"currentOutputId": KeyCurrentOutputID,
	}
	for key, got := range want {
		if got != key {
			t.Errorf("key 常量 = %q，期望 %q", got, key)
		}
	}
}

func mustFields(t *testing.T, typ string) []Field {
	t.Helper()
	fs, ok := Fields(typ)
	if !ok {
		t.Fatalf("%s 必须是已声明的节点类型", typ)
	}
	return fs
}
