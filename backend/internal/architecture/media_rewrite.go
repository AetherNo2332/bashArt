package architecture

import (
	"go/ast"
	"go/token"
	"path"
	"strconv"
	"strings"
)

// Only writes are candidates. Reading compatibility keys, DTO tags and
// forwarding inline bytes do not by themselves imply a remote URL rewrite.
func mediaURLRewrites(src *source, node ast.Node, report func(string)) {
	switch typed := node.(type) {
	case *ast.KeyValueExpr:
		if key := mediaOutputKey(typed.Key); key != "" && looksLikeMediaURL(src, typed.Value, 3) {
			report(key)
		}
	case *ast.AssignStmt:
		if typed.Tok != token.ASSIGN || len(typed.Lhs) != len(typed.Rhs) {
			return
		}
		for i, lhs := range typed.Lhs {
			if key := mediaOutputTarget(lhs); key != "" && looksLikeMediaURL(src, typed.Rhs[i], 3) {
				report(key)
			}
		}
	}
}

func mediaOutputTarget(expr ast.Expr) string {
	switch typed := ast.Unparen(expr).(type) {
	case *ast.IndexExpr:
		return mediaOutputKey(typed.Index)
	case *ast.SelectorExpr:
		return mediaOutputKey(typed.Sel)
	}
	return ""
}

func mediaOutputKey(expr ast.Expr) string {
	name := mediaString(expr)
	if id, ok := expr.(*ast.Ident); ok {
		name = id.Name
	}
	switch strings.ToLower(name) {
	case "dataurl", "data_url":
		return "dataUrl"
	case "previewurl", "preview_url":
		return "previewUrl"
	}
	return ""
}

func mediaString(expr ast.Expr) string {
	lit, ok := ast.Unparen(expr).(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return ""
	}
	text, _ := strconv.Unquote(lit.Value)
	return text
}

// This is bounded syntax matching. A local initializer helps recognize a
// short-lived alias or a platform resource path, without treating every string
// returned by an arbitrary helper as an upstream URL.
func looksLikeMediaURL(src *source, expr ast.Expr, depth int) bool {
	if expr == nil || depth == 0 {
		return false
	}
	switch typed := ast.Unparen(expr).(type) {
	case *ast.BasicLit:
		value := strings.ToLower(mediaString(typed))
		return strings.HasPrefix(value, "https://") || strings.HasPrefix(value, "http://")
	case *ast.Ident:
		if init := mediaInitializer(typed); init != nil {
			call, isCall := ast.Unparen(init).(*ast.CallExpr)
			if !isCall || !mediaURLName(typed.Name) {
				return looksLikeMediaURL(src, init, depth-1)
			}
			return !mediaLocalLocator(src, call)
		}
		return mediaURLName(typed.Name)
	case *ast.SelectorExpr:
		return mediaURLName(typed.Sel.Name)
	case *ast.IndexExpr:
		return mediaURLName(mediaString(typed.Index))
	case *ast.BinaryExpr:
		return typed.Op == token.ADD && looksLikeMediaURL(src, typed.X, depth-1)
	case *ast.TypeAssertExpr:
		return looksLikeMediaURL(src, typed.X, depth-1)
	case *ast.CallExpr:
		return mediaURLCall(src, typed, depth)
	}
	return false
}

func mediaInitializer(id *ast.Ident) ast.Expr {
	if id.Obj == nil {
		return nil
	}
	var names []ast.Expr
	var values []ast.Expr
	switch decl := id.Obj.Decl.(type) {
	case *ast.AssignStmt:
		names, values = decl.Lhs, decl.Rhs
	case *ast.ValueSpec:
		for _, name := range decl.Names {
			names = append(names, name)
		}
		values = decl.Values
	}
	if len(names) == len(values) {
		for i, name := range names {
			if ident, ok := name.(*ast.Ident); ok && ident.Name == id.Name {
				return values[i]
			}
		}
	}
	return nil
}

func mediaURLName(name string) bool {
	name = strings.ToLower(strings.ReplaceAll(name, "_", ""))
	return strings.HasSuffix(name, "url") && name != "dataurl" && name != "b64url"
}

func mediaURLCall(src *source, call *ast.CallExpr, depth int) bool {
	if mediaLocalLocator(src, call) {
		return false
	}
	switch target := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		return mediaURLName(target.Name) || (target.Name == "string" && len(call.Args) == 1 && looksLikeMediaURL(src, call.Args[0], depth-1))
	case *ast.SelectorExpr:
		if target.Sel.Name == "String" {
			return looksLikeMediaURL(src, target.X, depth-1)
		}
		if mediaImport(src, target.X) == "strings" && target.Sel.Name == "TrimSpace" && len(call.Args) == 1 {
			return looksLikeMediaURL(src, call.Args[0], depth-1)
		}
		return mediaURLName(target.Sel.Name)
	}
	return false
}

func mediaLocalLocator(src *source, call *ast.CallExpr) bool {
	switch target := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		return path.Dir(src.path) == "internal/app" && target.Name == "resourceFileURL"
	case *ast.SelectorExpr:
		return target.Sel.Name == "FileURL" && strings.HasSuffix(mediaImport(src, target.X), "/internal/assets")
	}
	return false
}
