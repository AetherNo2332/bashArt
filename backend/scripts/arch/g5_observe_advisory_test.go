package main

import (
	"strings"
	"testing"
)

// Fixtures for the subpackage / file-level OBSERVE channel. The observe
// rules measure the migration surface of the properties that are not yet
// hard judgements, so every one of them needs a fixture that proves the
// note is produced — and a fixture that proves the note stays silent when
// the shape is clean.

func observeFixture() map[string]string {
	return map[string]string{
		// Domain root: a branching module.go method (O2) and a file beyond
		// api/ + facade.go + module.go (O4).
		"capability/audit/module.go": `package audit

type Deps struct{}
type M struct{}

func New(deps Deps) (*M, error) { return &M{}, nil }

func (m *M) Record(kind string) error {
	if kind == "" {
		return ErrInvalid
	}
	return nil
}
`,
		"capability/audit/extra.go": "package audit\n\ntype Helper struct{}\n",

		// Subpackage root: a branching facade (O1), two exported types that
		// do not reference each other (O3), a second declaration site (O5)
		// and a same-domain edge the shared DAG does not declare (O6).
		"capability/audit/journal/journal.go": `package journal

import "example.test/backend/capability/audit/keys"

type Deps struct{}
type T struct{ k keys.Key }
type Alpha struct{}
type Beta struct{}

func New(deps Deps) (*T, error) {
	if deps.Now == nil {
		return nil, ErrMissing
	}
	return &T{}, nil
}
`,
		"capability/audit/keys/keys.go":            "package keys\n\ntype Key struct{}\n",
		"capability/audit/journal/declarations.go": "package journal\n\ntype extra struct{}\n",

		// A second adjacency table inside a package (O6).
		"capability/audit/internal/archguard/archguard_test.go": "package archguard\n\nvar importWhitelist = map[string]map[string]bool{\n\t\"api\": {},\n}\n",
	}
}

func TestSubpackageObserve_ReportsEveryMigrationSignal(t *testing.T) {
	notes := subpackageObserveNotes(fixture(t, observeFixture()), "")
	joined := strings.Join(notes, "\n")
	for _, want := range []string{
		"G5-OBS-SUB-FACADE: capability/audit/journal/journal.go",
		"G5-OBS-MODULE-PURITY: capability/audit/module.go",
		"G5-OBS-MULTI-AXIS: capability/audit/journal/journal.go",
		"G5-OBS-DOMAIN-FILES: capability/audit/extra.go",
		"G5-OBS-SECOND-FACADE: capability/audit/journal/declarations.go",
		"G5-OBS-DAG-SOURCE: capability/audit/journal/journal.go",
		"G5-OBS-DAG-SOURCE: capability/audit/internal/archguard/archguard_test.go",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("expected observe note %q, got:\n%s", want, joined)
		}
	}
}

func TestSubpackageObserve_EveryNoteCarriesItsMigrationSignal(t *testing.T) {
	notes := subpackageObserveNotes(fixture(t, observeFixture()), "")
	joined := strings.Join(notes, "\n")
	// The facade note names the invariant axis and the internal/ seam that
	// has to receive the rule.
	if !strings.Contains(joined, "invariant axis") || !strings.Contains(joined, "internal/") {
		t.Errorf("the facade note must name the invariant axis and the internal/ seam, got:\n%s", joined)
	}
	// The DAG note names the shared registry and the second table.
	if !strings.Contains(joined, "scripts/arch/dag.txt") {
		t.Errorf("the DAG note must name the shared registry, got:\n%s", joined)
	}
	if !strings.Contains(joined, "second same-domain adjacency table") {
		t.Errorf("the DAG note must report the second adjacency table, got:\n%s", joined)
	}
	// The multi-axis note states its criterion (reference connectivity) and
	// stays a candidate.
	if !strings.Contains(joined, "candidate") || !strings.Contains(joined, "reference connectivity") {
		t.Errorf("the multi-axis note must stay a candidate with its criterion, got:\n%s", joined)
	}
}

func TestSubpackageObserve_StaysSilentOnACleanShape(t *testing.T) {
	files := map[string]string{
		"capability/audit/facade.go":  "package audit\n\ntype Deps = api.Deps\n",
		"capability/audit/module.go":  "package audit\n\ntype M struct{}\n\nfunc New(deps Deps) (*M, error) { return &M{}, nil }\n",
		"capability/audit/api/api.go": "package api\n\ntype Deps struct{}\n",
		"capability/audit/journal/journal.go": `package journal

type Deps struct{}
type T struct{ Deps }

func New(deps Deps) (*T, error) { return &T{}, nil }
`,
	}
	notes := subpackageObserveNotes(fixture(t, files), "")
	if len(notes) != 0 {
		t.Fatalf("expected no observe notes for a clean shape, got %v", notes)
	}
}

func TestSubpackageObserve_NeverProducesFindings(t *testing.T) {
	p := fixture(t, observeFixture())
	var findings []Finding
	for _, r := range rules() {
		findings = append(findings, r.Run(p)...)
	}
	for _, f := range findings {
		if strings.HasPrefix(f.Rule, "G5-OBS") {
			t.Fatalf("observe rules must never produce findings: %v", f)
		}
	}
	obs := captureObserve(t, func() { runSubpackageObserveAdvisory(p, "") })
	if !strings.Contains(obs, "arch: observe: G5-OBS-") {
		t.Fatalf("expected arch: observe output, got %q", obs)
	}
}

func TestSubpackageObserve_ScopeFiltersTheNotes(t *testing.T) {
	p := fixture(t, observeFixture())
	if len(subpackageObserveNotes(p, "capability/audit")) == 0 {
		t.Fatal("expected notes for the scoped domain")
	}
	for _, note := range subpackageObserveNotes(p, "capability/other") {
		t.Fatalf("expected no note outside the scope, got %q", note)
	}
}
