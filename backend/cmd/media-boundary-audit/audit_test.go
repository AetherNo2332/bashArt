package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestAuditBackendScopesAndBaselineCounts(t *testing.T) {
	root := t.TempDir()
	fixture := `package app
// sameProviderOrigin media.previewUrl
type output struct { Preview string ` + "`json:\"previewUrl,omitempty\"`" + ` }
func calls() {
	downloadRemoteResource()
	if sameProviderOrigin() { applyProviderAuth() }
	storage.SignCDNURL()
	_ = map[string]string{"dataUrl": ""}
}
`
	writeFixture(t, root, "backend/internal/app/media.go", fixture)
	writeFixture(t, root, "backend/internal/app/media_test.go", fixture)
	writeFixture(t, root, "backend/third_party/media.go", fixture)
	writeFixture(t, root, "backend/cmd/media-boundary-audit/example.go", fixture)
	writeFixture(t, root, "backend/internal/storage/media.go", "package storage\nfunc SignCDNURL() {}")

	points, err := scanBackend(filepath.Join(root, "backend"))
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]int{}
	for _, point := range points {
		found[point.Capability]++
		if point.Symbol == "SignCDNURL" && point.Owner != (point.File == "backend/internal/storage/media.go") {
			t.Fatalf("incorrect delivery owner: %+v", point)
		}
	}
	want := map[string]int{ingestCapability: 3, "media.url-rewrite": 2, "media.deliver": 2}
	if !reflect.DeepEqual(found, want) {
		t.Fatalf("got %v, want %v", found, want)
	}

	var body bytes.Buffer
	if err := run(root, "ingest-baseline", "", &body); err != nil {
		t.Fatal(err)
	}
	var baseline []allowance
	if err := json.Unmarshal(body.Bytes(), &baseline); err != nil || len(baseline) != 3 {
		t.Fatalf("invalid baseline: %s, %v", body.String(), err)
	}
	snapshotPath := writeFixture(t, root, "baseline.json", body.String())
	counts, err := loadBaseline(snapshotPath)
	if err != nil {
		t.Fatal(err)
	}
	// Same file/symbol on a different line still consumes the original allowance.
	// A second hit with the same ID exceeds that allowance.
	point := touchpoint{Capability: ingestCapability, Symbol: "downloadRemoteResource", File: "backend/internal/app/media.go"}
	reordered := []touchpoint{point, point}
	reordered[0].Line = 10
	reordered[1].Line = 20
	markBaseline(reordered, counts)
	if !reordered[0].InBaseline || reordered[1].InBaseline {
		t.Fatalf("baseline membership = %+v", reordered)
	}
}

func TestAuditRejectsMalformedBaseline(t *testing.T) {
	valid := `{"id":"backend/internal/app/media.go:media.ingest:sameProviderOrigin","count":1}`
	for _, body := range []string{"null", "[" + valid + "," + valid + "]",
		`[{"id":"backend/internal/app/media.go:media.deliver:SignCDNURL","count":1}]`,
		`[{"id":"backend/internal/app/media.go:media.ingest:applyProviderAuth","count":0}]`,
	} {
		path := writeFixture(t, t.TempDir(), "baseline.json", body)
		if _, err := loadBaseline(path); err == nil {
			t.Fatalf("invalid baseline accepted: %s", body)
		}
	}
}

func writeFixture(t *testing.T, root, name, body string) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
