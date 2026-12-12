package contract

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	// writeGenerationContractArtifactEnv 打开重写模式，与
	// WRITE_CANVAS_CAPABILITY_MANIFEST 同一约定：CI 只比对，不静默重写。
	writeGenerationContractArtifactEnv = "WRITE_GENERATION_CONTRACT_ARTIFACT"

	generationContractRewriteCommand = writeGenerationContractArtifactEnv + "=1 go test ./internal/canvas/contract -run TestGenerationContractArtifactMatchesDeclaration -count=1"
)

// generationContractArtifactPath 指向由 go run ./generate 生成、入库供 CI 比对的
// TypeScript 声明产物。
func generationContractArtifactPath(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..", "..", "..", "web", "src", "lib", "canvas", "generation-contract.generated.ts")
}

// compareGenerationContractArtifact 逐字节比对产物与当前声明。只归一化入库文件的
// CRLF，避免跨平台 checkout 造成假失败；内容差异一律视为漂移。
func compareGenerationContractArtifact(path string, generated string) error {
	stored, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("读取 generation-contract.generated.ts 失败（可先运行 %s 生成）: %w", generationContractRewriteCommand, err)
	}
	if strings.ReplaceAll(string(stored), "\r\n", "\n") != generated {
		return fmt.Errorf("generation-contract.generated.ts 与 TypeScriptDeclaration() 输出不一致；请运行 %s 重新生成", generationContractRewriteCommand)
	}
	return nil
}

// TestGenerationContractArtifactMatchesDeclaration 守住产物与 Go 契约的一致性：
// 改动 Options/GenerationSettings 或反射产物格式后忘记重新生成时，这个用例必须失败。
//
// 更新方式：WRITE_GENERATION_CONTRACT_ARTIFACT=1 go test ./internal/canvas/contract -run TestGenerationContractArtifactMatchesDeclaration -count=1
func TestGenerationContractArtifactMatchesDeclaration(t *testing.T) {
	generated := TypeScriptDeclaration()
	path := generationContractArtifactPath(t)
	if os.Getenv(writeGenerationContractArtifactEnv) == "1" {
		if err := os.WriteFile(path, []byte(generated), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("已写入 %s（%d bytes）", path, len(generated))
		return
	}
	if err := compareGenerationContractArtifact(path, generated); err != nil {
		t.Fatal(err)
	}
}

// TestGenerationContractArtifactDetectsDrift 证明漂移会被比对逻辑捕获并给出重写命令，
// 用临时文件模拟，不 mutate 入库产物。
func TestGenerationContractArtifactDetectsDrift(t *testing.T) {
	path := filepath.Join(t.TempDir(), "generation-contract.generated.ts")
	if err := os.WriteFile(path, []byte("export const GENERATION_CONTRACT_VERSION = 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := compareGenerationContractArtifact(path, "export const GENERATION_CONTRACT_VERSION = 2;\n")
	if err == nil {
		t.Fatal("产物漂移未被比对逻辑捕获")
	}
	if !strings.Contains(err.Error(), generationContractRewriteCommand) {
		t.Fatalf("漂移错误应提示重写命令，实际为: %v", err)
	}
}

// TestOptionFieldsCarryNoCanvasMirrorKeys 锁定本批的裁决：选项字段只映射任务侧键，
// 不再映射画布节点键。节点不再是模型能力选项的持有者。
func TestOptionFieldsCarryNoCanvasMirrorKeys(t *testing.T) {
	declaration := TypeScriptDeclaration()
	if strings.Contains(declaration, "\"node\":") {
		t.Fatalf("GENERATION_OPTION_FIELDS 仍带 node 键:\n%s", declaration)
	}
	for _, key := range LegacyNodeOptionKeys {
		if strings.Contains(declaration, "\"node\": \""+key+"\"") {
			t.Fatalf("历史平铺键 %q 仍出现在产物中", key)
		}
	}
}
