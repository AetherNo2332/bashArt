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

// manifest_golden_guard_test.go 锁定 B1/B2 的当前契约：v6 manifest 与入库 golden
// 同版本、同 hash、逐字段一致，且不提前引入 P1 的 mergePolicy。
const (
	manifestGuardSchemaVersion = "canvas-capabilities/v6"
	manifestGuardHash          = "77429dfbcb7406aec777df388ec34a0b1a8bc67e017aa6a689078a6dc2089204"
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

func TestManifestGuardHasNoMergePolicy(t *testing.T) {
	goldenRaw, goldenDoc := manifestGuardReadGolden(t)
	if paths := manifestGuardKeyPaths(goldenDoc, "mergePolicy"); len(paths) > 0 {
		t.Fatalf("golden 已出现 mergePolicy（P1 冲突）: %v", paths)
	}
	if strings.Contains(string(goldenRaw), `"mergePolicy"`) {
		t.Fatal("golden 文本出现 mergePolicy（P1 冲突）")
	}

	_, builtDoc := manifestGuardBuiltDocument(t)
	if paths := manifestGuardKeyPaths(builtDoc, "mergePolicy"); len(paths) > 0 {
		t.Fatalf("manifest 已出现 mergePolicy（P1 冲突）: %v", paths)
	}
	for _, structure := range []reflect.Type{reflect.TypeOf(Manifest{}), reflect.TypeOf(ManifestType{}), reflect.TypeOf(ManifestField{})} {
		for index := 0; index < structure.NumField(); index++ {
			field := structure.Field(index)
			tag := strings.ToLower(field.Tag.Get("json"))
			if strings.EqualFold(field.Name, "MergePolicy") || strings.Contains(tag, "mergepolicy") {
				t.Fatalf("%s 已声明 mergePolicy 字段 %s（P1 冲突）", structure.Name(), field.Name)
			}
		}
	}
}
