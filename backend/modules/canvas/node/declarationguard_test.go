package node

import (
	"strings"
	"testing"

	"bashart/backend/modules/canvas/api"
)

// 本文件测**声明表守卫轴**：Check 这套规则会不会把不合法的声明表放过去。
// 被测规则实现在 declarationguard.go。

func TestCheck(t *testing.T) {
	if err := Check(); err != nil {
		t.Fatalf("声明表自身不合法: %v", err)
	}
}

func TestCheckRejectsInvalidRefDeclarations(t *testing.T) {
	// 只换 "image" 这一张表，并在用例后原样换回：
	// declarations 是包级共享表，改了不还原会污染同包的其它测试
	// （声明生成物陈旧守卫会读到被污染的表）。
	saved := declarations["image"]
	defer func() { declarations["image"] = saved }()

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
	// offers 是包级共享表：加的键必须删掉，不能指望整张表换回来。
	defer delete(offers, "html")
	offers["html"] = "scope"
	if err := Check(); err == nil {
		t.Error("offers 含非法 Kind 未被拒绝")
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

// TestCheckRejectsGenerationCarrierWithoutMediaKind 固定新规则：
// 承载生成提交的类型（声明了模型选择字段）必须在 offers 登记媒体槽位 Kind——
// 否则生成能力名（image / video / audio）派生不出来，"这个 kind 能不能生成"就悬空。
func TestCheckRejectsGenerationCarrierWithoutMediaKind(t *testing.T) {
	cases := []struct {
		name string
		typ  string
		want string
	}{
		// text 在 offers 里登记的是 text 槽位：承载生成却提供不了媒体能力。
		{"生成承载类型只提供非媒体槽位", "text", "只能提供媒体槽位 Kind"},
		// frame 完全不在 offers 里：承载生成必须登记媒体槽位 Kind。
		{"生成承载类型未登记 offers", "frame", "必须在 offers 登记媒体槽位 Kind"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// declarations 是包级共享表：改完必须原样换回，
			// 否则会污染同包的其它测试（声明生成物陈旧守卫会读到被污染的表）。
			saved := declarations[c.typ]
			defer func() { declarations[c.typ] = saved }()
			fields := make([]Field, 0, len(saved)+1)
			fields = append(fields, saved...)
			fields = append(fields, modelSetting())
			declarations[c.typ] = fields

			err := Check()
			if err == nil {
				t.Fatal("期望 Check 报错，实际通过")
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Fatalf("错误 %q 未包含 %q", err.Error(), c.want)
			}
		})
	}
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
