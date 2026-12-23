package main

import (
	"strings"
	"testing"
)

// Fixtures for the unified axis criterion of the observe channel (2026-12-22).
//
// ONE criterion decides every axis rule: a capability vocabulary is the
// SHARED VOCABULARY DOMAIN a file declares. The parallel items of one word
// list (Domain / Kind / Control / OptionsSource / RefKind) are ONE
// vocabulary, never several, and the reference graph inside the file says
// nothing about the axis. A file that owns both a word list and record
// shapes owns TWO vocabularies and carries two axes.
//
// The four axis rules share that criterion and partition the production files
// of a capability/modules package by role, so one file is never reported
// twice for the same property.

// TestSubpackageObserve_FileCarryingTwoVocabularies proves the file-level
// rule judges the shared vocabulary domain: a file that spells out a word
// list AND declares record shapes owns two vocabularies and is reported; a
// file that owns one of them is not.
func TestSubpackageObserve_FileCarryingTwoVocabularies(t *testing.T) {
	files := map[string]string{
		"capability/audit/api/contract.go": `package api

type Surface string

const (
	SurfaceUser Surface = "user"
)

type Entry struct {
	Surface Surface
}
`,
	}
	notes := subpackageObserveNotes(fixture(t, files), "")
	got := notesOfRule(notes, obsMultiAxis)
	if len(got) != 1 {
		t.Fatalf("expected the file to be reported for carrying two axes, got %v", got)
	}
	if !strings.Contains(got[0], "carries 2 capability axes") {
		t.Errorf("the note must say how many axes the file carries, got:\n%s", got[0])
	}
	if !strings.Contains(got[0], "shared vocabulary domain") {
		t.Errorf("the note must state the criterion, got:\n%s", got[0])
	}

	// Delete the second vocabulary: the file goes green again.
	files["capability/audit/api/contract.go"] = `package api

type Surface string

const (
	SurfaceUser Surface = "user"
)
`
	notes = subpackageObserveNotes(fixture(t, files), "")
	for _, note := range notesOfRule(notes, obsMultiAxis) {
		t.Errorf("one vocabulary is not a multi-axis file, got:\n%s", note)
	}
}

// TestSubpackageObserve_ParallelWordListIsOneAxisForTheFileRule proves the
// file-level rule reads the parallel items of one word list as ONE
// vocabulary: the canvas vocabulary shape (Domain / Kind / Control /
// OptionsSource / RefKind) is one axis, never five.
func TestSubpackageObserve_ParallelWordListIsOneAxisForTheFileRule(t *testing.T) {
	files := map[string]string{
		"capability/audit/api/vocabulary.go": `package api

type Domain string

const (
	DomainStructural Domain = "structural"
)

type Kind string

const (
	KindString Kind = "string"
)

type Control string

const (
	ControlText Control = "text"
)

type OptionsSource string

const (
	OptionsSourceStatic OptionsSource = "static"
)

type RefKind string

const (
	RefKindNode RefKind = "node"
)
`,
	}
	notes := subpackageObserveNotes(fixture(t, files), "")
	for _, note := range notesOfRule(notes, obsMultiAxis) {
		t.Errorf("the parallel items of one word list are one axis, got:\n%s", note)
	}
}

// TestSubpackageObserve_OneFileIsReportedByOneAxisRule proves the four axis
// rules partition the production files by role: a file is never reported
// twice for the same property.
func TestSubpackageObserve_OneFileIsReportedByOneAxisRule(t *testing.T) {
	notes := subpackageObserveNotes(fixture(t, observeFixture()), "")
	reported := map[string][]string{}
	for _, rule := range []string{obsSubFacade, obsModulePurity, obsSecondFacade, obsMultiAxis} {
		for _, note := range notesOfRule(notes, rule) {
			p := notePath(note)
			reported[p] = append(reported[p], rule)
		}
	}
	for p, rules := range reported {
		if len(rules) > 1 {
			t.Errorf("%s is reported by more than one axis rule: %v", p, rules)
		}
	}
}
