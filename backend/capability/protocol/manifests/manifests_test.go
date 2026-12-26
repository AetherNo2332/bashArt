package manifests

import "testing"

func TestDocumentsExposeAllDeclarations(t *testing.T) {
	docs := Documents()
	if len(docs) != 16 {
		t.Fatalf("Documents count = %d, want 16", len(docs))
	}
	for i, doc := range docs {
		if len(doc) == 0 {
			t.Fatalf("Documents[%d] is empty", i)
		}
	}
}
