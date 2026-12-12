package bootstrap

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const canvasCapabilityManifestWriteEnv = "WRITE_CANVAS_CAPABILITY_MANIFEST"

const canvasCapabilityManifestRewriteCommand = canvasCapabilityManifestWriteEnv + "=1 go test ./cmd/server/bootstrap -run TestCanvasCapabilityManifestArtifactMatchesExporter -count=1"

// canvasCapabilityManifestBackendRoot 返回 go test 工作目录（本包目录）到 backend/ 的相对路径。
func canvasCapabilityManifestBackendRoot() string {
	return filepath.Join("..", "..", "..")
}

// canvasCapabilityManifestArtifactPath 指向由 export-canvas-capability-schema 生成、
// 入库供 CI 比对的 golden 文件。
func canvasCapabilityManifestArtifactPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(
		canvasCapabilityManifestBackendRoot(),
		"..",
		"web",
		"src",
		"lib",
		"canvas",
		"canvas-capability.generated.json",
	)
}

// exportCanvasCapabilityManifest 执行 B1 导出器并读取 stdout，确保比对的是导出器
// 当前真实输出，而不是测试里另写一份序列化逻辑。
func exportCanvasCapabilityManifest(t *testing.T) []byte {
	t.Helper()
	cmd := exec.Command("go", "run", "./cmd/export-canvas-capability-schema")
	cmd.Dir = canvasCapabilityManifestBackendRoot()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("运行 canvas capability 导出器失败: %v\n%s", err, stderr.String())
	}
	generated := stdout.Bytes()
	trimmed := bytes.TrimSpace(generated)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		t.Fatalf("导出器输出必须是纯 JSON（不得写行注释）: %q", generated)
	}
	var shape struct {
		SchemaVersion string            `json:"schemaVersion"`
		Types         []json.RawMessage `json:"types"`
	}
	if err := json.Unmarshal(generated, &shape); err != nil {
		t.Fatalf("导出器输出不是合法 JSON: %v", err)
	}
	if shape.SchemaVersion == "" || len(shape.Types) == 0 {
		t.Fatalf("导出器输出不完整: schemaVersion=%q types=%d", shape.SchemaVersion, len(shape.Types))
	}
	return generated
}

// compareCanvasCapabilityManifestArtifact 对 golden 与导出器输出做逐字节比对。
// 仅归一化 golden 的 CRLF，避免跨平台 checkout 造成假失败；内容差异一律视为漂移。
func compareCanvasCapabilityManifestArtifact(path string, generated []byte) error {
	stored, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("读取 canvas capability manifest golden 失败（可先运行 %s 生成）: %w", canvasCapabilityManifestRewriteCommand, err)
	}
	if strings.ReplaceAll(string(stored), "\r\n", "\n") != string(generated) {
		return fmt.Errorf("canvas-capability.generated.json 与导出器输出不一致；请运行 %s 重新生成", canvasCapabilityManifestRewriteCommand)
	}
	return nil
}

// TestCanvasCapabilityManifestArtifactMatchesExporter 守住导出器与入库 golden 的一致性：
// Go registry 改动后忘记重新生成时，这个用例必须失败。
//
// 更新方式：WRITE_CANVAS_CAPABILITY_MANIFEST=1 go test ./cmd/server/bootstrap -run TestCanvasCapabilityManifestArtifactMatchesExporter -count=1
func TestCanvasCapabilityManifestArtifactMatchesExporter(t *testing.T) {
	generated := exportCanvasCapabilityManifest(t)
	path := canvasCapabilityManifestArtifactPath(t)
	if os.Getenv(canvasCapabilityManifestWriteEnv) == "1" {
		if err := os.WriteFile(path, generated, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("已写入 %s（%d bytes）", path, len(generated))
		return
	}
	if err := compareCanvasCapabilityManifestArtifact(path, generated); err != nil {
		t.Fatal(err)
	}
}

// TestCanvasCapabilityManifestArtifactDetectsDrift 证明导出器输出漂移会被比对逻辑
// 捕获并给出重写命令；用临时文件模拟漂移，不 mutate 入库 golden。
func TestCanvasCapabilityManifestArtifactDetectsDrift(t *testing.T) {
	path := filepath.Join(t.TempDir(), "canvas-capability.generated.json")
	canonical := []byte("{\n  \"schemaVersion\": \"canvas-capabilities/v1\"\n}\n")
	if err := os.WriteFile(path, canonical, 0o644); err != nil {
		t.Fatal(err)
	}
	drifted := []byte("{\n  \"schemaVersion\": \"canvas-capabilities/v2\"\n}\n")
	err := compareCanvasCapabilityManifestArtifact(path, drifted)
	if err == nil {
		t.Fatal("导出器输出漂移未被比对逻辑捕获")
	}
	if !strings.Contains(err.Error(), canvasCapabilityManifestRewriteCommand) {
		t.Fatalf("漂移错误应提示重写命令，实际为: %v", err)
	}
}
