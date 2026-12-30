package main

import (
	"fmt"
	"go/ast"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Declaration-ledger staleness executor (DEBT-DECL-01).
//
// docs/design/gen2/declaration-ledger.md §1 requires three pieces for every
// cross-end declaration list: one source of truth, a byte-stable generation
// command, and a stale check plus a hand-written-copy guard. Every stale check
// already exists, and the in-repo workflow .github/workflows/guards.yml
// (commit 255ea65e4) defines the CI job that runs `arch --quiet`, `arch --decl`
// and `bun run verify`. The branch has not been pushed to the remote and
// Actions has never run (H-USER-02), so until the first green run a check still
// executes only when a human types the command (declaration-ledger.md §8.2,
// DEBT-DECL-01: pending re-check, not yet closed).
//
// This file makes the missing executor machine-checkable instead of prose:
//
//   - declarationStaleChecks is the one registry of stale checks. Nothing else
//     in the guard suite repeats the list, so the ids of the checks live in one
//     place (AGENTS.md §2.1: declarations have a single source).
//   - G5-DECL-STALE is registered in rules() and reports SKIPPED unless --decl
//     ran, exactly like G7 does for --isolated: a "0" must never read as
//     "the stale checks passed".
//   - `go run ./scripts/arch --decl` (wired into check.ps1 / check.sh) executes
//     every registered check and fails on the first non-zero exit. That is the
//     runnable pipeline step; closing DEBT-DECL-01 still needs the push and the
//     first green Actions run (H-USER-02), not another workflow file.
const ruleDeclStale = "G5-DECL-STALE"

const (
	detailDeclStaleMissingPackage = "registered staleness check %q points at package %q, which no longer exists in this module: a declaration stale check may not disappear silently (DEBT-DECL-01)"
	detailDeclStaleMissingTest    = "registered staleness check %q points at test %q in %q, which is no longer declared: restore the byte-level stale check or retire the declaration list it guarded (DEBT-DECL-01)"
	detailDeclStaleFailed         = "staleness check %q failed under --decl: %v"
	detailDeclStaleNoChecks       = "the declaration staleness registry is empty: DEBT-DECL-01 would be silently green without a single check"
)

// declarationStaleCheck is one stale check that must actually run.
//
// A Go check names the package directory and the exact test function, so the
// static sweep can prove the check still exists. A command check names the
// working directory (relative to the backend module root, ".." allowed for the
// frontend) and its argv; its existence is proved at run time, because the
// frontend lives outside this module's fs.FS.
type declarationStaleCheck struct {
	Name string   // the declaration list this check protects
	Pkg  string   // Go package directory relative to the module root
	Test string   // exact Go test function name
	Dir  string   // working directory of a command check, relative to the module root
	Args []string // argv of a command check
}

// declarationStaleChecks is the single registry of declaration staleness
// checks: one entry per cross-end list that carries a byte-level stale check.
// The list is the machine-checkable half of DEBT-DECL-01; the frontend entries
// are the two checks named by the debt's exit condition.
var declarationStaleChecks = []declarationStaleCheck{
	{Name: "canvas node declarations", Pkg: "modules/canvas/node", Test: "TestDeclarationArtifactCurrent"},
	{Name: "drama limit table", Pkg: "modules/drama/api", Test: "TestDramaLimitsArtifactCurrent"},
	{Name: "audit capability DTO contracts", Pkg: "capability/audit/api", Test: "TestAuditContractsArtifactCurrent"},
	{Name: "feedback capability DTO contracts", Pkg: "capability/feedback/api", Test: "TestFeedbackContractsArtifactCurrent"},
	{Name: "mail capability DTO contracts", Pkg: "capability/mail/api", Test: "TestMailContractsArtifactCurrent"},
	{Name: "observability capability DTO contracts", Pkg: "capability/observability/api", Test: "TestObservabilityContractsArtifactCurrent"},
	{Name: "announcements capability DTO contracts", Pkg: "capability/announcements/api", Test: "TestAnnouncementsContractsArtifactCurrent"},
	{Name: "logicalmodel capability DTO contracts", Pkg: "capability/logicalmodel/api", Test: "TestLogicalmodelContractsArtifactCurrent"},
	{Name: "providercatalog capability DTO contracts", Pkg: "capability/providercatalog/api", Test: "TestProviderCatalogContractsArtifactCurrent"},
	{Name: "channeladmin capability DTO contracts", Pkg: "capability/channeladmin/api", Test: "TestChannelAdminContractsArtifactCurrent"},
	{Name: "payment capability DTO contracts", Pkg: "capability/payment/api", Test: "TestPaymentContractsArtifactCurrent"},
	{Name: "affiliate capability DTO contracts", Pkg: "capability/affiliate/api", Test: "TestAffiliateContractsArtifactCurrent"},
	{Name: "assets capability DTO contracts", Pkg: "capability/assets/api", Test: "TestAssetsContractsArtifactCurrent"},
	{Name: "billing capability DTO contracts", Pkg: "capability/billing/api", Test: "TestBillingContractsArtifactCurrent"},
	{Name: "identity capability DTO contracts", Pkg: "capability/identity/api", Test: "TestIdentityContractsArtifactCurrent"},
	{Name: "task capability DTO contracts", Pkg: "capability/task/api", Test: "TestTaskContractsArtifactCurrent"},
	{Name: "policysettings capability DTO contracts", Pkg: "capability/policysettings/api", Test: "TestPolicysettingsContractsArtifactCurrent"},
	{Name: "policysettings storage vocab", Pkg: "capability/policysettings/api", Test: "TestPolicysettingsVocabArtifactCurrent"},
	{Name: "storagequota capability DTO contracts", Pkg: "capability/storagequota/api", Test: "TestStorageQuotaContractsArtifactCurrent"},
	{Name: "protocol manifests", Pkg: "capability/protocol/manifests", Test: "TestGeneratedDocumentsMatchDiskDeclarations"},
	{Name: "payment channel manifests", Pkg: "capability/payment/manifests", Test: "TestGeneratedDocumentsMatchDiskDeclarations"},
	{Name: "provider contract mirror", Pkg: "capability/provider", Test: "TestProviderContractMirrorsProtocolAPI"},
	{Name: "agent tool schema", Pkg: "scripts/export-agent-tool-schema", Test: "TestCommittedToolSchemaIsCurrent"},
	{Name: "i18n registry", Dir: "../web", Args: []string{"node", "scripts/gen-i18n.mjs", "--check"}},
	{Name: "frontend guard self-tests", Dir: "../web", Args: []string{"bun", "test", "scripts/guard.test.ts"}},
}

// Label names the check's location in reports.
func (c declarationStaleCheck) Label() string {
	if c.Pkg != "" {
		return c.Pkg
	}
	return c.Dir + " " + strings.Join(c.Args, " ")
}

// Command returns the argv of one check plus its working directory relative to
// the module root.
func (c declarationStaleCheck) Command() ([]string, string) {
	if c.Pkg != "" {
		return []string{"go", "test", "-count=1", "-run", "^" + c.Test + "$", "./" + c.Pkg}, ""
	}
	return c.Args, c.Dir
}

// g5DeclStaleReport is the in-sweep half of G5-DECL-STALE. The real work spawns
// builds and tests, which a static sweep must never do, so this never produces
// a Finding and the status stays SKIPPED until --decl runs the checks (the G7
// precedent, rule.go:107).
func g5DeclStaleReport(_ *Project) []Finding { return nil }

// declarationCheckFindings proves the registry still describes this module: each
// Go check must name an existing package and an existing test function. A check
// that was deleted, renamed or moved is red here instead of quietly vanishing
// from the pipeline. Command checks live outside the module's fs.FS, so their
// directory is checked by the registry test in declaration_stale_test.go.
func declarationCheckFindings(p *Project) []Finding {
	var out []Finding
	if len(declarationStaleChecks) == 0 {
		return []Finding{{Rule: ruleDeclStale, Path: "scripts/arch/declaration_stale.go", Detail: detailDeclStaleNoChecks}}
	}
	for _, c := range declarationStaleChecks {
		if c.Pkg == "" {
			continue
		}
		pkg := p.Package(c.Pkg)
		if pkg == nil {
			out = append(out, Finding{Rule: ruleDeclStale, Path: c.Pkg,
				Detail: fmtStr(detailDeclStaleMissingPackage, c.Name, c.Pkg)})
			continue
		}
		if !declaresTestFunction(pkg, c.Test) {
			out = append(out, Finding{Rule: ruleDeclStale, Path: c.Pkg,
				Detail: fmtStr(detailDeclStaleMissingTest, c.Name, c.Test, c.Pkg)})
		}
	}
	return out
}

// declaresTestFunction reports whether the package declares the named test.
func declaresTestFunction(pkg *Package, name string) bool {
	for _, sf := range pkg.Tests {
		for _, d := range sf.AST.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if ok && fd.Recv == nil && fd.Name.Name == name {
				return true
			}
		}
	}
	return false
}

// runDeclarationStaleChecks is the executor DEBT-DECL-01 was missing: it runs
// every registered stale check once, streams its output, and reports each
// non-zero exit as a Finding. This is what a CI job has to call.
func runDeclarationStaleChecks(p *Project, moduleDir string, progress func(string)) []Finding {
	findings := declarationCheckFindings(p)
	for _, c := range declarationStaleChecks {
		// A Go check whose package or test is gone is already reported; running
		// it would only add a compile error on top of the real cause.
		if c.Pkg != "" && !declarationCheckResolves(p, c) {
			continue
		}
		args, dir := c.Command()
		progress("arch: G5-DECL-STALE running " + c.Name)
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = filepath.Join(moduleDir, dir)
		// The check's own output goes to stderr: the sweep's stdout carries the
		// finding list (and --json must stay parseable).
		cmd.Stdout = os.Stderr
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			findings = append(findings, Finding{Rule: ruleDeclStale, Path: c.Label(),
				Detail: fmt.Sprintf(detailDeclStaleFailed, c.Name, err)})
		}
	}
	return findings
}

// declarationCheckResolves reports whether a Go check's package and test exist.
// A nil project (unreadable module) resolves nothing.
func declarationCheckResolves(p *Project, c declarationStaleCheck) bool {
	if p == nil {
		return false
	}
	pkg := p.Package(c.Pkg)
	return pkg != nil && declaresTestFunction(pkg, c.Test)
}
