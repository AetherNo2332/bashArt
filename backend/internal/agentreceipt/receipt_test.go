package agentreceipt

import (
	"strings"
	"testing"

	"yingce/backend/internal/canvascommand/execute"
)

// 旧包必须保留 canvas 专用投影：execute 具体类型由适配器转成中性回执，字段
// 信封拆分仍走 internal/agent/receipt。
func TestNewReceiptProjectorSplitsFieldEnvelope(t *testing.T) {
	output := "已创建 ./text-1（text-1）\n" + NewFieldMarker + `{"fields":[{"name":"content.txt","explicit":true},{"name":"title","value":"不应出现"},{"name":"style.txt","value":"默认值"}]}`
	commandReceipt := execute.Receipt{Output: output, Steps: []execute.OpResult{{Name: "new", Source: "new text 标题", Status: "ok", Output: output}}}
	projected := DefaultRegistry().Project("canvas", commandReceipt).(map[string]any)
	if strings.Contains(projected["output"].(string), NewFieldMarker) {
		t.Fatalf("字段信封泄漏到模型回执：%v", projected["output"])
	}
	written := projected["writtenFields"].([]string)
	if len(written) != 1 || written[0] != "content.txt" {
		t.Fatalf("显式字段清单错误：%v", written)
	}
	defaults := projected["defaultFields"].([]string)
	if len(defaults) != 1 || !strings.HasPrefix(defaults[0], "style.txt=") {
		t.Fatalf("默认字段清单错误：%v", defaults)
	}
}

func TestMinimalDoneCompatibility(t *testing.T) {
	projected := MinimalDone(map[string]any{"nodeId": "image-7", "summary": "不应出现"})
	if projected["done"] != true || projected["nodeId"] != "image-7" {
		t.Fatalf("MinimalDone() = %+v", projected)
	}
	if _, ok := projected["summary"]; ok {
		t.Fatalf("MinimalDone() leaked summary: %+v", projected)
	}
}

func TestDefaultRegistryKeepsCanvasProjector(t *testing.T) {
	if _, handled := NewReceiptProjector()("canvas", execute.Receipt{Output: "text\n" + NewFieldMarker + `{"fields":[]}`}); !handled {
		t.Fatal("canvas projector no longer handles canvas receipts")
	}
	if Classify("canvas") != FamilyCompound || Classify("canvas_bind_asset") != FamilyWrite || Classify("canvas_apply_ops") != FamilyWrite {
		t.Fatal("Classify() compatibility drifted")
	}
}
