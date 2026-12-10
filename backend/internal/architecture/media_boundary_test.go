package architecture

import (
	"strings"
	"testing"
)

func TestMediaBoundaryRejectsNewTouchpoints(t *testing.T) {
	cases := []struct {
		name, file, source, id, rule string
		value, limit                 int
	}{
		{
			"same-file ingest growth", "internal/app/provider_http_client.go", `package app
func applyProviderAuth() {}
func f() { applyProviderAuth(); applyProviderAuth(); applyProviderAuth(); applyProviderAuth() }
`, "media.ingest:applyProviderAuth", mediaIngestRule, 5, 4,
		},
		{
			"moved ingest alias", "internal/app/new.go", `package app
var use = downloadRemoteResource
`, "media.ingest:downloadRemoteResource", mediaIngestRule, 1, 0,
		},
		{
			"secondary download helper", "internal/app/provider_image.go", `package app
func leak(s *Service) { _ = s.downloadTaskMedia }
`, "media.ingest:leak:downloadTaskMedia", mediaIngestRule, 1, 0,
		},
		{
			"aliased signer import", "internal/app/new.go", `package app
import sign "yingce/backend/internal/storage"
var mint = sign.SignCDNURL
`, "media.deliver:var.mint:SignCDNURL", mediaDeliveryRule, 1, 0,
		},
		{
			"dot imported signer", "internal/app/new.go", `package app
import . "yingce/backend/internal/storage"
var mint = SignCDNURL
`, "media.deliver:package:dot-import", mediaDeliveryRule, 1, 0,
		},
		{
			"signer alias use", "internal/app/storage_adapters.go", `package app
func leak() { _ = signedOriginObjectURL }
`, "media.deliver:leak:signedOriginObjectURL", mediaDeliveryRule, 1, 0,
		},
		{
			"direct SDK presign", "internal/handler/new.go", `package handler
func leak() { sign.PresignGetObject() }
`, "media.deliver:leak:PresignGetObject", mediaDeliveryRule, 1, 0,
		},
		{
			"manual signature query", "internal/handler/new.go", `package handler
func leak() { q.Set("X-Amz-Signature", sig) }
`, "media.deliver:leak:x-amz-signature", mediaDeliveryRule, 1, 0,
		},
		{
			"another handler function bypasses resolution", "internal/handler/resource_delivery.go", `package handler
import media "yingce/backend/internal/assets"
func leak() { _ = media.DeliveryCDN }
`, "media.deliver:leak:DeliveryCDN", mediaDeliveryRule, 1, 0,
		},
		{
			"raw and aliased URL writes", "internal/app/new.go", `package app
func leak(upstreamURL string) map[string]any {
    source := upstreamURL
    result := map[string]any{"dataUrl": "https://example.invalid/a"}
    result["dataUrl"] = source
    return result
}
`, "media.url-rewrite:leak:dataUrl", mediaRewriteRule, 2, 0,
		},
		{
			"preview field write", "internal/app/new.go", `package app
func leak(upstream result) result { return result{PreviewURL: upstream.URL} }
`, "media.url-rewrite:leak:previewUrl", mediaRewriteRule, 1, 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := testBackend(t, map[string]string{tc.file: tc.source})
			id := "backend/" + tc.file + ":" + tc.id
			// Even an ordinary size/complexity baseline entry cannot hide a media finding.
			baseline := Baseline{Allowances: []Allowance{{ID: id, Max: tc.value}}}
			findings, err := Check(root, baseline)
			if err != nil || len(findings) != 1 {
				t.Fatalf("Check got %+v, %v", findings, err)
			}
			f := findings[0]
			if f.ID != id || f.Rule != tc.rule || f.Value != tc.value || f.Limit != tc.limit {
				t.Fatalf("finding = %+v, want %s rule=%s (%d > %d)", f, id, tc.rule, tc.value, tc.limit)
			}
		})
	}
}

func TestMediaBoundaryAcceptsOwnerAndSafeMediaPaths(t *testing.T) {
	root := testBackend(t, map[string]string{
		"internal/assets/access.go": `package assets
import store "yingce/backend/internal/storage"
func ResolveAccess() { _ = store.SignCDNURL }
`,
		"internal/handler/resource_delivery.go": `package handler
import media "yingce/backend/internal/assets"
func serveResourceDelivery() { _ = media.DeliveryCDN }
`,
		"internal/app/new.go": "package app\n" + `
import media "yingce/backend/internal/assets"
type output struct { DataURL string ` + "`json:\"dataUrl\"`" + ` }
func deliver(input map[string]any, id string, ingestor *media.MediaIngestor) output {
    _ = ingestor.Plan
    _ = input["previewUrl"]
    fileURL := media.FileURL(id)
    return output{DataURL: fileURL}
}
func inline(data []byte) map[string]any { return map[string]any{"dataUrl": dataURL("image/png", data)} }
`,
		"internal/app/new_test.go": `package app
func fixture() { _ = downloadRemoteResource }
`,
	})
	findings, err := Check(root, Baseline{})
	if err != nil || len(findings) != 0 {
		t.Fatalf("Check got %+v, %v", findings, err)
	}
}

func TestCompareMediaIngestCeilings(t *testing.T) {
	const id = "backend/internal/app/provider_http_client.go:media.ingest:applyProviderAuth"
	findings, err := CompareMediaIngestCeilings([]byte(`[{"id":"` + id + `","count":3}]`))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range findings {
		if f.ID == id && f.Rule == mediaIngestLimit && f.Limit == 3 && f.Value == 4 {
			return
		}
	}
	t.Fatalf("increased ceiling was not rejected: %+v", findings)
}

func TestMediaGenerationHostAllowanceMigration(t *testing.T) {
	previous := strings.ReplaceAll(string(mediaIngestBaseline), "app/generation_engine.go:", "app/generation_bridge.go:")
	findings, err := CompareMediaIngestCeilings([]byte(previous))
	if err != nil || len(findings) != 0 {
		t.Fatalf("unchanged host allowance must transfer: findings=%+v, error=%v", findings, err)
	}
	const migratedID = "backend/internal/app/generation_engine.go:media.ingest:persistGeneratedMediaResult"
	findings, err = CompareMediaIngestCeilings([]byte(`[]`))
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range findings {
		if finding.ID == migratedID && finding.Value == 1 && finding.Limit == 0 {
			return
		}
	}
	t.Fatalf("migration must require a trusted allowance: %+v", findings)
}

func TestMediaGenerationHostRejectsDuplicateTrustedAllowances(t *testing.T) {
	previous := []byte(`[
		{"id":"backend/internal/app/generation_bridge.go:media.ingest:persistGeneratedMediaResult","count":1},
		{"id":"backend/internal/app/generation_engine.go:media.ingest:persistGeneratedMediaResult","count":1}
	]`)
	if _, err := CompareMediaIngestCeilings(previous); err == nil {
		t.Fatal("both file paths must not grant two allowances to the same host")
	}
}

func TestMediaGenerationHostRejectsAdditionalIngest(t *testing.T) {
	root := testBackend(t, map[string]string{
		"internal/app/generation_engine.go": `package app
type generationHost struct{}
func (h *generationHost) Persist() { h.persistGeneratedMediaResult(); h.persistGeneratedMediaResult() }
`,
	})
	findings, err := Check(root, Baseline{})
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range findings {
		if finding.Rule == mediaIngestRule && strings.HasSuffix(finding.ID, ":persistGeneratedMediaResult") && finding.Value == 2 && finding.Limit == 1 {
			return
		}
	}
	t.Fatalf("migrated allowance must keep its original ceiling: %+v", findings)
}
