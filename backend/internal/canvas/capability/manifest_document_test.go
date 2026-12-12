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

// manifest_document_test.go 锁定首屏 document 子集与全量 golden 的一致性。
//
// 两份前端产物由导出器在同一次 BuildManifest 里投影：全量表带 21 个节点类型的字段面，
// 首屏子集只带 documentFields / taskContract。这里比对“子集 = 全量的对应投影”，
// 防止某天有人给子集单独构建 registry，从而出现两份会各自漂移的声明。

const manifestDocumentGoldenRelative = "web/src/lib/canvas/canvas-document-contract.generated.json"

func manifestDocumentGoldenPath(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..", "..", "..", manifestDocumentGoldenRelative)
}

func manifestDocumentIndent(raw []byte) []byte {
	var formatted bytes.Buffer
	if err := json.Indent(&formatted, raw, "", "  "); err != nil {
		panic(err)
	}
	return append(formatted.Bytes(), '\n')
}

func TestManifestDocumentContractIsProjectionOfManifest(t *testing.T) {
	manifest := BuildManifest(BuiltinRegistry())
	projection := DocumentContractOf(manifest)

	if projection.SchemaVersion != manifest.SchemaVersion {
		t.Fatalf("schemaVersion 漂移: %q vs %q", projection.SchemaVersion, manifest.SchemaVersion)
	}
	if projection.Hash != manifest.Hash {
		t.Fatalf("hash 漂移: %q vs %q", projection.Hash, manifest.Hash)
	}
	if !reflect.DeepEqual(projection.DocumentFields, manifest.DocumentFields) {
		t.Fatal("documentFields 与全量 manifest 不一致")
	}
	if !reflect.DeepEqual(projection.TaskContract, manifest.TaskContract) {
		t.Fatal("taskContract 与全量 manifest 不一致")
	}
}

func TestManifestDocumentContractMatchesGolden(t *testing.T) {
	raw, err := os.ReadFile(manifestDocumentGoldenPath(t))
	if err != nil {
		t.Fatalf("读取 canvas document contract golden 失败: %v", err)
	}
	var golden map[string]any
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatalf("document contract golden 不是合法 JSON: %v", err)
	}

	wantKeys := []string{"documentFields", "hash", "schemaVersion", "taskContract"}
	gotKeys := make([]string, 0, len(golden))
	for key := range golden {
		gotKeys = append(gotKeys, key)
	}
	sort.Strings(gotKeys)
	if !reflect.DeepEqual(gotKeys, wantKeys) {
		t.Fatalf("首屏子集只应包含 %v，实际 %v", wantKeys, gotKeys)
	}

	builtRaw, err := MarshalDocumentContract(BuildManifest(BuiltinRegistry()))
	if err != nil {
		t.Fatalf("序列化 document contract 失败: %v", err)
	}
	var built map[string]any
	if err := json.Unmarshal(builtRaw, &built); err != nil {
		t.Fatalf("document contract 序列化结果不是合法 JSON: %v", err)
	}
	if !reflect.DeepEqual(built, golden) {
		t.Fatal("document contract 与 golden 逐字段不一致")
	}
	wantBytes := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if got := string(manifestDocumentIndent(builtRaw)); got != wantBytes {
		t.Fatalf("document contract 与 golden 的规范化字节不一致（字段顺序/缩进漂移）")
	}
}

// TestManifestDocumentContractExcludesTypeTable 证明首屏子集确实不带节点能力表，
// 否则“拆分产物”只是把同一份 540KB 换个文件名，首屏依赖并没有切断。
func TestManifestDocumentContractExcludesTypeTable(t *testing.T) {
	raw, err := MarshalDocumentContract(BuildManifest(BuiltinRegistry()))
	if err != nil {
		t.Fatalf("序列化 document contract 失败: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("document contract 不是合法 JSON: %v", err)
	}
	for _, key := range []string{"types", "agentTypes"} {
		if _, ok := doc[key]; ok {
			t.Fatalf("首屏子集不应包含 %q", key)
		}
	}
	// 全量表比首屏子集大一个数量级以上；这条断言防止子集被悄悄扩回全量。
	full, err := MarshalManifest(BuildManifest(BuiltinRegistry()))
	if err != nil {
		t.Fatalf("序列化 manifest 失败: %v", err)
	}
	if len(raw)*10 > len(full) {
		t.Fatalf("首屏子集 %d 字节，全量 %d 字节，子集过大", len(raw), len(full))
	}
}
