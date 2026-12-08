package main

import (
	"path/filepath"
	"testing"
)

func TestMediaIngestCeilingsUseExplicitGitBase(t *testing.T) {
	f := newRepoFixture(t)
	backend := filepath.Join(f.root, "backend")
	old := f.commit()
	if findings, err := checkMediaIngestCeilings(backend, old); err != nil || len(findings) != 0 {
		t.Fatalf("base predating S0: %+v, %v", findings, err)
	}
	// In the fixture, S0 permitted no debt. A larger working-tree S0 file
	// cannot authorize introducing S1 allowances against that Git base.
	f.write(s0MediaManifest, `[]`)
	s0 := f.commit()
	f.write(s0MediaManifest, `null`)
	if findings, err := checkMediaIngestCeilings(backend, s0); err != nil || len(findings) == 0 {
		t.Fatalf("S1 introduction did not use the Git S0 snapshot: %+v, %v", findings, err)
	}
	// Once S1 exists, its manifest wins even if the old S0 copy is malformed.
	f.write(s1MediaManifest, `[]`)
	s1 := f.commit()
	if findings, err := checkMediaIngestCeilings(backend, s1); err != nil || len(findings) == 0 {
		t.Fatalf("S1 did not use the Git S1 snapshot: %+v, %v", findings, err)
	}
}
