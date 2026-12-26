package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

// arch runs the zero-exemption architecture guards G1..G8 over this module.
//
//	cd backend
//	go run ./scripts/arch                 # G1..G6 + G8 static sweep
//	go run ./scripts/arch --isolated      # G1..G8 (builds and race-tests every package)
//	go run ./scripts/arch --decl          # also run the declaration stale checks (DEBT-DECL-01)
//	go run ./scripts/arch --scope capability/identity
//	go run ./scripts/arch --list-rules    # the registered rules, then exit
//
// Exit code 1 on any finding. There is no baseline file and no ignore list.
func main() {
	root := flag.String("root", "", "module root (default: nearest ancestor of cwd holding go.mod)")
	scope := flag.String("scope", "", "only report findings under this module-relative path")
	isolated := flag.Bool("isolated", false, "also run G7: go build + go test -race per foundation/capability/modules package")
	decl := flag.Bool("decl", false, "also run G5-DECL-STALE: the registered declaration staleness checks (backend tests + frontend checks)")
	listRules := flag.Bool("list-rules", false, "print the registered guard rules and exit")
	jsonOut := flag.Bool("json", false, "emit findings as JSON")
	quiet := flag.Bool("quiet", false, "print only failures")
	flag.Parse()

	if *listRules {
		for _, line := range listRulesLines() {
			fmt.Println(line)
		}
		return
	}

	moduleDir := *root
	if moduleDir == "" {
		dir, err := moduleDirFromCWD()
		if err != nil {
			fail(err)
		}
		moduleDir = dir
	}
	abs, err := filepath.Abs(moduleDir)
	if err == nil {
		moduleDir = abs
	}

	fsys := os.DirFS(moduleDir)
	p, err := Load(fsys, "")
	if err != nil {
		fail(err)
	}

	var findings []Finding
	perRule := map[string]int{}
	for _, r := range rules() {
		got := filterScope(r.Run(p), *scope)
		perRule[r.ID] = len(got)
		findings = append(findings, got...)
	}
	// Advisory only (AGENTS.md §3.3): emits `arch: observe:` hints and never
	// appends a Finding or changes the exit code.
	if !*jsonOut {
		runAlignmentAdvisory(p, *scope)
		runLikeAdvisory(p, *scope)
		runIdemHashAdvisory(p, *scope)
		runObjectKeyAdvisory(p, *scope)
		runPathTraversalAdvisory(p, *scope)
		runSubpackageObserveAdvisory(p, *scope)
		runAxisDeclarationAdvisory(p, *scope)
		runRouteAuthAdvisory(p, *scope)
		runBigFileAdvisory(p, *scope)
		runContractShapeAdvisory(p, *scope)
		runProjectionWireAdvisory(p, *scope)
	}

	if *isolated {
		targets, err := isolatedTargets(fsys, "")
		if err != nil {
			fail(err)
		}
		// The printed target count must describe what is actually built, so
		// the scope is applied before the count is printed.
		scoped := scopedTargets(targets, *scope)
		if len(scoped) == 0 {
			findings = append(findings, Finding{Rule: ruleIsolatedBuild, Path: ".", Detail: "no build targets found: foundation/, capability/ or modules/ is empty, or the scope matches no package"})
		} else if !*quiet && !*jsonOut {
			fmt.Printf("arch: G7 isolated build over %d targets\n", len(scoped))
		}
		progress := func(msg string) {
			if !*jsonOut {
				fmt.Println(msg)
			}
		}
		got := runIsolated(moduleDir, scoped, *scope, progress)
		perRule[ruleIsolatedBuild] = len(got)
		findings = append(findings, got...)
	}

	// DEBT-DECL-01: the declaration stale checks are test runs, so they only
	// execute when asked, exactly like G7. Without --decl the status stays
	// SKIPPED instead of pretending the checks passed.
	if *decl {
		progress := func(msg string) {
			if !*jsonOut {
				fmt.Println(msg)
			}
		}
		got := runDeclarationStaleChecks(p, moduleDir, progress)
		perRule[ruleDeclStale] = len(got)
		findings = append(findings, got...)
	}

	sortFindings(findings)

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(findings)
		if len(findings) > 0 {
			os.Exit(1)
		}
		return
	}

	if !*quiet {
		fmt.Printf("arch: module %s (%s)\n", p.Module, moduleDir)
		for _, r := range rules() {
			fmt.Printf("arch: %s %-46s %s\n", r.ID, r.Desc, ruleStatus(r.ID, perRule[r.ID], *isolated, *decl))
		}
	}
	for _, f := range findings {
		fmt.Println("  " + f.String())
	}
	if len(findings) > 0 {
		fmt.Printf("arch: FAIL (%d findings)\n", len(findings))
		os.Exit(1)
	}
	fmt.Println("arch: OK (0 findings, no baseline, no exemptions)")
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "arch:", err)
	os.Exit(2)
}
