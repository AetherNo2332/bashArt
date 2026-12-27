package main

import (
	"strings"
	"testing"
)

func contractShapeFixture() map[string]string {
	return map[string]string{
		"capability/foo/api/contract.go": `package api

import "math/big"

// Widget is a contract DTO with an untagged field, a raw JSON column and a big.Int money field.
type Widget struct {
	ID         string       ` + "`json:\"id\"`" + `
	Title      string
	TagsJSON   string       ` + "`json:\"tags_json\"`" + `
	Price      *big.Int     ` + "`json:\"price\"`" + `
	Owner      string       ` + "`json:\"owner\"`" + `
	Revision   int64        ` + "`json:\"revision\"`" + `
}
`,
		"modules/bar/api/contract.go": `package api

import "math/big"

// Widget mirrors the foo shape: the same exported field set declared twice.
type Widget struct {
	ID         string   ` + "`json:\"id\"`" + `
	Title      string   ` + "`json:\"title\"`" + `
	TagsJSON   string   ` + "`json:\"tags_json\"`" + `
	Price      *big.Int ` + "`json:\"price\"`" + `
	Owner      string   ` + "`json:\"owner\"`" + `
	Revision   int64    ` + "`json:\"revision\"`" + `
}
`,
	}
}

func TestContractShapeAdvisory_ObservesWireGapsJSONTextBigIntAndSameName(t *testing.T) {
	notes := contractShapeNotes(fixture(t, contractShapeFixture()), "")
	joined := strings.Join(notes, "\n")
	for _, want := range []string{
		"capability/foo/api/contract.go",
		"exported wire DTO fields lack an explicit json tag",
		"Widget.Title",
		"raw JSON text field(s) Widget.TagsJSON",
		"big.Int field(s) Widget.Price",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected note containing %q, got:\n%s", want, joined)
		}
	}
	// Identical wire shapes are the hard rule's job now (G5-DUP-SHAPE); the
	// advisory no longer emits the duplicate-shape note itself.
	if strings.Contains(joined, "duplicate api DTO shape") {
		t.Fatalf("advisory must leave duplicate wire shapes to the hard rule:\n%s", joined)
	}
	obs := captureObserve(t, func() { runContractShapeAdvisory(fixture(t, contractShapeFixture()), "") })
	if !strings.Contains(obs, "arch: observe: contract-shape-advisory:") {
		t.Fatalf("expected advisory observe output, got %q", obs)
	}
}

func TestContractShapeAdvisory_SilentForExplicitSnakeCaseTypedDTOs(t *testing.T) {
	files := map[string]string{
		"capability/foo/api/contract.go": `package api

// Widget is a contract DTO with explicit snake_case tags and typed values.
type Widget struct {
	ID       string ` + "`json:\"id\"`" + `
	Title    string ` + "`json:\"title\"`" + `
	Tags     []string ` + "`json:\"tags\"`" + `
	Amount   int64  ` + "`json:\"amount\"`" + `
	Owner    string ` + "`json:\"owner\"`" + `
	Revision int64  ` + "`json:\"revision\"`" + `
}
`,
	}
	if notes := contractShapeNotes(fixture(t, files), ""); len(notes) != 0 {
		t.Fatalf("expected no notes for typed snake_case DTOs, got %v", notes)
	}
}

func TestContractShapeAdvisory_IgnoresAliasesAndContractTests(t *testing.T) {
	files := map[string]string{
		"capability/foo/api/alias.go": `package api

import "example.test/backend/foundation/identity"

type Principal = identity.Principal
`,
		"capability/foo/api/contracttest/contract.go": `package contracttest

type Fixture struct {
	ID string
}
`,
	}
	if notes := contractShapeNotes(fixture(t, files), ""); len(notes) != 0 {
		t.Fatalf("aliases and contracttest fixtures must stay out of the scan, got %v", notes)
	}
}

// TestG5DupShape_RedsOnDuplicatedWireDTOAndGoesGreenWhenAliased is the
// write-wrong-red / delete-goes-green fixture required by the hard-rule meta
// test (TestHardRules_EveryHardRuleHasFixture).
func TestG5DupShape_RedsOnDuplicatedWireDTOAndGoesGreenWhenAliased(t *testing.T) {
	got := runRule(t, ruleDuplicateWireShape, contractShapeFixture())
	if len(got) != 2 {
		t.Fatalf("expected one finding per participating declaration (2), got %d: %v", len(got), got)
	}
	wantFinding(t, got, "duplicate wire DTO shape")
	wantFinding(t, got, "capability/foo/api.Widget")
	wantFinding(t, got, "modules/bar/api.Widget")
	for _, f := range got {
		if f.Rule != ruleDuplicateWireShape {
			t.Fatalf("unexpected rule id %q in %v", f.Rule, f)
		}
	}

	// Replace the second declaration with an alias to the owner's type: green.
	files := contractShapeFixture()
	files["modules/bar/api/contract.go"] = `package api

import fooapi "example.test/backend/capability/foo/api"

type Widget = fooapi.Widget
`
	wantClean(t, runRule(t, ruleDuplicateWireShape, files))
}

func TestG5DupShape_ScopeExcludesSeamAliasDepsAndContracttest(t *testing.T) {
	const fiveTagged = `package api

type Port struct {
	A string ` + "`json:\"a\"`" + `
	B string ` + "`json:\"b\"`" + `
	C string ` + "`json:\"c\"`" + `
	D string ` + "`json:\"d\"`" + `
	E string ` + "`json:\"e\"`" + `
}
`
	const fiveUntagged = `package api

// seam: billing / ledger entry request
type Entry struct {
	OrderID string
	UserID  string
	Amount  int64
	Memo    string
	Key     string
}
`
	// Zero json tags (seam candidates) are advisory only, never hard findings.
	seam := map[string]string{
		"capability/foo/api/contract.go": fiveUntagged,
		"capability/bar/api/contract.go": fiveUntagged,
	}
	wantClean(t, runRule(t, ruleDuplicateWireShape, seam))

	// deps.go is out of scope even when two api packages declare the same shape.
	deps := map[string]string{
		"capability/foo/api/deps.go": fiveTagged,
		"capability/bar/api/deps.go": fiveTagged,
	}
	wantClean(t, runRule(t, ruleDuplicateWireShape, deps))

	// contracttest fixtures are out of scope.
	ct := map[string]string{
		"capability/foo/api/contracttest/contract.go": fiveTagged,
		"capability/bar/api/contracttest/contract.go": fiveTagged,
	}
	wantClean(t, runRule(t, ruleDuplicateWireShape, ct))

	// Same package twice (different type names) is not a cross-package mirror.
	samePkg := map[string]string{
		"capability/foo/api/contract.go": fiveTagged + `
type PortMirror struct {
	A string ` + "`json:\"a\"`" + `
	B string ` + "`json:\"b\"`" + `
	C string ` + "`json:\"c\"`" + `
	D string ` + "`json:\"d\"`" + `
	E string ` + "`json:\"e\"`" + `
}
`,
	}
	wantClean(t, runRule(t, ruleDuplicateWireShape, samePkg))
}