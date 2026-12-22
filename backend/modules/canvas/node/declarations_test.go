package node

import (
	"reflect"
	"testing"

	"bashart/backend/modules/canvas/api"
)

// 本文件测**节点类型登记轴**：有哪些类型、每个类型登记了什么、查得到查不到。
// 被测规则实现在 declarations.go。

func TestTypes(t *testing.T) {
	got := Types()
	want := []string{"audio", "draw", "frame", "image", "submap", "text", "video"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Types() = %v，期望字典序 %v", got, want)
	}
}

func TestTypeFieldPaths(t *testing.T) {
	// 扁平 key ↔ 存储路径是正式合同（canvas2/02 §3），不是兼容层。
	want := map[string]map[string]string{
		"text": {
			"content": "content.text",
			"x":       "geometry.x",
			"y":       "geometry.y",
			"width":   "geometry.width",
			"height":  "geometry.height",
			"locked":  "structural.locked",
			"scopeId": "structural.scopeId",
		},
		"draw": {
			"drawing":    "content.drawing",
			"references": "slots",
			"x":          "geometry.x",
			"y":          "geometry.y",
			"width":      "geometry.width",
			"height":     "geometry.height",
			"locked":     "structural.locked",
			"scopeId":    "structural.scopeId",
		},
		"frame": {
			"title":  "content.title",
			"x":      "geometry.x",
			"y":      "geometry.y",
			"width":  "geometry.width",
			"height": "geometry.height",
			"locked": "structural.locked",
		},
		"submap": {
			"x":      "geometry.x",
			"y":      "geometry.y",
			"width":  "geometry.width",
			"height": "geometry.height",
			"locked": "structural.locked",
		},
		"image": {
			"prompt":          "content.prompt",
			"count":           "content.count",
			"model":           "settings.model",
			"ratio":           "settings.ratio",
			"resolution":      "settings.resolution",
			"quality":         "settings.quality",
			"size":            "settings.size",
			"seed":            "settings.seed",
			"sizeSource":      "settings.sizeSource",
			"references":      "slots",
			"x":               "geometry.x",
			"y":               "geometry.y",
			"width":           "geometry.width",
			"height":          "geometry.height",
			"locked":          "structural.locked",
			"scopeId":         "structural.scopeId",
			"status":          "runtime.status",
			"progress":        "runtime.progress",
			"error":           "runtime.error",
			"lastTaskId":      "runtime.lastTaskId",
			"outputs":         "runtime.outputs",
			"currentOutputId": "runtime.currentOutputId",
		},
		"video": {
			"prompt":          "content.prompt",
			"count":           "content.count",
			"model":           "settings.model",
			"ratio":           "settings.ratio",
			"resolution":      "settings.resolution",
			"quality":         "settings.quality",
			"seed":            "settings.seed",
			"duration":        "settings.duration",
			"size":            "settings.size",
			"sizeSource":      "settings.sizeSource",
			"references":      "slots",
			"x":               "geometry.x",
			"y":               "geometry.y",
			"width":           "geometry.width",
			"height":          "geometry.height",
			"locked":          "structural.locked",
			"scopeId":         "structural.scopeId",
			"status":          "runtime.status",
			"progress":        "runtime.progress",
			"error":           "runtime.error",
			"lastTaskId":      "runtime.lastTaskId",
			"outputs":         "runtime.outputs",
			"currentOutputId": "runtime.currentOutputId",
		},
		"audio": {
			"prompt":          "content.prompt",
			"count":           "content.count",
			"model":           "settings.model",
			"voice":           "settings.voice",
			"seed":            "settings.seed",
			"duration":        "settings.duration",
			"references":      "slots",
			"x":               "geometry.x",
			"y":               "geometry.y",
			"width":           "geometry.width",
			"height":          "geometry.height",
			"locked":          "structural.locked",
			"scopeId":         "structural.scopeId",
			"status":          "runtime.status",
			"progress":        "runtime.progress",
			"error":           "runtime.error",
			"lastTaskId":      "runtime.lastTaskId",
			"outputs":         "runtime.outputs",
			"currentOutputId": "runtime.currentOutputId",
		},
	}
	for typ, wantFields := range want {
		fields, ok := Fields(typ)
		if !ok {
			t.Fatalf("%s 必须是已声明的节点类型", typ)
		}
		if len(fields) != len(wantFields) {
			t.Fatalf("%s 字段数 = %d，期望 %d（%v）", typ, len(fields), len(wantFields), fields)
		}
		for key, path := range wantFields {
			f, ok := FieldOf(typ, key)
			if !ok {
				t.Fatalf("%s 缺少字段 %q", typ, key)
			}
			if f.Path != path {
				t.Fatalf("%s/%s 存储路径 = %q，期望 %q", typ, key, f.Path, path)
			}
			back, ok := FieldByPath(typ, path)
			if !ok || back.Key != key {
				t.Fatalf("路径 %q 反查 = %q/%v，期望 %q", path, back.Key, ok, key)
			}
		}
	}
}

func TestUnknownTypeAndField(t *testing.T) {
	if _, ok := Fields("html"); ok {
		t.Fatal("html 字段表未在本批声明，不应被查到")
	}
	if _, ok := FieldOf("text", "ratio"); ok {
		t.Fatal("text 没有 ratio 字段")
	}
	if _, ok := FieldOf("text", "content.text"); ok {
		t.Fatal("写入 key 只接受扁平 key，存储路径不得当 key 用")
	}
	if _, ok := FieldByPath("text", "content"); ok {
		t.Fatal("存储路径反查不得把扁平 key 当路径")
	}
}

func TestScopePathIsDerived(t *testing.T) {
	if got := ScopePath(); got != "structural.scopeId" {
		t.Fatalf("ScopePath() = %q，期望 structural.scopeId", got)
	}
}

func TestIsContainer(t *testing.T) {
	for _, typ := range []string{"frame", "submap"} {
		if !IsContainer(typ) {
			t.Fatalf("%s 必须能承担归属", typ)
		}
	}
	for _, typ := range []string{"text", "image", "video", "audio", "draw", "convert", ""} {
		if IsContainer(typ) {
			t.Fatalf("%s 不是归属容器", typ)
		}
	}
}

func TestScopeIdDeclarationMatchesContainer(t *testing.T) {
	for _, typ := range []string{"frame", "submap"} {
		if _, ok := FieldOf(typ, KeyScopeID); ok {
			t.Fatalf("容器 %s 不得声明 scopeId", typ)
		}
	}
	for _, typ := range []string{"text", "draw", "image", "video", "audio"} {
		if _, ok := FieldOf(typ, KeyScopeID); !ok {
			t.Fatalf("非容器 %s 必须声明 scopeId", typ)
		}
	}
}

func TestRuntimeFieldsOnlyInGeneratableMedia(t *testing.T) {
	runtimeTypes := map[string]bool{"image": true, "video": true, "audio": true}
	for _, typ := range Types() {
		fields, _ := Fields(typ)
		for _, f := range fields {
			if f.Domain != DomainRuntime {
				continue
			}
			if !runtimeTypes[typ] {
				t.Fatalf("%s 不应有运行域字段 %q", typ, f.Key)
			}
			if len(f.Writers) != 1 || f.Writers[0] != api.SurfaceProgram {
				t.Fatalf("%s/%s 运行域 Writers 只能含 program，实际 %v", typ, f.Key, f.Writers)
			}
		}
	}
}

func TestOffersDeclaration(t *testing.T) {
	if k, ok := OfferedKind("image"); !ok || k != "media.image" {
		t.Errorf("image offers = %q,%v", k, ok)
	}
	if k, ok := OfferedKind("video"); !ok || k != "media.video" {
		t.Errorf("video offers = %q,%v", k, ok)
	}
	for _, container := range []string{"frame", "submap"} {
		if _, ok := OfferedKind(container); ok {
			t.Errorf("%s 不得作为引用源列入 offers", container)
		}
	}
}

// TestCapabilityOfAnswersGenerationCarrier 固定"节点类型 → 生成能力"的派生口径：
// 判据是**承载生成提交**（声明了模型选择字段），不是「作为引用源能提供什么槽位 Kind」。
//
// 关键反例：draw 在 offers 里是 media.image（笔迹可被别的节点引用为图像），
// 但它不声明模型字段 → 不承载生成提交。两条轴混用会让 draw 通过生成提交的第一道门，
// 随后才被 model_missing 挡下——失败语义答非所问（DEBT-CANVAS-AX-04）。
func TestCapabilityOfAnswersGenerationCarrier(t *testing.T) {
	cases := map[string]string{
		"image": "image",
		"video": "video",
		"audio": "audio",
	}
	for typ, want := range cases {
		got, ok := CapabilityOf(typ)
		if !ok || got != want {
			t.Errorf("CapabilityOf(%q) = %q,%v，期望 %q,true", typ, got, ok, want)
		}
	}
	// draw 的引用源能力仍是 media.image（不因生成判据变化而丢失）。
	if k, ok := OfferedKind("draw"); !ok || k != SlotKindMediaImage {
		t.Errorf("draw 的引用源能力 = %q,%v，期望 %q,true", k, ok, SlotKindMediaImage)
	}
	if got, ok := CapabilityOf("draw"); ok {
		t.Errorf("CapabilityOf(%q) = %q,true，期望不承载生成提交", "draw", got)
	}
	// 失败路径：非生成类类型没有生成能力。
	for _, typ := range []string{"text", "frame", "submap", "convert", ""} {
		if got, ok := CapabilityOf(typ); ok {
			t.Errorf("CapabilityOf(%q) = %q,true，期望无能力", typ, got)
		}
	}
}

// TestCapabilityOfFollowsModelFieldDeclaration 固定判据的来源：
// 承载生成提交 ⟺ 该类型声明了模型选择字段（optionsFrom=modelCatalog）。
// 前端 nodeTypeUsesModel 取的是同一个事实：两端不各自另立一份清单，
// 提交侧也不得写 kind 白名单。
func TestCapabilityOfFollowsModelFieldDeclaration(t *testing.T) {
	for _, typ := range Types() {
		fields, _ := Fields(typ)
		hasModel := false
		for _, f := range fields {
			if f.OptionsFrom == OptionsSourceModelCatalog {
				hasModel = true
				break
			}
		}
		_, ok := CapabilityOf(typ)
		switch {
		case hasModel && !ok:
			t.Errorf("%s 声明了模型选择字段，应当承载生成提交", typ)
		case !hasModel && ok:
			t.Errorf("%s 未声明模型选择字段，不得承载生成提交", typ)
		}
	}
}
