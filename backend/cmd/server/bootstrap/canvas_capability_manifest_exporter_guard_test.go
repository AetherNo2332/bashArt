package bootstrap

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

// 在原有逐字节 artifact 测试之外，再钉住导出器与 golden 的 JSON 结构、
// 版本/hash 常量，以及 P1 mergePolicy 的缺席边界。
const (
	canvasManifestGuardSchemaVersion = "canvas-capabilities/v6"
	canvasManifestGuardHash          = "77429dfbcb7406aec777df388ec34a0b1a8bc67e017aa6a689078a6dc2089204"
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
	if strings.Contains(string(generated), `"mergePolicy"`) || strings.Contains(string(stored), `"mergePolicy"`) {
		t.Fatal("导出器输出或 golden 已出现 mergePolicy（P1 冲突）")
	}
}
