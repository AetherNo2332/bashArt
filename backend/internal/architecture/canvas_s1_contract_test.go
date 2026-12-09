package architecture

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCanvasS1ProductionNoLegacyPayloadColumn guards S1-4 completion boundaries:
//   - model.CanvasProject must not reintroduce PayloadJSON / payload_json;
//   - production Go files outside migrations and HasColumn legacy fallbacks must not read or write canvas_projects.payload_json;
//   - direct canvas_projects mutations in production code stay confined to internal/canvas/commands, internal/repository, and internal/database.
func TestCanvasS1ProductionNoLegacyPayloadColumn(t *testing.T) {
	root := filepath.Join("..", "..")
	fset := token.NewFileSet()
	readOnlyFallbackFiles := map[string]bool{
		"internal/repository/repository.go":             true,
		"internal/repository/resource_cleanup.go":       true,
		"internal/repository/project_workbench_read.go": true,
	}

	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !InScope(rel) {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		file, err := parser.ParseFile(fset, path, src, 0)
		if err != nil {
			return err
		}

		if strings.HasPrefix(rel, "internal/model/") {
			assertCanvasProjectModelClean(t, rel, file)
		}

		text := string(src)
		if !strings.HasPrefix(rel, "internal/database/") && !readOnlyFallbackFiles[rel] {
			if strings.Contains(text, `"canvas_projects"`) && strings.Contains(text, `"payload_json"`) {
				t.Errorf("%s references both canvas_projects and payload_json outside migrations", rel)
			}
			ast.Inspect(file, func(node ast.Node) bool {
				sel, ok := node.(*ast.SelectorExpr)
				if ok && sel.Sel.Name == "PayloadJSON" {
					if ident, ok := sel.X.(*ast.Ident); ok && strings.Contains(strings.ToLower(ident.Name), "canvas") {
						t.Errorf("%s reads/writes legacy canvas selector %s.PayloadJSON", rel, ident.Name)
					}
				}
				return true
			})
		}

		if !strings.HasPrefix(rel, "internal/database/") &&
			!strings.HasPrefix(rel, "internal/canvas/commands/") &&
			!strings.HasPrefix(rel, "internal/repository/") {
			ast.Inspect(file, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				switch sel.Sel.Name {
				case "Table":
					for _, arg := range call.Args {
						if lit, ok := arg.(*ast.BasicLit); ok && lit.Value == `"canvas_projects"` {
							t.Errorf("%s directly accesses table canvas_projects outside commands/repository", rel)
						}
					}
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestCanvasSnapshotBaselineReadTruth registers the P5 option-C exception:
// CanvasSnapshot.PayloadJSON survives only as a compatibility copy for degraded
// history reads. Detail and restore must use the explicit baseline projection
// (assemble + action replay), never the legacy copy as the primary read truth.
func TestCanvasSnapshotBaselineReadTruth(t *testing.T) {
	root := filepath.Join("..", "..")
	modelSrc, err := os.ReadFile(filepath.Join(root, "internal/model/models_canvas_history.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(modelSrc), "BaselineJSON") {
		t.Error("CanvasSnapshot must expose the explicit BaselineJSON projection column")
	}

	// Explicit exception register: each entry states why the compatibility copy
	// may still be touched. Nothing outside this table may read it as truth.
	allowed := map[string]string{
		"internal/model/models_canvas_history.go": "字段声明；PayloadJSON 标为兼容副本",
		"internal/canvas/snapshots/history.go":    "写入字段行基线，同时保留兼容副本",
		"internal/canvas/canvas_history.go":       "ProjectJSON 优先，PayloadJSON 仅降级路径",
		"internal/handler/canvas_history.go":      "project 取 ProjectJSON，PayloadJSON 仅降级路径",
		"internal/repository/canvas_history.go":   "资源缺失诊断只读兼容副本，不参与文档投影",
		"internal/canvas/shot_migration.go":       "存量迁移读取旧副本，P6 退场前保留",
	}
	fset := token.NewFileSet()
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !InScope(rel) {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		file, err := parser.ParseFile(fset, path, src, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(node ast.Node) bool {
			sel, ok := node.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "PayloadJSON" {
				return true
			}
			ident, ok := sel.X.(*ast.Ident)
			if !ok || ident.Name != "snapshot" {
				return true
			}
			if _, registered := allowed[rel]; !registered {
				t.Errorf("%s reads CanvasSnapshot.PayloadJSON outside the P5 compatibility exception register", rel)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	handlerSrc, err := os.ReadFile(filepath.Join(root, "internal/handler/canvas_history.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(handlerSrc), `"project": json.RawMessage(snapshot.PayloadJSON)`) {
		t.Error("history detail must not return snapshot.PayloadJSON as the project document")
	}
	if !strings.Contains(string(handlerSrc), "snapshot.ProjectJSON") {
		t.Error("history detail must consume the assembled+replayed projection")
	}
	if !strings.Contains(string(handlerSrc), `"project": project`) {
		t.Error("history detail response shape must keep a project document field")
	}
}

func assertCanvasProjectModelClean(t *testing.T, rel string, file *ast.File) {
	t.Helper()
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gen.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || ts.Name.Name != "CanvasProject" {
				continue
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				continue
			}
			for _, field := range st.Fields.List {
				for _, name := range field.Names {
					if name.Name == "PayloadJSON" {
						t.Errorf("%s defines removed field CanvasProject.PayloadJSON", rel)
					}
				}
				if field.Tag != nil && strings.Contains(field.Tag.Value, "payload_json") {
					t.Errorf("%s keeps removed tag payload_json on CanvasProject: %s", rel, field.Tag.Value)
				}
			}
		}
	}
}
