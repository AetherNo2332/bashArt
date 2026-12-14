package generation

import (
	"testing"

	"bashart/backend/capability/generation/api/contracttest"
)

func TestGenerationContractThroughModule(t *testing.T) {
	contracttest.Run(t, New)
}

func TestRootReferenceAndToleranceHelpers(t *testing.T) {
	refs, err := ParseTaskReferences([]byte(`{"referenceImages":[{"resourceId":"first","role":"first-frame"}]}`))
	if err != nil || len(refs) != 1 || refs[0].Role != "first_frame" {
		t.Fatalf("root parse = %+v err=%v", refs, err)
	}
	if got, err := DeriveVideoOperation(refs, []string{"image_to_video"}); err != nil || got != "image_to_video" {
		t.Fatalf("root derive = %q err=%v", got, err)
	}
	if !ResolutionWithinTolerance(1940, 1090, 1920, 1080) {
		t.Fatal("1.97% drift should be inside tolerance")
	}
	if ResolutionWithinTolerance(1920, 1120, 1920, 1080) {
		t.Fatal("3.7% height drift must be rejected")
	}
}
