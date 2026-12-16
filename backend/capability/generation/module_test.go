package generation

import (
	"testing"

	"bashart/backend/capability/generation/api/contracttest"
)

func TestGenerationContractThroughModule(t *testing.T) {
	contracttest.Run(t, New)
}

func TestRootReferenceAndToleranceHelpers(t *testing.T) {
	module, err := New(contracttest.EmptyDeps())
	if err != nil {
		t.Fatal(err)
	}
	refs, err := module.ParseReferences([]byte(`{"referenceImages":[{"resourceId":"first","role":"first-frame"}]}`))
	if err != nil || len(refs) != 1 || refs[0].Role != "first_frame" {
		t.Fatalf("module parse = %+v err=%v", refs, err)
	}
	if got, err := module.DeriveVideoOperation(refs, []string{"image_to_video"}); err != nil || got != "image_to_video" {
		t.Fatalf("module derive = %q err=%v", got, err)
	}
}
