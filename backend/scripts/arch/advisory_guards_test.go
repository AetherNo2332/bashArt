package main

import (
	"strings"
	"testing"
)

// Each advisory ships a positive fixture (a wrong point that must be
// observed) and a negative/exempt fixture (must stay silent). All three are
// pure note builders plus observe wrappers, so tests never depend on exit code.

func idemHashFixture() map[string]string {
	return map[string]string{
		"capability/assets/idhash.go": `package assets

import (
	"crypto/sha256"
	"encoding/hex"
)

func idemKey(scope, op string) string {
	sum := sha256.Sum256([]byte(scope + "|" + op))
	return hex.EncodeToString(sum[:])
}
`,
	}
}

func objectKeyFixture() map[string]string {
	return map[string]string{
		"capability/assets/objkeys.go": `package assets

import "fmt"

func objectKey(owner, name string) string {
	return owner + "/assets/object-key/" + name
}

func signedURL(assetID string) string {
	return fmt.Sprintf("/objects/%s?X-Amz-Signature=abc", assetID)
}
`,
	}
}

func pathTraversalFixture() map[string]string {
	return map[string]string{
		"cmd/server/infra/local.go": `package infra

import "strings"

func checkKey(key string) bool {
	return strings.Contains(key, "..")
}
`,
	}
}

func TestIdemHashAdvisory_ObservesBareHashInKeyContext(t *testing.T) {
	files := idemHashFixture()
	notes := idemHashNotes(fixture(t, files), "")
	if len(notes) != 1 {
		t.Fatalf("expected 1 note, got %d: %v", len(notes), notes)
	}
	if !strings.Contains(notes[0], "capability/assets/idhash.go") ||
		!strings.Contains(notes[0], "sha256.Sum256") ||
		!strings.Contains(notes[0], "foundation/id.HashHex") {
		t.Fatalf("unexpected note: %s", notes[0])
	}
	obs := captureObserve(t, func() { runIdemHashAdvisory(fixture(t, files), "") })
	if !strings.Contains(obs, "arch: observe: idem-hash-advisory:") {
		t.Fatalf("expected advisory observe output, got %q", obs)
	}
}

func TestIdemHashAdvisory_SilentForOwnerAndNonKeyContext(t *testing.T) {
	files := map[string]string{
		"capability/assets/digest.go": `package assets

import "crypto/sha256"

func digest(data []byte) [32]byte {
	return sha256.Sum256(data)
}
`,
		"foundation/id/id.go": `package id

import (
	"crypto/sha256"
	"fmt"
)

func HashHex(parts ...string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(parts[0])))
}
`,
	}
	if notes := idemHashNotes(fixture(t, files), ""); len(notes) != 0 {
		t.Fatalf("expected no notes (no key context / owner exempt), got %v", notes)
	}
}

func TestObjectKeyAdvisory_ObservesHandAssembledKeyAndSignedURL(t *testing.T) {
	files := objectKeyFixture()
	notes := objectKeyNotes(fixture(t, files), "")
	if len(notes) != 1 {
		t.Fatalf("expected 1 note, got %d: %v", len(notes), notes)
	}
	if !strings.Contains(notes[0], "capability/assets/objkeys.go") ||
		!strings.Contains(notes[0], "hand-assembled object key") ||
		!strings.Contains(notes[0], "hand-built signed URL") ||
		!strings.Contains(notes[0], "capability/assets surface") {
		t.Fatalf("unexpected note: %s", notes[0])
	}
	obs := captureObserve(t, func() { runObjectKeyAdvisory(fixture(t, files), "") })
	if !strings.Contains(obs, "arch: observe: object-key-advisory:") {
		t.Fatalf("expected advisory observe output, got %q", obs)
	}
}

func TestObjectKeyAdvisory_SilentOutsideCapabilityModules(t *testing.T) {
	// assembly (content-addressable derivation) is out of scope by design.
	files := map[string]string{
		"assembly/keys.go": `package assembly

func objectKey() string { return "objects/key" }
`,
	}
	if notes := objectKeyNotes(fixture(t, files), ""); len(notes) != 0 {
		t.Fatalf("expected no notes for assembly, got %v", notes)
	}
}

func TestPathTraversalAdvisory_ObservesHandWrittenCheck(t *testing.T) {
	files := pathTraversalFixture()
	notes := pathTraversalNotes(fixture(t, files), "")
	if len(notes) != 1 {
		t.Fatalf("expected 1 note, got %d: %v", len(notes), notes)
	}
	if !strings.Contains(notes[0], "cmd/server/infra/local.go") ||
		!strings.Contains(notes[0], "validateObjectKey") ||
		!strings.Contains(notes[0], "hand-written path-traversal check") {
		t.Fatalf("unexpected note: %s", notes[0])
	}
	obs := captureObserve(t, func() { runPathTraversalAdvisory(fixture(t, files), "") })
	if !strings.Contains(obs, "arch: observe: path-traversal-advisory:") {
		t.Fatalf("expected advisory observe output, got %q", obs)
	}
}

func TestPathTraversalAdvisory_SilentForSingleHelperAndOutOfScope(t *testing.T) {
	files := map[string]string{
		"cmd/server/infra/objectkey.go": `package infra

import "strings"

func validateObjectKey(key string) error {
	if strings.Contains(key, "..") {
		return nil
	}
	return nil
}
`,
		"cmd/server/other.go": `package server

import "strings"

func check(key string) bool { return strings.Contains(key, "..") }
`,
	}
	if notes := pathTraversalNotes(fixture(t, files), ""); len(notes) != 0 {
		t.Fatalf("expected no notes (single helper exempt / cmd outside infra), got %v", notes)
	}
}

func TestContractShapeAdvisory_WireAndSeamClassification(t *testing.T) {
	files := map[string]string{
		// Wire DTO with one untagged field: wire gap note.
		"capability/foo/api/wire.go": `package api

type Wire struct {
	ID     string ` + "`json:\"id\"`" + `
	Title  string
	Owner  string ` + "`json:\"owner\"`" + `
	Note   string ` + "`json:\"note\"`" + `
	Amount int64  ` + "`json:\"amount\"`" + `
}
`,
		// Zero tags WITH the X13 seam marker: silent.
		"capability/foo/api/seam.go": `package api

// SeamEntry is the ledger entry seam.
// seam: billing / ledger entry request
type SeamEntry struct {
	OrderID string
	UserID  string
	Amount  int64
	Memo    string
	Key     string
}
`,
		// Zero tags WITHOUT the marker: unannotated seam candidate (observe).
		"capability/foo/api/candidate.go": `package api

type Candidate struct {
	OrderID string
	UserID  string
	Amount  int64
	Memo    string
	Key     string
}
`,
	}
	notes := contractShapeNotes(fixture(t, files), "")
	joined := strings.Join(notes, "\n")
	for _, want := range []string{
		"capability/foo/api/wire.go",
		"exported wire DTO fields lack an explicit json tag",
		"Wire.Title",
		"capability/foo/api/candidate.go",
		"未标注 seam 候选 (unannotated seam candidate) 1 struct(s): Candidate",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected note containing %q, got:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "SeamEntry") {
		t.Fatalf("seam marker must silence the seam candidate note, got:\n%s", joined)
	}
	obs := captureObserve(t, func() { runContractShapeAdvisory(fixture(t, files), "") })
	if !strings.Contains(obs, "arch: observe: contract-shape-advisory:") {
		t.Fatalf("expected advisory observe output, got %q", obs)
	}
	// Classification noise never becomes a hard finding.
	wantClean(t, runRule(t, ruleDuplicateWireShape, files))
}

func TestContractShapeAdvisory_SameNameDifferentShapeObserveOnly(t *testing.T) {
	files := map[string]string{
		"capability/foo/api/contract.go": `package api

type Order struct {
	ID     string ` + "`json:\"id\"`" + `
	Status string ` + "`json:\"status\"`" + `
	Amount int64  ` + "`json:\"amount\"`" + `
}
`,
		"capability/bar/api/contract.go": `package api

type Order struct {
	OrderID   string ` + "`json:\"order_id\"`" + `
	UserID    string ` + "`json:\"user_id\"`" + `
	ProductID string ` + "`json:\"product_id\"`" + `
	Quantity  int64  ` + "`json:\"quantity\"`" + `
	Total     int64  ` + "`json:\"total\"`" + `
	Currency  string ` + "`json:\"currency\"`" + `
}
`,
	}
	notes := contractShapeNotes(fixture(t, files), "")
	joined := strings.Join(notes, "\n")
	for _, want := range []string{
		`same-name api type "Order" declared with different shapes`,
		"capability/bar/api.Order",
		"capability/foo/api.Order",
		"X13 triage pending",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected observe note containing %q, got:\n%s", want, joined)
		}
	}
	// Observe only this round: same-name different-shape is never a hard finding.
	wantClean(t, runRule(t, ruleDuplicateWireShape, files))
}

func TestAdvisories_NeverProduceFindings(t *testing.T) {
	// A fixture that hits all three advisories must still produce zero hard
	// findings and zero exit-code changes: advisory lines are observe-only.
	files := map[string]string{}
	for k, v := range idemHashFixture() {
		files[k] = v
	}
	for k, v := range objectKeyFixture() {
		files[k] = v
	}
	for k, v := range pathTraversalFixture() {
		files[k] = v
	}
	p := fixture(t, files)
	obs := captureObserve(t, func() {
		runIdemHashAdvisory(p, "")
		runObjectKeyAdvisory(p, "")
		runPathTraversalAdvisory(p, "")
	})
	for _, id := range []string{"idem-hash-advisory", "object-key-advisory", "path-traversal-advisory"} {
		if !strings.Contains(obs, "arch: observe: "+id+":") {
			t.Fatalf("expected observe line for %s, got %q", id, obs)
		}
	}
	var findings []Finding
	for _, r := range rules() {
		findings = append(findings, r.Run(p)...)
	}
	if len(findings) != 0 {
		t.Fatalf("advisories must not create findings, got %d: %v", len(findings), findings)
	}
}
