package capability

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// manifest_golden_guard_test.go 锁定 B1/B2 的当前契约：v7 manifest 与入库 golden
// 同版本、同 hash、逐字段一致，并携带 P1 的 mergePolicy 与 taskContract 声明。
const (
	manifestGuardSchemaVersion = "canvas-capabilities/v7"
	manifestGuardHash          = "1c24d4cc9c2a44304856cf9ef90b9652c13053a76d68486ead85956d637b9006"
)

func manifestGuardGoldenPath(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..", "..", "..", "web", "src", "lib", "canvas", "canvas-capability.generated.json")
}

func manifestGuardReadGolden(t *testing.T) ([]byte, map[string]any) {
	t.Helper()
	raw, err := os.ReadFile(manifestGuardGoldenPath(t))
	if err != nil {
		t.Fatalf("读取 canvas capability golden 失败: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("golden 不是合法 JSON: %v", err)
	}
	return raw, doc
}

func manifestGuardBuiltDocument(t *testing.T) ([]byte, map[string]any) {
	t.Helper()
	raw, err := MarshalManifest(BuildManifest(BuiltinRegistry()))
	if err != nil {
		t.Fatalf("序列化 manifest 失败: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("manifest 序列化结果不是合法 JSON: %v", err)
	}
	return raw, doc
}

func manifestGuardIndent(raw []byte) []byte {
	var formatted bytes.Buffer
	if err := json.Indent(&formatted, raw, "", "  "); err != nil {
		panic(err)
	}
	return append(formatted.Bytes(), '\n')
}

func manifestGuardKeyPaths(value any, want string) []string {
	var paths []string
	var walk func(any, string)
	walk = func(node any, prefix string) {
		switch typed := node.(type) {
		case map[string]any:
			for key, child := range typed {
				path := key
				if prefix != "" {
					path = prefix + "." + key
				}
				if strings.EqualFold(key, want) {
					paths = append(paths, path)
				}
				walk(child, path)
			}
		case []any:
			for index, child := range typed {
				walk(child, fmt.Sprintf("%s[%d]", prefix, index))
			}
		}
	}
	walk(value, "")
	sort.Strings(paths)
	return paths
}

func TestManifestGuardSchemaVersionHashMatchGolden(t *testing.T) {
	_, golden := manifestGuardReadGolden(t)
	manifest := BuildManifest(BuiltinRegistry())

	if got := golden["schemaVersion"]; got != manifestGuardSchemaVersion {
		t.Fatalf("golden schemaVersion=%v, want %s", got, manifestGuardSchemaVersion)
	}
	if got := golden["hash"]; got != manifestGuardHash {
		t.Fatalf("golden hash=%v, want %s", got, manifestGuardHash)
	}
	if manifest.SchemaVersion != manifestGuardSchemaVersion {
		t.Fatalf("manifest schemaVersion=%q, want %s", manifest.SchemaVersion, manifestGuardSchemaVersion)
	}
	if manifest.Hash != manifestGuardHash {
		t.Fatalf("manifest hash=%q, want %s", manifest.Hash, manifestGuardHash)
	}
	if registry := BuiltinRegistry(); manifest.Hash != registry.Hash() {
		t.Fatalf("manifest hash %q, registry hash %q", manifest.Hash, registry.Hash())
	}
}

func TestManifestGuardMatchesGoldenFieldByField(t *testing.T) {
	goldenRaw, goldenDoc := manifestGuardReadGolden(t)
	builtRaw, builtDoc := manifestGuardBuiltDocument(t)

	if !reflect.DeepEqual(builtDoc, goldenDoc) {
		builtPretty, _ := json.MarshalIndent(builtDoc, "", "  ")
		goldenPretty, _ := json.MarshalIndent(goldenDoc, "", "  ")
		t.Fatalf("manifest 与 golden 逐字段不一致:\nmanifest=%s\ngolden=%s", builtPretty, goldenPretty)
	}
	wantBytes := strings.ReplaceAll(string(goldenRaw), "\r\n", "\n")
	if got := string(manifestGuardIndent(builtRaw)); got != wantBytes {
		t.Fatalf("manifest 与 golden 的规范化字节不一致（字段顺序/缩进漂移）")
	}
}

func TestManifestGuardDeclaresMergePolicyAndTaskContract(t *testing.T) {
	goldenRaw, goldenDoc := manifestGuardReadGolden(t)
	for _, doc := range []map[string]any{goldenDoc} {
		fields, ok := doc["documentFields"].(map[string]any)
		if !ok {
			t.Fatal("golden/manifest 缺少 documentFields 声明")
		}
		counters, ok := fields["idCounters"].(map[string]any)
		if !ok || counters["mergePolicy"] != string(MergePolicyHighWater) {
			t.Fatalf("idCounters high-water 声明缺失: %#v", counters)
		}
		contract, ok := doc["taskContract"].(map[string]any)
		if !ok {
			t.Fatal("golden/manifest 缺少 taskContract 声明")
		}
		for key, want := range map[string]any{
			"fencePath": "metadata.taskId", "timestampPath": "metadata.taskUpdatedAt",
			"prefix": "task", "timestampMergePolicy": string(MergePolicyLWWTimestamp),
			"resultMergePolicy": string(MergePolicyTaskFence),
		} {
			if contract[key] != want {
				t.Fatalf("taskContract.%s=%v, want %v", key, contract[key], want)
			}
		}
		resultKeys, ok := contract["resultKeys"].([]any)
		if !ok || !reflect.DeepEqual(resultKeys, []any{"status", "content", "storageKey", "assetId", "richText"}) {
			t.Fatalf("taskContract.resultKeys=%v", contract["resultKeys"])
		}
	}
	if !strings.Contains(string(goldenRaw), `"mergePolicy"`) {
		t.Fatal("golden 文本缺少 mergePolicy 声明")
	}

	_, builtDoc := manifestGuardBuiltDocument(t)
	if !reflect.DeepEqual(builtDoc["taskContract"], goldenDoc["taskContract"]) {
		t.Fatal("manifest 与 golden 的 taskContract 不一致")
	}
	manifestField := reflect.TypeOf(ManifestField{})
	if _, ok := manifestField.FieldByName("MergePolicy"); !ok {
		t.Fatal("ManifestField 未声明 MergePolicy")
	}
	manifest := reflect.TypeOf(Manifest{})
	for _, name := range []string{"DocumentFields", "TaskContract"} {
		if _, ok := manifest.FieldByName(name); !ok {
			t.Fatalf("Manifest 未声明 %s", name)
		}
	}
}
