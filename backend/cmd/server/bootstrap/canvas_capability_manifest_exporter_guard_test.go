package bootstrap

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

// 在原有逐字节 artifact 测试之外，再钉住导出器与 golden 的 JSON 结构、
// 版本/hash 常量，以及 P1 mergePolicy/taskContract 的声明边界。
const (
	canvasManifestGuardSchemaVersion = "canvas-capabilities/v7"
	canvasManifestGuardHash          = "1c24d4cc9c2a44304856cf9ef90b9652c13053a76d68486ead85956d637b9006"
)

func TestCanvasCapabilityManifestExporterGuardGoldenContract(t *testing.T) {
	generated := exportCanvasCapabilityManifest(t)
	stored, err := os.ReadFile(canvasCapabilityManifestArtifactPath(t))
	if err != nil {
		t.Fatalf("读取 canvas capability golden 失败: %v", err)
	}

	var generatedDoc, storedDoc any
	if err := json.Unmarshal(generated, &generatedDoc); err != nil {
		t.Fatalf("导出器输出不是合法 JSON: %v", err)
	}
	if err := json.Unmarshal(stored, &storedDoc); err != nil {
		t.Fatalf("golden 不是合法 JSON: %v", err)
	}
	if !reflect.DeepEqual(generatedDoc, storedDoc) {
		t.Fatal("导出器输出与 golden 逐字段不一致")
	}

	shape, ok := generatedDoc.(map[string]any)
	if !ok {
		t.Fatal("导出器输出顶层不是 JSON 对象")
	}
	if got := shape["schemaVersion"]; got != canvasManifestGuardSchemaVersion {
		t.Fatalf("导出器 schemaVersion=%v, want %s", got, canvasManifestGuardSchemaVersion)
	}
	if got := shape["hash"]; got != canvasManifestGuardHash {
		t.Fatalf("导出器 hash=%v, want %s", got, canvasManifestGuardHash)
	}
	for key := range map[string]struct{}{"documentFields": {}, "taskContract": {}} {
		if _, ok := shape[key]; !ok {
			t.Fatalf("导出器输出缺少 %s", key)
		}
	}
	for name, raw := range map[string][]byte{"generated": generated, "stored": stored} {
		if !strings.Contains(string(raw), `"mergePolicy"`) {
			t.Fatalf("%s 缺少 mergePolicy 声明", name)
		}
		if !strings.Contains(string(raw), `"timestampMergePolicy"`) {
			t.Fatalf("%s 缺少 taskContract 策略声明", name)
		}
	}
}
