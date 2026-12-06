package architecture

// This opt-in generator refreshes app_shrink_baseline.json from a trusted Git
// revision, never from the working tree. Run from backend/:
//
//   ARCH_APP_SHRINK_REV=<sha> go test ./internal/architecture \
//     -run TestWriteAppShrinkBaselineFromRevision
//
// The generated file must be reviewed and committed; the normal check never
// writes it.

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestWriteAppShrinkBaselineFromRevision(t *testing.T) {
	rev := strings.TrimSpace(os.Getenv("ARCH_APP_SHRINK_REV"))
	if rev == "" {
		t.Skip("set ARCH_APP_SHRINK_REV to a reviewed commit to regenerate the app shrink baseline")
	}
	if strings.Trim(rev, "0") == "" || strings.HasPrefix(rev, "-") {
		t.Fatalf("invalid revision %q", rev)
	}
	root, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		t.Fatalf("git root: %v", err)
	}
	archive, err := exec.Command("git", "-C", strings.TrimSpace(string(root)), "archive", rev, "backend").Output()
	if err != nil {
		t.Fatalf("git archive %s: %v", rev, err)
	}
	dir := t.TempDir()
	if err := extractTar(archive, dir); err != nil {
		t.Fatal(err)
	}
	metrics, err := ScanAppShrink(filepath.Join(dir, "backend"))
	if err != nil {
		t.Fatal(err)
	}
	baseline := AppShrinkBaseline{Version: 1}
	for _, metric := range metrics {
		reason := "app 收缩棘轮：只能下调或删除；新增代码必须落到所属域包并由 cmd/server 组合"
		if strings.HasSuffix(metric.ID, appShrinkExportsSuffix) {
			reason = "app 收缩棘轮：导出声明只能减少；新 API 必须落到所属域包"
		}
		baseline.Allowances = append(baseline.Allowances, AppShrinkAllowance{ID: metric.ID, Value: metric.Value, Reason: reason})
	}
	sort.Slice(baseline.Allowances, func(i, j int) bool { return baseline.Allowances[i].ID < baseline.Allowances[j].ID })
	body, err := encodeAppShrinkBaseline(baseline)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("app_shrink_baseline.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	fmt.Printf("wrote %d app shrink allowances from %s\n", len(baseline.Allowances), rev)
}

func encodeAppShrinkBaseline(baseline AppShrinkBaseline) ([]byte, error) {
	var body bytes.Buffer
	body.WriteString("{\n  \"version\": 1,\n  \"allowances\": [\n")
	for i, row := range baseline.Allowances {
		encoded, err := json.Marshal(row)
		if err != nil {
			return nil, err
		}
		body.WriteString("    ")
		body.Write(encoded)
		if i < len(baseline.Allowances)-1 {
			body.WriteByte(',')
		}
		body.WriteByte('\n')
	}
	body.WriteString("  ]\n}\n")
	return body.Bytes(), nil
}

func extractTar(body []byte, dir string) error {
	reader := tar.NewReader(bytes.NewReader(body))
	for {
		header, err := reader.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		clean := filepath.Clean(filepath.FromSlash(header.Name))
		if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return fmt.Errorf("unsafe archive path %q", header.Name)
		}
		if header.Typeflag != tar.TypeReg {
			continue
		}
		target := filepath.Join(dir, clean)
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		data, err := io.ReadAll(reader)
		if err != nil {
			return err
		}
		if err := os.WriteFile(target, data, 0o600); err != nil {
			return err
		}
	}
}
