package ecommerceknowledge

import "testing"

func TestBuiltinDomainEntriesAreUniqueAndComplete(t *testing.T) {
	entries := BuiltinDomainEntries()
	if len(entries) == 0 {
		t.Fatal("no builtin entries")
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		if entry.ID == "" || seen[entry.ID] {
			t.Fatalf("duplicate or empty id %q", entry.ID)
		}
		seen[entry.ID] = true
		if entry.SourceID == "" || entry.KnowledgeDomain == "" || entry.Title == "" || entry.ContentJSON == "" {
			t.Fatalf("incomplete entry %+v", entry)
		}
		if entry.SourceID != BuiltinSourceID(entry.KnowledgeDomain) {
			t.Fatalf("entry %s source %s does not match domain %s", entry.ID, entry.SourceID, entry.KnowledgeDomain)
		}
		if entry.ReviewStatus != "approved" || entry.TrustLevel != "first_party" || entry.DedupHash == "" {
			t.Fatalf("entry %s not normalized: %+v", entry.ID, entry)
		}
	}
}

func TestBuiltinSourceSpecsCoverEveryDomain(t *testing.T) {
	domains := map[string]bool{}
	for _, spec := range BuiltinSourceSpecs {
		if spec.Domain == "" || spec.Name == "" || spec.URL == "" {
			t.Fatalf("incomplete source spec: %+v", spec)
		}
		if domains[spec.Domain] {
			t.Fatalf("duplicate domain %s", spec.Domain)
		}
		domains[spec.Domain] = true
	}
	for _, entry := range BuiltinDomainEntries() {
		if !domains[entry.KnowledgeDomain] {
			t.Fatalf("domain %s has no source spec", entry.KnowledgeDomain)
		}
	}
}

func TestVersionNewerOnlyUpgradesKnownRevisions(t *testing.T) {
	cases := []struct {
		shipped, stored string
		want            bool
	}{
		{"kb01-v2-20261201", "kb01-v1-20261030", true},
		{"kb01-v1-20261030", "kb01-v2-20261201", false},
		{"kb01-v1-20261030", "kb01-v1-20261030", false},
		{"unknown", "kb01-v1-20261030", false},
		{"kb01-v1-20261030", "unknown", true},
	}
	for _, tc := range cases {
		if got := VersionNewer(tc.shipped, tc.stored); got != tc.want {
			t.Errorf("VersionNewer(%q, %q) = %v, want %v", tc.shipped, tc.stored, got, tc.want)
		}
	}
}

func TestContentHashIsStableAndContentSensitive(t *testing.T) {
	entry := BuiltinDomainEntries()[0]
	first := ContentHash(entry)
	if again := ContentHash(entry); again != first {
		t.Fatalf("hash is not stable: %s != %s", first, again)
	}
	entry.Title += " changed"
	if ContentHash(entry) == first {
		t.Fatal("hash ignores title changes")
	}
}

func TestDomainForMapsKnowledgeTypes(t *testing.T) {
	cases := map[string]string{
		"copywriting_pattern": "KB05",
		"visual_style":        "KB03",
		"layout_pattern":      "KB04",
		"photography":         "KB06",
		"scene_pattern":       "KB07",
		"platform_rule":       "KB08",
		"quality_rule":        "KB10",
		"trend":               "KB09",
		"marketing_strategy":  "KB02",
		"product_knowledge":   "KB01",
		"unknown":             "KB01",
	}
	for kind, want := range cases {
		if got := DomainFor(kind, ""); got != want {
			t.Errorf("DomainFor(%q) = %q, want %q", kind, got, want)
		}
	}
}
