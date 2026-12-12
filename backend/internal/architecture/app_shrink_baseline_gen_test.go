package architecture

// This opt-in generator refreshes app_shrink_baseline.json from a trusted Git
// revision, never from the working tree. Run from backend/:
//
//   ARCH_APP_SHRINK_REV=<sha> go test ./internal/architecture \
//     -run TestWriteAppShrinkBaselineFromRevision
//
// The generated file must be reviewed and committed; the normal check never
// writes it. The manifest is a file inventory plus a target taken from the
// real scan; line counts and exported declarations are deliberately not
// recorded because they do not indicate whether code belongs in a domain
// package. Regeneration refuses to raise an existing target.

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
	"strconv"
	"strings"
	"testing"
)

func TestWriteAppShrinkBaselineFromRevision(t *testing.T) {
	rev := strings.TrimSpace(os.Getenv("ARCH_APP_SHRINK_REV"))
	if rev == "" {
		t.Skip("set ARCH_APP_SHRINK_REV to a reviewed commit to regenerate the app shrink inventory")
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
	production, err := ScanAppShrink(filepath.Join(dir, "backend"))
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(production)
	target := len(production)
	if previousBody, readErr := os.ReadFile("app_shrink_baseline.json"); readErr == nil {
		previous, decodeErr := DecodeAppShrinkBaseline(previousBody)
		if decodeErr != nil {
			t.Fatal(decodeErr)
		}
		if previous.Target != nil && target > *previous.Target {
			t.Fatalf("refusing to raise app shrink target from %d to %d; move files out of app first", *previous.Target, target)
		}
	}
	baseline := AppShrinkBaseline{Version: appShrinkBaselineVersion, Target: &target, Files: production}
	body, err := encodeAppShrinkBaseline(baseline)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("app_shrink_baseline.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	fmt.Printf("wrote %d app shrink inventory entries from %s (target %d)\n", len(baseline.Files), rev, target)
}

func encodeAppShrinkBaseline(baseline AppShrinkBaseline) ([]byte, error) {
	if err := validateTargetSentinel(baseline.Target, len(baseline.Files), "app shrink"); err != nil {
		return nil, err
	}
	var body bytes.Buffer
	body.WriteString("{\n  \"version\": 2,\n")
	if baseline.Target != nil {
		body.WriteString("  \"target\": " + strconv.Itoa(*baseline.Target) + ",\n")
	}
	body.WriteString("  \"files\": [\n")
	for i, file := range baseline.Files {
		encoded, err := json.Marshal(file)
		if err != nil {
			return nil, err
		}
		body.WriteString("    ")
		body.Write(encoded)
		if i < len(baseline.Files)-1 {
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
