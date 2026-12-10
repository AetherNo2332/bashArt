package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"yingce/backend/internal/architecture"
)

func writeEmptyCmdManifests(write func(string, string)) {
	write("backend/"+cmdBootstrapManifest, `{"version":1,"files":[],"total_lines":0}`)
	write("backend/"+cmdCompositionManifest, `{"version":1,"allowances":[]}`)
}

func requireCmdRule(t *testing.T, findings []architecture.Finding, err error, rule string) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range findings {
		if finding.Rule == rule {
			return
		}
	}
	t.Fatalf("missing %s in %+v", rule, findings)
}

func TestCmdBootstrapRejectsCrossRevisionGrowth(t *testing.T) {
	for _, kind := range []string{"new file", "existing file lines"} {
		t.Run(kind, func(t *testing.T) {
			f := newRepoFixture(t)
			f.write("backend/cmd/server/bootstrap/keep.go", "package bootstrap\n")
			f.write("backend/"+cmdBootstrapManifest,
				`{"version":1,"files":["cmd/server/bootstrap/keep.go"],"total_lines":1}`)
			base := f.commit()
			if err := run(base, false); err != nil {
				t.Fatalf("reviewed bootstrap manifest rejected: %v", err)
			}
			rule := "cmd_bootstrap_shrink_lines"
			if kind == "new file" {
				f.write("backend/cmd/server/bootstrap/added.go", "package bootstrap\n")
				f.write("backend/"+cmdBootstrapManifest,
					`{"version":1,"files":["cmd/server/bootstrap/keep.go","cmd/server/bootstrap/added.go"],"total_lines":2}`)
				rule = "cmd_bootstrap_shrink_file_new"
			} else {
				f.write("backend/cmd/server/bootstrap/keep.go", "package bootstrap\n// growth\n")
				f.write("backend/"+cmdBootstrapManifest,
					`{"version":1,"files":["cmd/server/bootstrap/keep.go"],"total_lines":2}`)
			}
			findings, err := checkCmdBootstrapShrink(filepath.Join(f.root, "backend"), base)
			requireCmdRule(t, findings, err, rule)
			if run(base, false) == nil {
				t.Fatal("code and bootstrap manifest grew together without rejection")
			}
		})
	}
}

func TestCmdCompositionRejectsCrossRevisionGrowth(t *testing.T) {
	for _, kind := range []string{"new allowance", "increased allowance"} {
		t.Run(kind, func(t *testing.T) {
			f := newRepoFixture(t)
			code := "package main\ntype Dependencies struct { A, B, C, D, E, F, G, H, I, J, K int }\n"
			manifest := func(max string) string {
				return `{"version":1,"allowances":[{"id":"cmd/server/main.go:type:Dependencies:struct:1:cmd_god_struct","max":` +
					max + `,"reason":"reviewed composition debt"}]}`
			}
			if kind == "increased allowance" {
				f.write("backend/cmd/server/main.go", code)
				f.write("backend/"+cmdCompositionManifest, manifest("11"))
			}
			base := f.commit()
			if err := run(base, false); err != nil {
				t.Fatalf("reviewed composition manifest rejected: %v", err)
			}
			if kind == "increased allowance" {
				code = strings.Replace(code, "K int", "K, L int", 1)
				f.write("backend/"+cmdCompositionManifest, manifest("12"))
			} else {
				f.write("backend/"+cmdCompositionManifest, manifest("11"))
			}
			f.write("backend/cmd/server/main.go", code)
			findings, err := checkCmdComposition(filepath.Join(f.root, "backend"), base)
			requireCmdRule(t, findings, err, "baseline_change")
			if run(base, false) == nil {
				t.Fatal("code and composition allowance grew together without rejection")
			}
		})
	}
}

func TestCmdGuardsMissingCurrentManifestFailsClosed(t *testing.T) {
	for _, rel := range []string{cmdBootstrapManifest, cmdCompositionManifest} {
		t.Run(rel, func(t *testing.T) {
			f := newRepoFixture(t)
			base := f.commit()
			if err := os.Remove(filepath.Join(f.root, "backend", rel)); err != nil {
				t.Fatal(err)
			}
			if err := run(base, false); err == nil || !strings.Contains(err.Error(), filepath.Base(rel)) {
				t.Fatalf("missing current manifest must fail closed: %v", err)
			}
		})
	}
}

func TestCmdGuardsFirstIntroductionRequiresValidBase(t *testing.T) {
	f := newRepoFixture(t)
	for _, rel := range []string{cmdBootstrapManifest, cmdCompositionManifest} {
		if err := os.Remove(filepath.Join(f.root, "backend", rel)); err != nil {
			t.Fatal(err)
		}
	}
	base := f.commit()
	writeEmptyCmdManifests(f.write)
	if err := run(base, false); err != nil {
		t.Fatalf("first introduction at valid historical base rejected: %v", err)
	}
	for _, check := range []func(string, string) ([]architecture.Finding, error){checkCmdBootstrapShrink, checkCmdComposition} {
		for _, invalid := range []string{"", "-HEAD", "missing-revision-for-test"} {
			if _, err := check(filepath.Join(f.root, "backend"), invalid); err == nil {
				t.Fatalf("invalid base %q treated as first introduction", invalid)
			}
		}
	}
}

func TestCmdBootstrapFirstManifestUsesHistoricalSources(t *testing.T) {
	for _, change := range []string{"unchanged", "new file", "more lines"} {
		t.Run(change, func(t *testing.T) {
			f := newRepoFixture(t)
			if err := os.Remove(filepath.Join(f.root, "backend", cmdBootstrapManifest)); err != nil {
				t.Fatal(err)
			}
			f.write("backend/cmd/server/bootstrap/keep.go", "package bootstrap\n")
			base := f.commit()
			switch change {
			case "new file":
				f.write("backend/cmd/server/bootstrap/added.go", "package bootstrap\n")
			case "more lines":
				f.write("backend/cmd/server/bootstrap/keep.go", "package bootstrap\n// growth\n")
			}
			backend := filepath.Join(f.root, "backend")
			current, err := architecture.ScanCmdBootstrapShrink(backend)
			if err != nil {
				t.Fatal(err)
			}
			body, err := json.Marshal(current)
			if err != nil {
				t.Fatal(err)
			}
			f.write("backend/"+cmdBootstrapManifest, string(body))
			f.commit() // Source and its first manifest arrive in the same commit.
			findings, err := checkCmdBootstrapShrink(backend, base)
			if change == "unchanged" {
				if err != nil || len(findings) != 0 {
					t.Fatalf("historical source inventory rejected: %+v, %v", findings, err)
				}
				return
			}
			rule := "cmd_bootstrap_shrink_lines"
			if change == "new file" {
				rule = "cmd_bootstrap_shrink_file_new"
			}
			requireCmdRule(t, findings, err, rule)
		})
	}
}

func TestCmdCompositionFirstManifestUsesHistoricalSources(t *testing.T) {
	for _, kind := range []string{"struct", "persistence", "protocol map", "mixed domains"} {
		changes := []string{"unchanged", "new allowance"}
		if kind == "struct" {
			changes = append(changes, "increased allowance")
		}
		for _, change := range changes {
			t.Run(kind+"/"+change, func(t *testing.T) {
				f := newRepoFixture(t)
				if err := os.Remove(filepath.Join(f.root, "backend", cmdCompositionManifest)); err != nil {
					t.Fatal(err)
				}
				code := "package bootstrap\ntype Dependencies struct { A, B, C, D, E, F, G, H, I, J, K int }\n"
				switch kind {
				case "persistence":
					code = "package bootstrap\nimport \"gorm.io/gorm\"\nfunc Connect(db *gorm.DB) {}\n"
				case "protocol map":
					code = "package bootstrap\nfunc Send(body map[string]any) {}\n"
				case "mixed domains":
					code = "package bootstrap\nimport (\n_ \"yingce/backend/internal/repository\"\n_ \"yingce/backend/internal/canvas\"\n_ \"yingce/backend/internal/drama\"\n)\n"
				}
				file := "backend/cmd/server/bootstrap/wiring.go"
				if change != "new allowance" {
					f.write(file, code)
				}
				base := f.commit()
				if change == "increased allowance" {
					code = strings.Replace(code, "K int", "K, L int", 1)
				}
				f.write(file, code)
				backend := filepath.Join(f.root, "backend")
				current, err := scanCmdSourceBaseline(backend)
				if err != nil {
					t.Fatal(err)
				}
				if len(current.Allowances) == 0 {
					t.Fatal("fixture produced no composition debt")
				}
				body, err := json.Marshal(current)
				if err != nil {
					t.Fatal(err)
				}
				f.write("backend/"+cmdCompositionManifest, string(body))
				f.commit()
				findings, err := checkCmdComposition(backend, base)
				if change == "unchanged" {
					if err != nil || len(findings) != 0 {
						t.Fatalf("historical source debt rejected: %+v, %v", findings, err)
					}
					return
				}
				requireCmdRule(t, findings, err, "baseline_change")
			})
		}
	}
}

func TestCmdGuardsMalformedManifestsFailClosed(t *testing.T) {
	for _, rel := range []string{cmdBootstrapManifest, cmdCompositionManifest} {
		for _, revision := range []string{"current", "base"} {
			t.Run(filepath.Base(rel)+"/"+revision, func(t *testing.T) {
				f := newRepoFixture(t)
				if revision == "base" {
					f.write("backend/"+rel, `{"version":999}`)
				}
				base := f.commit()
				if revision == "current" {
					f.write("backend/"+rel, `{"version":999}`)
				} else {
					writeEmptyCmdManifests(f.write)
				}
				if run(base, false) == nil {
					t.Fatal("malformed " + revision + " manifest accepted")
				}
			})
		}
	}
}
