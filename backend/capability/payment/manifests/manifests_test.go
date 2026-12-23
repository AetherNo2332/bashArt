package manifests

import "testing"

func TestDocumentsExposeAllDeclarations(t *testing.T) {
	docs := Documents()
	if len(docs) != 5 {
		t.Fatalf("Documents count = %d, want 5", len(docs))
	}
	for i, doc := range docs {
		if len(doc) == 0 {
			t.Fatalf("Documents[%d] is empty", i)
		}
	}
}
