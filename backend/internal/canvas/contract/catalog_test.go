package contract

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"yingce/backend/internal/generation"
)

// TestOptionsMirrorGenerationCatalog 锁定 Options 与 generation 目录的双向一致性。
//
// 正向：目录里每个合同字段都必须在 Options 上以同名 json 键、相同 task 键和相同 modes
// 声明，并且必须能反查到 LegacyNodeOptionKeys 的历史平铺键（迁移靠它读旧值）。
//
// 反向：Options 上不允许出现任何目录未声明的字段。这张表曾经登记过唯一的画布自有例外
// （count 拆单数）；它现在由节点 metadata.count 承载、不进合同，例外随之清零，因此这里
// 断言的是「无例外」而不是放宽白名单：谁再往合同里塞画布自有字段，两侧都会拒绝。
func TestOptionsMirrorGenerationCatalog(t *testing.T) {
	declared := map[string]reflect.StructField{}
	typ := reflect.TypeOf(Options{})
	for index := 0; index < typ.NumField(); index++ {
		field := typ.Field(index)
		declared[strings.Split(field.Tag.Get("json"), ",")[0]] = field
	}
	for _, option := range generation.CapabilityOptions() {
		if !option.ContractField {
			if _, exists := declared[option.Name]; exists {
				t.Fatalf("%s 不是用户可选合同字段，Options 不应声明它", option.Name)
			}
			continue
		}
		field, exists := declared[option.Name]
		if !exists {
			t.Fatalf("目录字段 %s 缺少 Options 声明", option.Name)
		}
		if field.Tag.Get("task") != option.Task {
			t.Fatalf("%s task 键 = %q, 目录为 %q", option.Name, field.Tag.Get("task"), option.Task)
		}
		if got := strings.Split(field.Tag.Get("modes"), ","); !equalStrings(got, option.Modes) {
			t.Fatalf("%s modes = %v, 目录为 %v", option.Name, got, option.Modes)
		}
		if _, legacy := LegacyNodeOptionKeys[field.Name]; !legacy {
			t.Fatalf("%s 缺少历史平铺键映射", option.Name)
		}
	}
	for name := range declared {
		option, exists := generation.CapabilityOptionFor(name)
		// 关键守卫：Options 与目录的合同字段集合必须完全一致。画布自有字段（如 count 拆单数）
		// 不得回到合同里，否则它会被产物当成用户可写选项导出，画布行为就重新变成了「模型能力」。
		if !exists || !option.ContractField {
			t.Fatalf("Options 多出目录未声明的字段 %s（画布自有字段不得进入合同）", name)
		}
	}
	// 历史平铺键快照同样不允许带回画布拆单数：它是节点字段，不是模型能力选项。
	if _, exists := LegacyNodeOptionKeys["Count"]; exists {
		t.Fatal("count 是画布字段，不能进入历史平铺键快照")
	}
}

// TestLegacyNodeOptionKeysNeverProduceEmptyKey 守住迁移取旧键的口径：快照里不允许出现
// 空字符串键，否则历史文档迁移会写回 result[""] 这种空键污染。
func TestLegacyNodeOptionKeysNeverProduceEmptyKey(t *testing.T) {
	for field, key := range LegacyNodeOptionKeys {
		if strings.TrimSpace(field) == "" || strings.TrimSpace(key) == "" {
			t.Fatalf("历史平铺键快照出现空键: %q -> %q", field, key)
		}
	}
}

// TestGenerationOptionFieldsCarryControlAndConstraints 锁定产物字段表的形状：每条都是
// 目录投影，带 control 与 constraint，且 fpsBand 这类非合同维度不出现。
func TestGenerationOptionFieldsCarryControlAndConstraints(t *testing.T) {
	fields := GenerationOptionFields()
	byName := map[string]map[string]any{}
	for _, field := range fields {
		name, _ := field["name"].(string)
		byName[name] = field
		if _, ok := field["control"].(string); !ok {
			t.Fatalf("%s 缺少 control", name)
		}
		constraint, ok := field["constraint"].(generation.CapabilityOptionConstraint)
		if !ok {
			t.Fatalf("%s 缺少校验约束: %+v", name, field["constraint"])
		}
		if constraint.AllowEmpty != (name == "audioVoice") {
			t.Fatalf("%s allowEmpty 口径不正确: %+v", name, constraint)
		}
	}
	// 字段数不写死：它必须等于目录里 ContractField 的条目数，否则产物漏字段或多字段。
	// 写死绝对数字会让每次新增合同选项都假红，也会掩盖「目录加了字段但产物没跟上」。
	contractFields := 0
	for _, option := range generation.CapabilityOptions() {
		if option.ContractField {
			contractFields++
		}
	}
	if len(fields) != contractFields {
		t.Fatalf("合同字段数 = %d, 目录 ContractField 数 = %d", len(fields), contractFields)
	}
	if _, exists := byName["count"]; exists {
		t.Fatal("count 是画布拆单数，不是用户可写合同字段，不能出现在产物中")
	}
	if _, exists := byName["fpsBand"]; exists {
		t.Fatal("fpsBand 是计费档位，不能出现在用户可写字段表")
	}
	for _, zombie := range []string{"audioLanguage", "audioDialect"} {
		if _, exists := byName[zombie]; exists {
			t.Fatalf("僵尸字段 %s 仍在产物中", zombie)
		}
	}
	if byName["audioVoice"]["control"] != string(generation.OptionControlTextWithOptions) {
		t.Fatalf("audioVoice control = %v", byName["audioVoice"]["control"])
	}
	if byName["size"]["control"] != string(generation.OptionControlSizePicker) {
		t.Fatalf("size control = %v", byName["size"]["control"])
	}
	if byName["imageParameters"]["control"] != string(generation.OptionControlParameters) {
		t.Fatalf("imageParameters control = %v", byName["imageParameters"]["control"])
	}
}

// TestGenerationContractArtifactIsSerializable 确认产物 JSON 字段表可被前端消费。
func TestGenerationContractArtifactIsSerializable(t *testing.T) {
	encoded, err := json.Marshal(GenerationOptionFields())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), "\"control\"") || !strings.Contains(string(encoded), "\"constraint\"") {
		t.Fatalf("产物字段表缺少 control/constraint: %s", encoded)
	}
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
