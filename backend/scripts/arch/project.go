// Package main implements the zero-exemption architecture guards (G1..G8)
// described in docs/greenfield/01-slice-day0-and-w1a-spec.md §2 and in the
// reference discipline document §4A / §7 / §7.1.
//
// The guards are pure static analysis over an fs.FS tree: tests drive them with
// testing/fstest.MapFS fixtures, so every rule is proven by a negative case.
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path"
	"sort"
	"strings"
)

// Class is the top-level bucket a path belongs to.
type Class string

const (
	ClassFoundation Class = "foundation"
	ClassCapability Class = "capability"
	ClassModules    Class = "modules"
	ClassAssembly   Class = "assembly"
	ClassCmd        Class = "cmd"
	ClassScripts    Class = "scripts"
	ClassContracts  Class = "contracts"
	ClassMigrations Class = "migrations"
	ClassOther      Class = "other"
)

// SourceFile is one parsed .go file of the module.
type SourceFile struct {
	Rel     string // slash path relative to the module root, e.g. capability/audit/api/contract.go
	Dir     string // Rel without the file name
	Name    string // file name including .go
	PkgName string
	AST     *ast.File
	Fset    *token.FileSet
	IsTest  bool
}

// Package is one Go package directory.
type Package struct {
	Rel        string // directory relative to the module root
	ImportPath string // module path + "/" + Rel
	Name       string
	Files      []*SourceFile
	Tests      []*SourceFile
}

// Project is the parsed module.
type Project struct {
	FS         fs.FS
	Root       string // prefix inside FS that holds go.mod ("" when the FS root is the module root)
	Module     string
	GoMod      string
	Packages   []*Package
	byRel      map[string]*Package
	byImport   map[string]*Package
	Fset       *token.FileSet
	Migrations map[string]string // Rel -> content, only *.sql directly under migrations/
	Migration  []string          // sorted Rel list
}

// Load parses every Go file and migration of the module rooted at root inside fsys.
func Load(fsys fs.FS, root string) (*Project, error) {
	root = strings.Trim(path.Clean("/"+root), "/")
	full := func(rel string) string {
		if root == "" {
			return rel
		}
		return path.Join(root, rel)
	}

	gomod, err := fs.ReadFile(fsys, full("go.mod"))
	if err != nil {
		return nil, fmt.Errorf("read go.mod: %w", err)
	}
	module := ""
	for _, line := range strings.Split(string(gomod), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "module ") {
			module = strings.TrimSpace(strings.TrimPrefix(line, "module "))
			break
		}
	}
	if module == "" {
		return nil, fmt.Errorf("go.mod at %q has no module directive", full("go.mod"))
	}

	p := &Project{
		FS:         fsys,
		Root:       root,
		Module:     module,
		GoMod:      string(gomod),
		byRel:      map[string]*Package{},
		byImport:   map[string]*Package{},
		Fset:       token.NewFileSet(),
		Migrations: map[string]string{},
	}

	// Collect directories that contain Go files.
	dirFiles := map[string][]string{}
	err = fs.WalkDir(fsys, full("."), func(full string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(full, root)
		rel = strings.TrimPrefix(rel, "/")
		if d.IsDir() {
			if rel == "" || rel == "." {
				return nil
			}
			base := path.Base(rel)
			if skipDir(base) {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(rel, ".go") {
			return nil
		}
		dir := path.Dir(rel)
		dirFiles[dir] = append(dirFiles[dir], rel)
		return nil
	})
	if err != nil {
		return nil, err
	}

	dirs := make([]string, 0, len(dirFiles))
	for dir := range dirFiles {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)

	for _, dir := range dirs {
		names := dirFiles[dir]
		sort.Strings(names)
		pkg := &Package{Rel: dir, ImportPath: joinImport(module, dir)}
		for _, rel := range names {
			body, err := fs.ReadFile(fsys, full(rel))
			if err != nil {
				return nil, err
			}
			af, err := parser.ParseFile(p.Fset, rel, body, parser.ParseComments)
			if err != nil {
				return nil, fmt.Errorf("parse %s: %w", rel, err)
			}
			sf := &SourceFile{
				Rel:     rel,
				Dir:     dir,
				Name:    path.Base(rel),
				PkgName: af.Name.Name,
				AST:     af,
				Fset:    p.Fset,
				IsTest:  strings.HasSuffix(rel, "_test.go"),
			}
			if sf.IsTest {
				pkg.Tests = append(pkg.Tests, sf)
			} else {
				pkg.Files = append(pkg.Files, sf)
			}
		}
		if pkg.Name == "" && len(pkg.Files) > 0 {
			pkg.Name = pkg.Files[0].PkgName
		}
		p.Packages = append(p.Packages, pkg)
		p.byRel[dir] = pkg
		p.byImport[pkg.ImportPath] = pkg
	}

	// Migrations live directly under migrations/.
	migDir := full("migrations")
	entries, err := fs.ReadDir(fsys, migDir)
	if err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
				continue
			}
			rel := path.Join("migrations", e.Name())
			body, err := fs.ReadFile(fsys, path.Join(migDir, e.Name()))
			if err != nil {
				return nil, err
			}
			p.Migrations[rel] = string(body)
			p.Migration = append(p.Migration, rel)
		}
		sort.Strings(p.Migration)
	}
	return p, nil
}

func skipDir(base string) bool {
	switch base {
	case ".git", "node_modules", "vendor", "testdata", "dist", "build":
		return true
	}
	return strings.HasPrefix(base, ".") || strings.HasPrefix(base, "_")
}

func joinImport(module, dir string) string {
	if dir == "" || dir == "." {
		return module
	}
	return module + "/" + dir
}

// DAG returns the declared same-domain facade edges as "domain from to" keys.
// The registry lives in scripts/arch/dag.txt; a missing file means "no facade
// edges declared", which fails closed.
func (p *Project) DAG() map[string]bool {
	out := map[string]bool{}
	body, err := fs.ReadFile(p.FS, path.Join(p.Root, "scripts/arch/dag.txt"))
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 3 {
			continue
		}
		out[fields[0]+" "+fields[1]+" "+fields[2]] = true
	}
	return out
}

// Class returns the top-level bucket of a module-relative path.
func ClassOf(rel string) Class {
	switch {
	case rel == "" || rel == ".":
		return ClassOther
	}
	first := rel
	if i := strings.IndexByte(rel, '/'); i >= 0 {
		first = rel[:i]
	}
	switch first {
	case "foundation":
		return ClassFoundation
	case "capability":
		return ClassCapability
	case "modules":
		return ClassModules
	case "assembly":
		return ClassAssembly
	case "cmd":
		return ClassCmd
	case "scripts":
		return ClassScripts
	case "contracts":
		return ClassContracts
	case "migrations":
		return ClassMigrations
	}
	return ClassOther
}

// Package returns the package whose directory is rel.
func (p *Project) Package(rel string) *Package { return p.byRel[rel] }

// HasPackageUnder reports whether any package lives at dir or below it.
func (p *Project) HasPackageUnder(dir string) bool {
	for _, pkg := range p.Packages {
		if pkg.Rel == dir || strings.HasPrefix(pkg.Rel, dir+"/") {
			return true
		}
	}
	return false
}

// PackageByImport resolves an import path of this module to its package.
func (p *Project) PackageByImport(importPath string) *Package { return p.byImport[importPath] }

// PackagesIn returns the packages whose directory is inside prefix.
func (p *Project) PackagesIn(prefix string) []*Package {
	var out []*Package
	for _, pkg := range p.Packages {
		if strings.HasPrefix(pkg.Rel, prefix) {
			out = append(out, pkg)
		}
	}
	return out
}

// Files returns every parsed file (production and test).
func (p *Project) Files() []*SourceFile {
	var out []*SourceFile
	for _, pkg := range p.Packages {
		out = append(out, pkg.Files...)
		out = append(out, pkg.Tests...)
	}
	return out
}

// RelOfImport strips the module prefix from an import path; ok=false for
// imports outside this module.
func (p *Project) RelOfImport(importPath string) (string, bool) {
	if importPath == p.Module {
		return "", true
	}
	if strings.HasPrefix(importPath, p.Module+"/") {
		return strings.TrimPrefix(importPath, p.Module+"/"), true
	}
	return "", false
}

// DomainRoot returns "capability/<pkg>" or "modules/<domain>" for a directory
// inside one of them, and "" otherwise.
func DomainRoot(rel string) string {
	parts := strings.Split(rel, "/")
	if len(parts) < 2 {
		return ""
	}
	switch parts[0] {
	case "capability", "modules":
		return parts[0] + "/" + parts[1]
	}
	return ""
}

// Entry returns the first path segment after the domain root ("api", "store",
// "surface", or an invariant subpackage name). Empty for the domain root.
func Entry(rel string) string {
	d := DomainRoot(rel)
	if d == "" || rel == d {
		return ""
	}
	rest := strings.TrimPrefix(strings.TrimPrefix(rel, d), "/")
	if rest == "" {
		return ""
	}
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		return rest[:i]
	}
	return rest
}

// InvariantSub reports whether rel is a flattened invariant subpackage
// (capability/<pkg>/<sub> or modules/<d>/<sub>), excluding api/store/surface.
func InvariantSub(rel string) bool {
	if DomainRoot(rel) == "" {
		return false
	}
	rest := strings.TrimPrefix(rel, DomainRoot(rel))
	if rest == "" || rest[0] != '/' {
		return false
	}
	rest = rest[1:]
	if rest == "" || strings.Contains(rest, "/") {
		return false
	}
	switch rest {
	case "api", "store", "surface":
		return false
	}
	return !strings.HasPrefix(rest, ".") && !strings.HasPrefix(rest, "_")
}

// InStore reports whether rel lives under a store/ adapter directory.
func InStore(rel string) bool {
	for _, seg := range strings.Split(rel, "/") {
		if seg == "store" {
			return true
		}
	}
	return false
}

// InSurface reports whether rel lives under a surface/ adapter directory.
func InSurface(rel string) bool {
	for _, seg := range strings.Split(rel, "/") {
		if seg == "surface" {
			return true
		}
	}
	return false
}

// InAPI reports whether rel lives under an api/ contract directory.
func InAPI(rel string) bool { return Entry(rel) == "api" }

func isExported(name string) bool {
	if name == "" {
		return false
	}
	r := rune(name[0])
	return r >= 'A' && r <= 'Z'
}
