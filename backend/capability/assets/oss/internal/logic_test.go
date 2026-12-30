package internal

import (
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

// TestToConfig_ProjectsTestedFactsAndDegradesMissing proves the masked config
// projects the bound snapshot's recorded test facts, and a missing/untested row
// degrades to zero TestedAt/TestedDigest rather than fabricating a verdict.
// This is a facade-edge pure projection: the store lookup lives in the oss module.
func TestToConfig_ProjectsTestedFactsAndDegradesMissing(t *testing.T) {
	s := api.UserOSSSetting{
		Provider:       api.UserOSSProviderAliyun,
		Enabled:        true,
		LocationID:     "loc-1",
		CredentialsEnc: "enc:v1:token",
	}
	snap := api.LocationSnapshot{Bucket: "media", Endpoint: "https://oss.example.com"}
	testedAt := time.Date(2026, 12, 26, 8, 30, 0, 0, time.UTC)
	loc := api.StorageLocation{TestedDigest: "abc123", TestedAt: testedAt}

	cfg := ToConfig(s, snap, loc)
	if cfg.TestedDigest != "abc123" || !cfg.TestedAt.Equal(testedAt) {
		t.Fatalf("tested facts = %+v", cfg)
	}

	zero := ToConfig(s, snap, api.StorageLocation{})
	if zero.TestedDigest != "" || !zero.TestedAt.IsZero() {
		t.Fatalf("missing row must degrade to zero facts: %+v", zero)
	}
}
