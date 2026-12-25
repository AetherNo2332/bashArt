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

func TestContractShapeAdvisory_ObservesUntaggedJSONTextBigIntAndDuplicateShape(t *testing.T) {
	notes := contractShapeNotes(fixture(t, contractShapeFixture()), "")
	joined := strings.Join(notes, "\n")
	for _, want := range []string{
		"capability/foo/api/contract.go",
		"exported DTO fields lack an explicit json tag",
		"Widget.Title",
		"raw JSON text field(s) Widget.TagsJSON",
		"big.Int field(s) Widget.Price",
		"duplicate api DTO shape",
		"capability/foo/api",
		"modules/bar/api",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected note containing %q, got:\n%s", want, joined)
		}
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
