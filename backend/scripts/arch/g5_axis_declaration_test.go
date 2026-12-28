package main

import (
	"strings"
	"testing"
)

// Fixtures for the axis declaration observe channel (2026-12-23).
//
// The axis ownership of a carrying unit is registered by the file head of the
// unit itself:
//
//	// axis: <axis id> | root: <anchor symbol>
//
// Every case below is proved BOTH ways: the broken fixture must produce the
// note, and the corrected fixture must produce nothing. The fixtures are
// static-analysis inputs only — the guard parses them, it never compiles
// them, so a fixture may repeat a symbol name on purpose.

// TestAxisDeclaration_Undeclared proves the missing registration signal: a
// capability invariant subpackage and a modules production file that carry no
// declaration line are reported, and the api/ contract face is NOT (splitting
// the contract face by axis is still an open debt carried by the split list).
func TestAxisDeclaration_Undeclared(t *testing.T) {
	files := map[string]string{
		"capability/audit/journal/journal.go": `package journal

type Entry struct{}
`,
		"modules/canvas/node/node.go": `package node

type Node struct{}
`,
		"capability/audit/api/contract.go": `package api

type Surface string
`,
	}
	notes := axisDeclarationObserveNotes(fixture(t, files), "")
	got := notesOfRule(notes, obsAxisUndeclared)
	if len(got) != 2 {
		t.Fatalf("expected one note per undeclared unit, got %v", got)
	}
	paths := []string{}
	for _, note := range got {
		paths = append(paths, notePath(note))
	}
	for _, want := range []string{"capability/audit/journal/journal.go", "modules/canvas/node/node.go"} {
		found := false
		for _, p := range paths {
			if p == want {
				found = true
			}
		}
		if !found {
			t.Errorf("the unit %s must be reported as undeclared, got %v", want, paths)
		}
	}
	for _, note := range got {
		if strings.Contains(note, "capability/audit/api/contract.go") {
			t.Errorf("the api/ contract face must not be asked for a declaration, got:\n%s", note)
		}
	}

	// Declare both units: the registration gap is closed and the note goes.
	files["capability/audit/journal/journal.go"] = `// axis: audit.journal | root: Entry

package journal

type Entry struct{}
`
	files["modules/canvas/node/node.go"] = `// axis: canvas.node | root: Node

package node

type Node struct{}
`
	notes = axisDeclarationObserveNotes(fixture(t, files), "")
	for _, note := range notesOfRule(notes, obsAxisUndeclared) {
		t.Errorf("a declared unit is not an undeclared unit, got:\n%s", note)
	}
}

// TestAxisDeclaration_Spread proves the "one axis, one carrier" signal: two
// different units that declare the same axis id are reported, and giving one
// of them its own axis id closes the signal.
func TestAxisDeclaration_Spread(t *testing.T) {
	files := map[string]string{
		"capability/audit/journal/journal.go": `// axis: audit.shared | root: Entry

package journal

type Entry struct{}
`,
		"modules/canvas/node/node.go": `// axis: audit.shared | root: Node

package node

type Node struct{}
`,
	}
	notes := axisDeclarationObserveNotes(fixture(t, files), "")
	got := notesOfRule(notes, obsAxisSpread)
	if len(got) != 1 {
		t.Fatalf("expected the shared axis id to be reported once, got %v", got)
	}
	if !strings.Contains(got[0], "audit.shared") {
		t.Errorf("the note must name the axis id, got:\n%s", got[0])
	}
	if !strings.Contains(got[0], "capability/audit/journal") {
		t.Errorf("the note must name the units that share the axis, got:\n%s", got[0])
	}

	// Give the second unit its own axis id.
	files["modules/canvas/node/node.go"] = `// axis: canvas.node | root: Node

package node

type Node struct{}
`
	notes = axisDeclarationObserveNotes(fixture(t, files), "")
	for _, note := range notesOfRule(notes, obsAxisSpread) {
		t.Errorf("two distinct axis ids are not a spread axis, got:\n%s", note)
	}
}

// TestAxisDeclaration_RootMissing proves the "the declaration must match the
// reality" signal: an anchor symbol that does not exist in the unit is
// reported, and pointing the anchor at a real symbol closes the signal.
func TestAxisDeclaration_RootMissing(t *testing.T) {
	files := map[string]string{
		"capability/audit/journal/journal.go": `// axis: audit.journal | root: Missing

package journal

type Entry struct{}
`,
	}
	notes := axisDeclarationObserveNotes(fixture(t, files), "")
	got := notesOfRule(notes, obsAxisRootMissing)
	if len(got) != 1 {
		t.Fatalf("expected the missing anchor to be reported once, got %v", got)
	}
	if !strings.Contains(got[0], "Missing") {
		t.Errorf("the note must name the missing anchor symbol, got:\n%s", got[0])
	}

	// Point the anchor at a symbol that really exists.
	files["capability/audit/journal/journal.go"] = `// axis: audit.journal | root: Entry

package journal

type Entry struct{}
`
	notes = axisDeclarationObserveNotes(fixture(t, files), "")
	for _, note := range notesOfRule(notes, obsAxisRootMissing) {
		t.Errorf("a real anchor symbol is not a missing anchor, got:\n%s", note)
	}
}

// TestAxisDeclaration_RootDup proves the "one anchor, one owning axis"
// signal: two different axes that anchor on the same symbol are reported,
// and giving one of them its own anchor closes the signal.
func TestAxisDeclaration_RootDup(t *testing.T) {
	files := map[string]string{
		"modules/canvas/node/first.go": `// axis: canvas.node.first | root: Shared

package node

type Shared struct{}
`,
		"modules/canvas/node/second.go": `// axis: canvas.node.second | root: Shared

package node

type Shared struct{}
`,
	}
	notes := axisDeclarationObserveNotes(fixture(t, files), "")
	got := notesOfRule(notes, obsAxisRootDup)
	if len(got) != 1 {
		t.Fatalf("expected the shared anchor to be reported once, got %v", got)
	}
	if !strings.Contains(got[0], "Shared") {
		t.Errorf("the note must name the shared anchor symbol, got:\n%s", got[0])
	}
	if !strings.Contains(got[0], "canvas.node.first") || !strings.Contains(got[0], "canvas.node.second") {
		t.Errorf("the note must name the two axes that share the anchor, got:\n%s", got[0])
	}

	// Give the second axis its own anchor.
	files["modules/canvas/node/second.go"] = `// axis: canvas.node.second | root: Other

package node

type Other struct{}
`
	notes = axisDeclarationObserveNotes(fixture(t, files), "")
	for _, note := range notesOfRule(notes, obsAxisRootDup) {
		t.Errorf("two distinct anchors are not a shared anchor, got:\n%s", note)
	}
}

// TestAxisDeclaration_CrossPackageAnchorIsNoConflict proves that the anchor
// is judged inside one package: two packages that both declare a type with
// the same name declare two different symbols, so the same anchor name in
// two packages is NOT a duplicated anchor and produces no note at all.
func TestAxisDeclaration_CrossPackageAnchorIsNoConflict(t *testing.T) {
	files := map[string]string{
		"capability/audit/journal/journal.go": `// axis: audit.journal | root: Shared

package journal

type Shared struct{}
`,
		"capability/billing/ledger/ledger.go": `// axis: billing.ledger | root: Shared

package ledger

type Shared struct{}
`,
	}
	notes := axisDeclarationObserveNotes(fixture(t, files), "")
	if len(notes) != 0 {
		t.Fatalf("the same anchor name in two packages is not a conflict, got %v", notes)
	}
}

// TestAxisDeclaration_AxisNoneIsADeclaration proves that "// axis: none" is a
// real declaration ("this unit carries no business axis"): the unit is not
// reported as undeclared, and the bare form takes part in neither the spread
// nor the duplicated anchor.
func TestAxisDeclaration_AxisNoneIsADeclaration(t *testing.T) {
	files := map[string]string{
		"capability/audit/journal/journal.go": `// axis: none

package journal

type Entry struct{}
`,
		"modules/canvas/node/node.go": `// axis: none

package node

type Node struct{}
`,
	}
	notes := axisDeclarationObserveNotes(fixture(t, files), "")
	if len(notes) != 0 {
		t.Fatalf("a unit that declares \"axis: none\" carries no business axis and produces no note, got %v", notes)
	}
}

// TestAxisDeclaration_MultiDecl proves the "one file, one declaration" signal:
// a file that carries two declaration lines is reported, and dropping the
// second line closes the signal.
func TestAxisDeclaration_MultiDecl(t *testing.T) {
	files := map[string]string{
		"capability/audit/journal/journal.go": `// axis: audit.journal | root: Entry
// axis: audit.other | root: Entry

package journal

type Entry struct{}
`,
	}
	notes := axisDeclarationObserveNotes(fixture(t, files), "")
	got := notesOfRule(notes, obsAxisMultiDecl)
	if len(got) != 1 {
		t.Fatalf("expected the double declaration to be reported once, got %v", got)
	}
	if !strings.Contains(got[0], "2 axes") {
		t.Errorf("the note must say how many declarations the file carries, got:\n%s", got[0])
	}

	// Keep one declaration only.
	files["capability/audit/journal/journal.go"] = `// axis: audit.journal | root: Entry

package journal

type Entry struct{}
`
	notes = axisDeclarationObserveNotes(fixture(t, files), "")
	for _, note := range notesOfRule(notes, obsAxisMultiDecl) {
		t.Errorf("one declaration per file is not a double declaration, got:\n%s", note)
	}
}

// TestAxisDeclaration_NeverFails proves the channel stays an observe channel:
// the broken fixture produces notes, never a Finding, and the exit code of
// the guard does not change.
func TestAxisDeclaration_NeverFails(t *testing.T) {
	files := map[string]string{
		"capability/audit/journal/journal.go": `package journal

type Entry struct{}
`,
		"capability/audit/journal/second.go": `// axis: audit.journal | root: Entry

package journal

type Entry struct{}
`,
	}
	p := fixture(t, files)
	// The axis declaration ids are NOT registered as hard rules: the
	// observe channel never produces a Finding and never changes the exit
	// code.
	for _, r := range rules() {
		for _, id := range []string{obsAxisUndeclared, obsAxisSpread, obsAxisRootMissing, obsAxisRootDup, obsAxisMultiDecl, obsAxisAPIUndeclared} {
			if r.ID == id {
				t.Errorf("the axis declaration channel must stay an observe channel, but %q is a registered hard rule", id)
			}
		}
	}
	notes := axisDeclarationObserveNotes(p, "")
	if len(notes) == 0 {
		t.Fatal("the observe channel must report the migration surface")
	}
	for _, note := range notes {
		if !strings.Contains(note, "候选") {
			t.Errorf("every note must be marked as a candidate, got:\n%s", note)
		}
		if strings.Contains(note, "违规") {
			t.Errorf("an observe note must never call the unit a violation, got:\n%s", note)
		}
	}
}

// TestAxisDeclaration_APIUndeclared proves the NEW api/ contract signal
// (ruling of 2026-12-23): a new api file (not listed in the stock freeze
// ledger) that carries no declaration line is reported as
// G5-OBS-AXIS-API-UNDECLARED, a stock file listed in the ledger is not
// reported, and declaring the axis (or "// axis: none") closes the signal.
func TestAxisDeclaration_APIUndeclared(t *testing.T) {
	files := map[string]string{
		"scripts/arch/guard-ledger.txt": "# === LEDGER: api-axis-legacy ===\n# stock freeze\ncapability/audit/api/contract.go\n",
		"capability/audit/api/contract.go": `package api

type Recorder interface{ Append() error }
`,
		"capability/audit/api/order.go": `package api

type Order struct{}
`,
	}
	notes := axisDeclarationObserveNotes(fixture(t, files), "")
	got := notesOfRule(notes, obsAxisAPIUndeclared)
	if len(got) != 1 {
		t.Fatalf("expected the new undeclared api file to be reported once, got %v", got)
	}
	if notePath(got[0]) != "capability/audit/api/order.go" {
		t.Errorf("the note must name the new api file, got:\n%s", got[0])
	}
	if !strings.Contains(got[0], "audit.api.order") {
		t.Errorf("the note must suggest the axis id, got:\n%s", got[0])
	}
	for _, note := range got {
		if strings.Contains(note, "api/contract.go") {
			t.Errorf("a stock api file listed in the freeze ledger must not be reported, got:\n%s", note)
		}
	}

	// Declare the axis: the note goes.
	files["capability/audit/api/order.go"] = "// axis: audit.api.order | root: Order\n\npackage api\n\ntype Order struct{}\n"
	notes = axisDeclarationObserveNotes(fixture(t, files), "")
	for _, note := range notesOfRule(notes, obsAxisAPIUndeclared) {
		t.Errorf("a declared new api file is not an undeclared one, got:\n%s", note)
	}

	// "// axis: none" is a real declaration and closes the signal as well.
	files["capability/audit/api/deps.go"] = "// axis: none\n\npackage api\n\ntype Ports struct{}\n"
	notes = axisDeclarationObserveNotes(fixture(t, files), "")
	for _, note := range notesOfRule(notes, obsAxisAPIUndeclared) {
		t.Errorf("an api file that declares axis none is declared, got:\n%s", note)
	}
}
