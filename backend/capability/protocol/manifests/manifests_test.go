package manifests

import "testing"

func TestDocumentsExposeAllDeclarations(t *testing.T) {
	docs := Documents()
	if len(docs) != 8 {
		t.Fatalf("Documents count = %d, want 8", len(docs))
	}
	for i, doc := range docs {
		if len(doc) == 0 {
			t.Fatalf("Documents[%d] is empty", i)
		}
	}
}
