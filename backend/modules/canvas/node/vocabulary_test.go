package node

import "testing"

// 本文件测**字段词汇轴**：Domain / Kind / Control / OptionsSource 的取值与判定。
// 被测规则实现在 vocabulary.go。

// TestVocabularyValid 固定四支词表的合法取值：未登记的取值一律不合法。
func TestVocabularyValid(t *testing.T) {
	for _, d := range []Domain{DomainStructural, DomainContent, DomainSetting, DomainRuntime} {
		if !d.Valid() {
			t.Errorf("域 %q 应合法", d)
		}
	}
	if Domain("meta").Valid() {
		t.Error("未登记的域不得合法")
	}

	for _, k := range []Kind{KindString, KindNumber, KindBool, KindEnum, KindJSON} {
		if !k.Valid() {
			t.Errorf("形状 %q 应合法", k)
		}
	}
	if Kind("blob").Valid() {
		t.Error("未登记的形状不得合法")
	}

	for _, c := range []Control{
		ControlText, ControlLongText, ControlNumber, ControlSelect,
		ControlRatio, ControlStepper, ControlSwitch, ControlNone,
	} {
		if !c.Valid() {
			t.Errorf("控件 %q 应合法", c)
		}
	}
	if Control("textarea").Valid() {
		t.Error("未登记的控件不得合法")
	}

	for _, s := range []OptionsSource{OptionsSourceStatic, OptionsSourceCapability, OptionsSourceModelCatalog} {
		if !s.Valid() {
			t.Errorf("候选来源 %q 应合法", s)
		}
	}
	if OptionsSource("unknown").Valid() {
		t.Error("未登记的候选来源不得合法")
	}
}

// TestDefaultControl 固定"按值形状默认用什么控件"的映射：面板的默认控件
// 从声明派生，前端不猜。
func TestDefaultControl(t *testing.T) {
	want := map[Kind]Control{
		KindString: ControlText,
		KindNumber: ControlNumber,
		KindBool:   ControlSwitch,
		KindEnum:   ControlSelect,
		KindJSON:   ControlNone,
	}
	for kind, control := range want {
		if got := defaultControl(kind); got != control {
			t.Errorf("defaultControl(%q) = %q，期望 %q", kind, got, control)
		}
	}
	if got := defaultControl(Kind("blob")); got != ControlNone {
		t.Errorf("defaultControl(未知形状) = %q，期望 none", got)
	}
}

// TestControlCompatibilityMatrix 固定"控件能否编辑某种值形状"的相容表。
// 错配会让面板写出非法值，是装配期就要拒的硬规则。
func TestControlCompatibilityMatrix(t *testing.T) {
	want := map[Control][]Kind{
		ControlText:     {KindString},
		ControlLongText: {KindString},
		ControlNumber:   {KindNumber},
		ControlStepper:  {KindNumber},
		ControlSelect:   {KindEnum},
		ControlRatio:    {KindEnum},
		ControlSwitch:   {KindBool},
		// none 表达"不在面板编辑"，与值形状无关。
		ControlNone: {KindString, KindNumber, KindBool, KindEnum, KindJSON},
	}
	for control, kinds := range want {
		for _, kind := range kinds {
			if !control.compatibleWith(kind) {
				t.Errorf("控件 %q 应能编辑 %q", control, kind)
			}
		}
	}

	// 失败路径：错配的控件必须被拒。
	bad := map[Control]Kind{
		ControlSelect:  KindString,
		ControlSwitch:  KindNumber,
		ControlNumber:  KindBool,
		ControlText:    KindEnum,
		ControlRatio:   KindString,
		ControlStepper: KindString,
	}
	for control, kind := range bad {
		if control.compatibleWith(kind) {
			t.Errorf("控件 %q 不得能编辑 %q", control, kind)
		}
	}
}
