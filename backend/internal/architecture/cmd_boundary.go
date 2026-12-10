package architecture

import (
	"go/ast"
	"sort"
	"strconv"
	"strings"
)

func isBootstrapSource(rel string) bool {
	return strings.HasPrefix(rel, "cmd/server/bootstrap/")
}

func (s *scanner) cmdBoundaryFindings(src *source) []Finding {
	findings := []Finding{}
	domains := map[string]bool{}
	repository := false
	for _, spec := range src.file.Imports {
		imported, _ := strconv.Unquote(spec.Path.Value)
		rest := strings.TrimPrefix(imported, s.module+"/")
		top := layerOf(rest)
		repository = repository || top == roleRepository
		if packageRoleOf(top) == roleBusinessDomain {
			domains[top] = true
		}
	}
	if repository && len(domains) > 1 {
		findings = append(findings, Finding{ID: src.path + ":cmd_mixed_domains", Rule: "cmd_mixed_domains", Value: len(domains), Limit: 1, Detail: "bootstrap repository adapter spans multiple business domains; split domain adapters"})
	}
	for _, decl := range src.file.Decls {
		switch typed := decl.(type) {
		case *ast.FuncDecl:
			if s.containsGormDB(typed.Type, src, map[string]bool{}) {
				findings = append(findings, cmdPersistenceFinding(src.path, functionName(typed)))
			}
		case *ast.GenDecl:
			for _, spec := range typed.Specs {
				if typ, ok := spec.(*ast.TypeSpec); ok && s.containsGormDB(typ.Type, src, map[string]bool{}) {
					findings = append(findings, cmdPersistenceFinding(src.path, typ.Name.Name))
				}
			}
		}
	}
	sort.Slice(findings, func(i, j int) bool { return findings[i].ID < findings[j].ID })
	return findings
}

func cmdPersistenceFinding(file, symbol string) Finding {
	return Finding{ID: file + ":boundary:" + symbol, Rule: "cmd_persistence_boundary", Value: 1, Detail: "bootstrap declaration passes a GORM DB across a boundary; use a narrow persistence port"}
}

func (s *scanner) containsGormDB(expr ast.Expr, src *source, seen map[string]bool) bool {
	if expr == nil {
		return false
	}
	if isGormDBType(expr, src) {
		return true
	}
	if inst, body, owner, key, ok := s.instantiate(expr, src); ok {
		if seen[key] {
			return false
		}
		seen[key] = true
		defer delete(seen, key)
		return inst.containsGormDB(body, owner, seen)
	}
	if resolved, owner, key, ok := s.resolve(expr, src); ok {
		if seen[key] {
			return false
		}
		seen[key] = true
		defer delete(seen, key)
		return s.containsGormDB(resolved, owner, seen)
	}
	if str, ok := expr.(*ast.StructType); ok {
		for _, field := range str.Fields.List {
			if s.containsGormDB(field.Type, src, seen) {
				return true
			}
		}
		return false
	}
	if iface, ok := expr.(*ast.InterfaceType); ok {
		for _, field := range iface.Methods.List {
			if s.containsGormDB(field.Type, src, seen) {
				return true
			}
		}
		return false
	}
	for _, child := range expressionChildren(expr) {
		if s.containsGormDB(child, src, seen) {
			return true
		}
	}
	return false
}

func isGormDBType(expr ast.Expr, src *source) bool {
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		name, ok := sel.X.(*ast.Ident)
		return ok && src.imports[name.Name] == "gorm.io/gorm" && sel.Sel.Name == "DB"
	}
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == "DB" && src.imports["."] == "gorm.io/gorm"
}
