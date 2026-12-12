package workflow

import (
	"strings"
	"testing"

	"yingce/backend/internal/generation"
)

func TestValidateRunningHubWorkflowFieldValueRejections(t *testing.T) {
	cases := []struct {
		name   string
		field  generation.WorkflowField
		value  interface{}
		expect string
	}{
		{
			name:   "非数字",
			field:  generation.WorkflowField{ID: "f1", FieldType: "NUMBER"},
			value:  "abc",
			expect: "不是有效数字",
		},
		{
			name:   "超出上限",
			field:  generation.WorkflowField{ID: "f2", FieldType: "INTEGER", Min: 1, Max: 10},
			value:  11,
			expect: "超出允许范围",
		},
		{
			name:   "低于下限",
			field:  generation.WorkflowField{ID: "f3", FieldType: "SLIDER", Min: 10, Max: 20},
			value:  5,
			expect: "超出允许范围",
		},
		{
			name:   "不符合步长",
			field:  generation.WorkflowField{ID: "f4", FieldType: "INTEGER", Min: 0, Step: 4},
			value:  6,
			expect: "不符合步长",
		},
		{
			name:   "最小值大于最大值",
			field:  generation.WorkflowField{ID: "f5", FieldType: "INTEGER", Min: 10, Max: 1},
			value:  5,
			expect: "最小值不能大于最大值",
		},
		{
			name:   "步长非正",
			field:  generation.WorkflowField{ID: "f6", FieldType: "INTEGER", Step: 0},
			value:  5,
			expect: "步长必须大于 0",
		},
		{
			name:   "非法开关值",
			field:  generation.WorkflowField{ID: "f7", FieldType: "BOOLEAN"},
			value:  "yes",
			expect: "不是有效开关值",
		},
		{
			name:   "不在枚举中",
			field:  generation.WorkflowField{ID: "f8", FieldType: "STRING", Options: []interface{}{"a", "b"}},
			value:  "c",
			expect: "不在允许选项中",
		},
	}
	for _, testCase := range cases {
		err := ValidateRunningHubWorkflowFieldValue(testCase.field, testCase.value)
		if err == nil || !strings.Contains(err.Error(), testCase.expect) {
			t.Fatalf("%s: err = %v, want contains %q", testCase.name, err, testCase.expect)
		}
	}
}

func TestValidateRunningHubWorkflowFieldValueAcceptsValidValues(t *testing.T) {
	cases := []struct {
		field generation.WorkflowField
		value interface{}
	}{
		{generation.WorkflowField{FieldType: "INTEGER", Min: 0, Max: 100, Step: 5}, 25},
		{generation.WorkflowField{FieldType: "FLOAT"}, 0.25},
		{generation.WorkflowField{FieldType: "BOOLEAN"}, "true"},
		{generation.WorkflowField{FieldType: "STRING", Options: []interface{}{"a", "b"}}, "b"},
		{generation.WorkflowField{FieldType: "STRING", Options: []interface{}{map[string]interface{}{"min": 1, "max": 2}}}, "anything"},
	}
	for index, testCase := range cases {
		if err := ValidateRunningHubWorkflowFieldValue(testCase.field, testCase.value); err != nil {
			t.Fatalf("case %d: unexpected error %v", index, err)
		}
	}
}

func TestRunningHubNodeInfoRejectsMissingRequiredValue(t *testing.T) {
	field := generation.WorkflowField{NodeID: "5", FieldName: "seed", FieldType: "INTEGER", Required: true}
	if _, err := RunningHubNodeInfo([]generation.WorkflowField{field}, nil, generation.Input{}, nil); err == nil || !strings.Contains(err.Error(), "缺少值") {
		t.Fatalf("err = %v, want 缺少值", err)
	}
}

func TestRunningHubNodeInfoRejectsInvalidValue(t *testing.T) {
	field := generation.WorkflowField{NodeID: "5", FieldName: "value", FieldType: "NUMBER", FieldValue: "abc"}
	if _, err := RunningHubNodeInfo([]generation.WorkflowField{field}, nil, generation.Input{}, nil); err == nil || !strings.Contains(err.Error(), "不是有效数字") {
		t.Fatalf("err = %v, want 不是有效数字", err)
	}
}

func TestRunningHubNodeInfoSkipsUnsafeInternalFields(t *testing.T) {
	field := generation.WorkflowField{NodeID: "5", FieldName: "value", ClassType: "INT", FieldValue: "3"}
	items, err := RunningHubNodeInfo([]generation.WorkflowField{field}, nil, generation.Input{}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("unsafe internal field leaked into nodeInfoList: %v", items)
	}
}

func TestResolveWorkflowFieldValueRejectsUnknownSource(t *testing.T) {
	field := generation.WorkflowField{NodeID: "5", FieldName: "value", Source: "mystery"}
	if _, _, err := ResolveWorkflowFieldValue(field, nil, generation.Input{}); err == nil || !strings.Contains(err.Error(), "不支持的工作流字段来源") {
		t.Fatalf("err = %v, want 不支持的工作流字段来源", err)
	}
}

func TestResolveWorkflowFieldValueReportsMissingUpload(t *testing.T) {
	field := generation.WorkflowField{NodeID: "5", FieldName: "image", Source: "referenceImage"}
	input := generation.Input{ReferenceImages: []generation.Media{{ID: "media-1"}}}
	if _, _, err := ResolveWorkflowFieldValue(field, map[string]string{}, input); err == nil || !strings.Contains(err.Error(), "尚未上传") {
		t.Fatalf("err = %v, want 尚未上传", err)
	}
}

func TestValidateWorkflowMediaInputsRejectsOverCapacity(t *testing.T) {
	fields := []generation.WorkflowField{{NodeID: "5", FieldName: "image", Source: "referenceImage"}}
	input := generation.Input{ReferenceImages: []generation.Media{{ID: "a"}, {ID: "b"}}}
	if err := ValidateWorkflowMediaInputs(fields, input); err == nil || !strings.Contains(err.Error(), "槽位") {
		t.Fatalf("err = %v, want 槽位", err)
	}
}

func TestValidateWorkflowMediaInputsRejectsUnmappedMask(t *testing.T) {
	input := generation.Input{Mask: &generation.Media{ID: "mask"}}
	if err := ValidateWorkflowMediaInputs(nil, input); err == nil || !strings.Contains(err.Error(), "蒙版") {
		t.Fatalf("err = %v, want 蒙版", err)
	}
}

func TestWorkflowFieldsForModeRepairsLegacySizeSource(t *testing.T) {
	fields := []generation.WorkflowField{{FieldName: "width", FieldType: "NUMBER", Source: "referenceImage"}}
	normalized := WorkflowFieldsForMode(fields, "image")
	if normalized[0].Source != "width" {
		t.Fatalf("source = %q, want width", normalized[0].Source)
	}
}

func TestWorkflowAspectRatioValueUsesDeclaredEnum(t *testing.T) {
	field := generation.WorkflowField{Options: []interface{}{"1:1 (Square)", "9:16 (Portrait Widescreen)"}}
	if value := WorkflowAspectRatioValue(field, "1024x1824"); value != "9:16 (Portrait Widescreen)" {
		t.Fatalf("value = %q", value)
	}
}
