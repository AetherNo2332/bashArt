package node

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"bashart/backend/modules/canvas/api"
)

func TestCheck(t *testing.T) {
	if err := Check(); err != nil {
		t.Fatalf("声明表自身不合法: %v", err)
	}
}

func TestReferencesRefDeclared(t *testing.T) {
	for _, typ := range []string{"draw", "image", "video", "audio"} {
		f, ok := FieldOf(typ, "references")
		if !ok {
			t.Errorf("%s 缺 references 字段", typ)
			continue
		}
		if f.Ref == nil || f.Ref.Kind != RefSlot {
			t.Errorf("%s references 未声明 RefSlot", typ)
		}
	}
	// text 无槽位字段。
	if _, ok := FieldOf("text", "references"); ok {
		t.Error("text 不得声明 references 槽位")
	}
	// scopeId 是 RefScope 且 ContainerTarget。
	scope, ok := FieldOf("text", KeyScopeID)
	if !ok || scope.Ref == nil || scope.Ref.Kind != RefScope || !scope.Ref.ContainerTarget {
		t.Errorf("scopeId 未声明 RefScope/ContainerTarget: %+v", scope.Ref)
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

func TestCheckRejectsInvalidRefDeclarations(t *testing.T) {
	saved := declarations
	defer func() { declarations = saved }()

	mutate := func(ref *RefSpec) {
		fields := make([]Field, len(declarations["image"]))
		copy(fields, declarations["image"])
		fields[0].Ref = ref
		declarations["image"] = fields
	}

	cases := map[string]*RefSpec{
		"scope 槽位 Kind":              {Kind: RefSlot, Accept: []string{"scope"}},
		"负上限":                        {Kind: RefSlot, Accept: []string{"media.image"}, Max: -1},
		"非法来源":                       {Kind: RefSlot, Sources: []string{"http"}},
		"非法角色":                       {Kind: RefSlot, Roles: []string{"bad_role"}},
		"ContainerTarget 配 RefSlot":  {Kind: RefSlot, ContainerTarget: true},
		"RefScope 缺 ContainerTarget": {Kind: RefScope, ContainerTarget: false},
		"非法 Accept Kind":             {Kind: RefSlot, Accept: []string{"blob"}},
	}
	for name, ref := range cases {
		mutate(ref)
		if err := Check(); err == nil {
			t.Errorf("%s: 期望 Check 报错", name)
		}
	}
}

func TestCheckRejectsInvalidOffers(t *testing.T) {
	saved := offers
	defer func() { offers = saved }()
	offers["html"] = "scope"
	if err := Check(); err == nil {
		t.Error("offers 含非法 Kind 未被拒绝")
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

func TestTypes(t *testing.T) {
	got := Types()
	want := []string{"audio", "draw", "frame", "image", "submap", "text", "video"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Types() = %v，期望字典序 %v", got, want)
	}
}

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

func TestCheckTableRejectsUnlawfulDeclarations(t *testing.T) {
	user := []api.Surface{api.SurfaceUser}
	both := []api.Surface{api.SurfaceUser, api.SurfaceProgram}
	all := []api.Surface{api.SurfaceUser, api.SurfaceProgram, api.SurfaceAgent}

	structuralOK := Field{Key: "x", Path: "geometry.x", Domain: DomainStructural, Kind: KindNumber, Readers: user, Writers: both}

	cases := []struct {
		name string
		typ  string
		fs   []Field
		want string
	}{
		{
			name: "运行域只允许 program 写",
			typ:  "image",
			fs: []Field{{
				Key: "status", Path: "runtime.status", Domain: DomainRuntime, Kind: KindString,
				Readers: user, Writers: all,
			}},
			want: "只能含 program",
		},
		{
			name: "enum 必须有枚举",
			typ:  "image",
			fs:   []Field{{Key: "ratio", Path: "settings.ratio", Domain: DomainSetting, Kind: KindEnum, Readers: user, Writers: all}},
			want: "必须有静态枚举",
		},
		{
			name: "非 enum 不得带枚举",
			typ:  "image",
			fs:   []Field{{Key: "model", Path: "settings.model", Domain: DomainSetting, Kind: KindString, Values: []string{"a"}, Readers: user, Writers: all}},
			want: "只有 enum",
		},
		{
			name: "结构字段默认不给 agent",
			typ:  "image",
			fs:   []Field{{Key: "x", Path: "geometry.x", Domain: DomainStructural, Kind: KindNumber, Readers: user, Writers: all}},
			want: "结构字段默认 Writers",
		},
		{
			name: "结构字段 agent 可读也被拒",
			typ:  "image",
			fs:   []Field{{Key: "x", Path: "geometry.x", Domain: DomainStructural, Kind: KindNumber, Readers: []api.Surface{api.SurfaceUser, api.SurfaceAgent}, Writers: both}},
			want: "结构字段默认 Readers",
		},
		{
			name: "key 重复",
			typ:  "text",
			fs:   []Field{structuralOK, {Key: "x", Path: "geometry.x2", Domain: DomainStructural, Kind: KindNumber, Readers: user, Writers: both}},
			want: "key \"x\" 重复",
		},
		{
			name: "path 重复",
			typ:  "text",
			fs: []Field{structuralOK,
				{Key: "y", Path: "geometry.x", Domain: DomainStructural, Kind: KindNumber, Readers: user, Writers: both}},
			want: "被两个字段占用",
		},
		{
			name: "readers 不能为空",
			typ:  "text",
			fs:   []Field{{Key: "content", Path: "content.text", Domain: DomainContent, Kind: KindString, Writers: all}},
			want: "Readers 不能为空",
		},
		{
			name: "readers 只允许 user / agent",
			typ:  "text",
			fs:   []Field{{Key: "content", Path: "content.text", Domain: DomainContent, Kind: KindString, Readers: both, Writers: all}},
			want: "Readers 只允许 user / agent",
		},
		{
			name: "writers 不能为空",
			typ:  "text",
			fs:   []Field{{Key: "content", Path: "content.text", Domain: DomainContent, Kind: KindString, Readers: user}},
			want: "Writers 不能为空",
		},
		{
			name: "空字段表",
			typ:  "text",
			fs:   nil,
			want: "字段表不能为空",
		},
		{
			name: "空类型名",
			typ:  "",
			fs:   []Field{structuralOK},
			want: "空的节点类型名",
		},
		{
			name: "非法 kind",
			typ:  "text",
			fs:   []Field{{Key: "content", Path: "content.text", Domain: DomainContent, Kind: "blob", Readers: user, Writers: all}},
			want: "非法 kind",
		},
		{
			name: "非法 domain",
			typ:  "text",
			fs:   []Field{{Key: "content", Path: "content.text", Domain: "meta", Kind: KindString, Readers: user, Writers: all}},
			want: "非法 domain",
		},
		{
			name: "缺 path",
			typ:  "text",
			fs:   []Field{{Key: "content", Domain: DomainContent, Kind: KindString, Readers: user, Writers: all}},
			want: "都必须非空",
		},
	}
	for _, c := range cases {
		// 本表只测各自的违规点；control 按 kind 补齐默认值，
		// 免得每个用例都被"缺失 control"先拦住（control 自身的违规见 TestControlCompatibility）。
		fs := make([]Field, 0, len(c.fs))
		for _, f := range c.fs {
			if f.Control == "" {
				f.Control = defaultControl(f.Kind)
			}
			fs = append(fs, f)
		}
		_, err := checkTable(c.typ, fs)
		if err == nil {
			t.Fatalf("%s: 期望被拒，实际通过", c.name)
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s: 错误 %q 未包含 %q", c.name, err.Error(), c.want)
		}
	}
}

// TestControlCompatibility 校验"控件形状"作为声明的一部分被强制：
// 缺失/拼错/与值形状错配都在装配期拒绝，而不是留给面板静默退化。
func TestControlCompatibility(t *testing.T) {
	user := []api.Surface{api.SurfaceUser}
	both := []api.Surface{api.SurfaceUser, api.SurfaceProgram}
	all := []api.Surface{api.SurfaceUser, api.SurfaceProgram, api.SurfaceAgent}

	cases := []struct {
		name string
		fs   []Field
		want string
	}{
		{
			name: "缺失 control",
			fs: []Field{{Key: "content", Path: "content.text", Domain: DomainContent, Kind: KindString,
				Readers: user, Writers: all}},
			want: "非法或缺失 control",
		},
		{
			name: "拼错 control",
			fs: []Field{{Key: "content", Path: "content.text", Domain: DomainContent, Kind: KindString,
				Control: "textarea", Readers: user, Writers: all}},
			want: "非法或缺失 control",
		},
		{
			name: "select 不能编辑 string",
			fs: []Field{{Key: "model", Path: "settings.model", Domain: DomainSetting, Kind: KindString,
				Control: ControlSelect, Readers: user, Writers: all}},
			want: "不能编辑 kind",
		},
		{
			name: "switch 不能编辑 number",
			fs: []Field{{Key: "seed", Path: "settings.seed", Domain: DomainSetting, Kind: KindNumber,
				Control: ControlSwitch, Readers: user, Writers: all}},
			want: "不能编辑 kind",
		},
		{
			name: "longtext 不能编辑 number",
			fs: []Field{{Key: "seed", Path: "settings.seed", Domain: DomainSetting, Kind: KindNumber,
				Control: ControlLongText, Readers: user, Writers: all}},
			want: "不能编辑 kind",
		},
		{
			name: "number 不能编辑 bool",
			fs: []Field{{Key: "locked", Path: "structural.locked", Domain: DomainStructural, Kind: KindBool,
				Control: ControlNumber, Readers: user, Writers: both}},
			want: "不能编辑 kind",
		},
		{
			name: "text 不能编辑 enum",
			fs: []Field{{Key: "ratio", Path: "settings.ratio", Domain: DomainSetting, Kind: KindEnum,
				Control: ControlText, Values: []string{"1:1"}, Readers: user, Writers: all}},
			want: "不能编辑 kind",
		},
		{
			name: "ratio 不能编辑 string",
			fs: []Field{{Key: "setup", Path: "settings.setup", Domain: DomainSetting, Kind: KindString,
				Control: ControlRatio, Readers: user, Writers: all}},
			want: "不能编辑 kind",
		},
		{
			name: "stepper 不能编辑 string",
			fs: []Field{{Key: "label", Path: "settings.label", Domain: DomainSetting, Kind: KindString,
				Control: ControlStepper, Readers: user, Writers: all}},
			want: "不能编辑 kind",
		},
	}
	for _, c := range cases {
		if _, err := checkTable("probe", c.fs); err == nil {
			t.Fatalf("%s: 期望被拒，实际通过", c.name)
		} else if !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s: 错误 %q 未包含 %q", c.name, err.Error(), c.want)
		}
	}

	// none 不挑 kind：它表达"不在面板编辑"，与值形状无关。
	for _, f := range []Field{
		{Key: "drawing", Path: "content.drawing", Domain: DomainContent, Kind: KindString, Control: ControlNone, Readers: user, Writers: all},
		{Key: "outputs", Path: "runtime.outputs", Domain: DomainRuntime, Kind: KindJSON, Control: ControlNone, Readers: user, Writers: []api.Surface{api.SurfaceProgram}},
	} {
		if _, err := checkTable("probe", []Field{f}); err != nil {
			t.Fatalf("control=none 应当与任意 kind 相容（%s）：%v", f.Key, err)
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

func mustFields(t *testing.T, typ string) []Field {
	t.Helper()
	fs, ok := Fields(typ)
	if !ok {
		t.Fatalf("%s 必须是已声明的节点类型", typ)
	}
	return fs
}

func TestCheckAllRejectsContainerMismatch(t *testing.T) {
	// 合成表：structuralContainer 不带 scopeId；需要 scopeId 的非容器表再补上。
	containerOK := structuralContainer()
	nonContainerOK := append(structuralContainer(), structural(KeyScopeID, "structural.scopeId", KindString))

	cases := []struct {
		name  string
		decls map[string][]Field
		want  string
	}{
		{
			name:  "容器缺字段表",
			decls: map[string][]Field{"text": nonContainerOK},
			want:  "未登记字段表",
		},
		{
			name:  "容器带 scopeId",
			decls: map[string][]Field{"frame": nonContainerOK, "submap": containerOK},
			want:  "容器类型不得声明 scopeId",
		},
		{
			name:  "非容器缺 scopeId",
			decls: map[string][]Field{"text": containerOK, "frame": containerOK, "submap": containerOK},
			want:  "非容器类型必须声明 scopeId",
		},
	}
	for _, c := range cases {
		if err := checkAll(c.decls); err == nil {
			t.Fatalf("%s: 期望被拒，实际通过", c.name)
		} else if !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s: 错误 %q 未包含 %q", c.name, err.Error(), c.want)
		}
	}
}
