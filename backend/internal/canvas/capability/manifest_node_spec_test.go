package capability

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// manifest_node_spec_test.go 锁定第三份投影（节点尺寸/标签/输入类别/连线策略小表）
// 与全量 golden 的一致性。
//
// 首屏（application -> user-session -> user-data-sync 及其依赖）曾为 label /
// defaultSize / inputKind / connection 静态引入 540KB 的完整能力表；小表是同一份
// BuildManifest 的投影。这里比对“小表 = 全量的对应投影”，防止有人给首屏单独
// 构建 registry，从而出现两份会各自漂移的声明。

const manifestNodeSpecGoldenRelative = "web/src/lib/canvas/canvas-node-spec.generated.json"

func manifestNodeSpecGoldenPath(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..", "..", "..", manifestNodeSpecGoldenRelative)
}

func manifestNodeSpecIndent(raw []byte) []byte {
	var formatted bytes.Buffer
	if err := json.Indent(&formatted, raw, "", "  "); err != nil {
		panic(err)
	}
	return append(formatted.Bytes(), '\n')
}

func TestNodeSpecTableIsProjectionOfManifest(t *testing.T) {
	manifest := BuildManifest(BuiltinRegistry())
	table := NodeSpecTableOf(manifest)

	if table.SchemaVersion != manifest.SchemaVersion {
		t.Fatalf("schemaVersion 漂移: %q vs %q", table.SchemaVersion, manifest.SchemaVersion)
	}
	if table.Hash != manifest.Hash {
		t.Fatalf("hash 漂移: %q vs %q", table.Hash, manifest.Hash)
	}

	wantTypes := make([]string, 0, len(manifest.Types))
	for _, entry := range manifest.Types {
		wantTypes = append(wantTypes, entry.Type)
		spec, ok := table.Nodes[entry.Type]
		if !ok {
			t.Fatalf("小表缺少类型 %q", entry.Type)
		}
		if spec.Label != entry.Label {
			t.Fatalf("%s.label 漂移: %q vs %q", entry.Type, spec.Label, entry.Label)
		}
		if spec.InputKind != entry.InputKind {
			t.Fatalf("%s.inputKind 漂移: %q vs %q", entry.Type, spec.InputKind, entry.InputKind)
		}
		if !reflect.DeepEqual(spec.DefaultSize, entry.DefaultSize) {
			t.Fatalf("%s.defaultSize 漂移: %+v vs %+v", entry.Type, spec.DefaultSize, entry.DefaultSize)
		}
		// connection 是参考字段三张表的唯一输入（inputKind 之外）：首屏
		// canvas-reference-fields.ts 靠它，不再读全量 golden，因此必须逐字段锁定。
		if !reflect.DeepEqual(spec.Connection, entry.Connection) {
			t.Fatalf("%s.connection 漂移: %+v vs %+v", entry.Type, spec.Connection, entry.Connection)
		}
	}

	gotTypes := make([]string, 0, len(table.Nodes))
	for nodeType := range table.Nodes {
		gotTypes = append(gotTypes, nodeType)
	}
	sort.Strings(gotTypes)
	sort.Strings(wantTypes)
	if !reflect.DeepEqual(gotTypes, wantTypes) {
		t.Fatalf("小表键集合与 manifest 类型集合不一致：%v vs %v", gotTypes, wantTypes)
	}
}

func TestNodeSpecTableMatchesGolden(t *testing.T) {
	raw, err := os.ReadFile(manifestNodeSpecGoldenPath(t))
	if err != nil {
		t.Fatalf("读取 canvas node spec golden 失败: %v", err)
	}
	var golden map[string]any
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatalf("node spec golden 不是合法 JSON: %v", err)
	}

	wantKeys := []string{"hash", "nodes", "schemaVersion"}
	gotKeys := make([]string, 0, len(golden))
	for key := range golden {
		gotKeys = append(gotKeys, key)
	}
	sort.Strings(gotKeys)
	if !reflect.DeepEqual(gotKeys, wantKeys) {
		t.Fatalf("小表只应包含 %v，实际 %v", wantKeys, gotKeys)
	}

	builtRaw, err := MarshalNodeSpecTable(BuildManifest(BuiltinRegistry()))
	if err != nil {
		t.Fatalf("序列化 node spec 失败: %v", err)
	}
	var built map[string]any
	if err := json.Unmarshal(builtRaw, &built); err != nil {
		t.Fatalf("node spec 序列化结果不是合法 JSON: %v", err)
	}
	if !reflect.DeepEqual(built, golden) {
		t.Fatal("node spec 与 golden 逐字段不一致")
	}
	wantBytes := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if got := string(manifestNodeSpecIndent(builtRaw)); got != wantBytes {
		t.Fatalf("node spec 与 golden 的规范化字节不一致（字段顺序/缩进漂移）")
	}
}

// TestNodeSpecTableIsFarSmallerThanManifest 证明小表确实不是把全量换个文件名：
// 常量层要切掉的是 540KB 的字段表，小表必须小一个数量级以上。
func TestNodeSpecTableIsFarSmallerThanManifest(t *testing.T) {
	manifest := BuildManifest(BuiltinRegistry())
	small, err := MarshalNodeSpecTable(manifest)
	if err != nil {
		t.Fatalf("序列化 node spec 失败: %v", err)
	}
	full, err := MarshalManifest(manifest)
	if err != nil {
		t.Fatalf("序列化 manifest 失败: %v", err)
	}
	if len(small)*20 > len(full) {
		t.Fatalf("小表 %d 字节，全量 %d 字节，小表过大", len(small), len(full))
	}

	var table map[string]any
	if err := json.Unmarshal(small, &table); err != nil {
		t.Fatalf("node spec 不是合法 JSON: %v", err)
	}
	for _, key := range []string{"types", "agentTypes", "documentFields", "taskContract", "fields", "patchFields"} {
		if _, ok := table[key]; ok {
			t.Fatalf("小表不应包含 %q", key)
		}
	}
}
