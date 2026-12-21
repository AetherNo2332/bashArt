package main

import (
	"fmt"
	"go/token"
	"strings"
)

// Object-key / signed-URL advisory (codegraph research, 2026-12-21). This is a
// METHOD HINT, not an admission gate: it never returns a Finding and never
// changes the exit code. It scans capability/modules production code (assembly
// is out of scope) for hand-assembled object keys and hand-built signed URLs,
// and asks the reviewer whether the work should go through the capability/assets
// surface instead.
//
// Deliberately NOT a hard rule: assembly legitimately derives content-addressable
// keys, so a hard judgement would misfire. Advisory scope is capability/modules
// only, so assembly and cmd are never observed.

// runObjectKeyAdvisory emits the non-failing observe notes for the object-key scan.
func runObjectKeyAdvisory(p *Project, scope string) {
	for _, note := range objectKeyNotes(p, scope) {
		observe("object-key-advisory: %s", note)
	}
}

// objectKeyNotes returns advisory notes (pure, testable without stdout capture).
func objectKeyNotes(p *Project, scope string) []string {
	var notes []string
	for _, pkg := range p.Packages {
		cls := ClassOf(pkg.Rel)
		if cls != ClassCapability && cls != ClassModules {
			continue
		}
		for _, sf := range pkg.Files { // production files only
			if scope != "" && !strings.HasPrefix(sf.Rel, strings.Trim(scope, "/")) {
				continue
			}
			consts := packageStringConstsForFile(sf)
			var signedURL, assembledKey bool
			walkConstStrings(sf.AST, consts, func(value string, _ token.Pos, _ bool) {
				low := strings.ToLower(value)
				if containsAny(low, "x-amz", "signature=", "presign", "expires=", "?token=") {
					signedURL = true
				}
				// A path-like literal carrying key/object semantics is the
				// fragment a hand-assembled object key is built from.
				if strings.Contains(value, "/") && containsAny(low, "key", "object") {
					assembledKey = true
				}
			})
			if !signedURL && !assembledKey {
				continue
			}
			var reasons []string
			if assembledKey {
				reasons = append(reasons, "hand-assembled object key")
			}
			if signedURL {
				reasons = append(reasons, "hand-built signed URL")
			}
			notes = append(notes, fmt.Sprintf("%s: %s: review whether to route object keys / signed URLs through the capability/assets surface instead of assembling them here",
				sf.Rel, strings.Join(reasons, " + ")))
		}
	}
	return notes
}
