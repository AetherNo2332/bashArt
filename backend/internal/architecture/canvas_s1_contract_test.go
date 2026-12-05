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
