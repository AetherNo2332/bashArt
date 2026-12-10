package bootstrap

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"yingce/backend/internal/ecommerceknowledge"
	"yingce/backend/internal/model"
)

func TestEcommerceReviewedExcerptRejectsChangedSource(t *testing.T) {
	source := ecommerceknowledge.SourceSpec{ID: "review-fixture", Repository: "test/fixture", Commit: strings.Repeat("a", 40), License: "MIT"}
	data := []byte("reference guidance\n")
	digest := sha256.Sum256(data)
	key := source.ID + "/guide.md"
	ecommerceknowledge.ReviewedExcerpts[key] = ecommerceknowledge.ReviewedExcerpt{Digest: hex.EncodeToString(digest[:]), Title: "Reviewed guidance", Guidance: "Preserve product identity"}
	t.Cleanup(func() { delete(ecommerceknowledge.ReviewedExcerpts, key) })
	entry := model.EcommerceKnowledgeEntry{KnowledgeType: "photography", Category: "general", ReviewStatus: "pending"}
	if ecommerceknowledge.ApplyReviewedExcerpt(&entry, source, "guide.md", []byte("modified reference")) || entry.ReviewStatus != "pending" {
		t.Fatal("modified source gained approved status")
	}
	if !ecommerceknowledge.ApplyReviewedExcerpt(&entry, source, "guide.md", data) || entry.ReviewStatus != "approved" || entry.SourceCommit != source.Commit || entry.VerifiedAt == nil || !strings.Contains(entry.ContentJSON, "upstreamSha256") {
		t.Fatalf("reviewed excerpt lost its evidence: %#v", entry)
	}
	if ecommerceknowledge.ApplyReviewedExcerpt(&entry, source, "unknown.md", data) {
		t.Fatal("unreviewed document gained approval")
	}
}
