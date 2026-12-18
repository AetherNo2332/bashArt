package main

import (
	"go/ast"
	"go/token"
	"strconv"
)

// packageStringConsts evaluates package-level string constants of pkg so guards
// can see a SQL query (or a regexp pattern) assembled from named consts. Only
// constant expressions are resolved; variables are deliberately not followed.
func packageStringConsts(pkg *Package) map[string]string {
	consts := map[string]string{}
	for pass := 0; pass < 4; pass++ {
		changed := false
		for _, sf := range pkg.Files {
			for _, d := range sf.AST.Decls {
				gd, ok := d.(*ast.GenDecl)
				if !ok || gd.Tok != token.CONST {
					continue
				}
				for _, spec := range gd.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					for i, name := range vs.Names {
						if i >= len(vs.Values) || name.Name == "_" {
							continue
						}
						value, ok := evalConstString(vs.Values[i], consts)
						if !ok {
							continue
						}
						if old, seen := consts[name.Name]; seen && old == value {
							continue
						}
						consts[name.Name] = value
						changed = true
					}
				}
			}
		}
		if !changed {
			break
		}
	}
	return consts
}

// evalConstString folds a constant string expression: literals, parentheses,
// `+` concatenation and identifiers bound to package-level string constants.
func evalConstString(expr ast.Expr, consts map[string]string) (string, bool) {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		return unquoteGoString(e.Value)
	case *ast.ParenExpr:
		return evalConstString(e.X, consts)
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "", false
		}
		left, ok := evalConstString(e.X, consts)
		if !ok {
			return "", false
		}
		right, ok := evalConstString(e.Y, consts)
		if !ok {
			return "", false
		}
		return left + right, true
	case *ast.Ident:
		value, ok := consts[e.Name]
		return value, ok
	}
	return "", false
}

func unquoteGoString(literal string) (string, bool) {
	value, err := strconv.Unquote(literal)
	if err != nil {
		return "", false
	}
	return value, true
}

// walkConstStrings visits every constant string expression in node exactly
// once. A maximal `+` chain is folded (with package consts) and visited as one
// string; a chain that cannot be folded is walked part by part. singleLiteral
// is true only for a lone string literal, whose intra-string offset maps 1:1 to
// source lines; a folded expression may pull newlines from constants in other
// files, so its line is reported at the expression start instead.
func walkConstStrings(node ast.Node, consts map[string]string, visit func(value string, pos token.Pos, singleLiteral bool)) {
	if node == nil {
		return
	}
	switch n := node.(type) {
	case *ast.BinaryExpr:
		if n.Op == token.ADD {
			if value, ok := evalConstString(n, consts); ok {
				visit(value, n.Pos(), false)
				return
			}
		}
	case *ast.BasicLit:
		if n.Kind == token.STRING {
			if value, ok := unquoteGoString(n.Value); ok {
				visit(value, n.Pos(), true)
			}
		}
		return
	}
	ast.Inspect(node, func(child ast.Node) bool {
		if child == nil || child == node {
			return true
		}
		walkConstStrings(child, consts, visit)
		return false
	})
}
