package application

import (
	"errors"
	"testing"
	"time"
)

func TestAgentHistoryRulesPreserveConcurrencyAndNoOp(t *testing.T) {
	input := DocumentHistoryInput{
		CanvasID: "canvas", Current: []byte(`{"id":"canvas","title":"old","revision":7}`),
		Before:  []byte(`{"id":"canvas","title":"old","updatedAt":"earlier"}`),
		Desired: []byte(`{"id":"canvas","title":"old","revision":0,"remoteContentHash":"client"}`),
		Now:     time.Unix(10, 0).UTC(),
	}
	out, err := PrepareDocumentHistory(input)
	if err != nil || !out.NoOp {
		t.Fatalf("bookkeeping created an edit: %+v %v", out, err)
	}
	input.Before = []byte(`{"id":"canvas","title":"stale"}`)
	if _, err := PrepareDocumentHistory(input); !errors.Is(err, ErrDocumentConflict) {
		t.Fatalf("stale before document accepted: %v", err)
	}
	input.Before = nil
	input.Desired = []byte(`null`)
	if _, err := PrepareDocumentHistory(input); err == nil {
		t.Fatal("null document accepted")
	}
}

func TestAgentHistoryMutationKeepsDocumentAndRowTitleSemantics(t *testing.T) {
	out, err := PrepareDocumentHistory(DocumentHistoryInput{
		CanvasID: "canvas", Current: []byte(`{"title":"old"}`),
		Desired: []byte(`{"title":"  next  ","projectId":"  project  ","revision":9,"remoteContentHash":"stale"}`),
		Now:     time.Unix(10, 0).UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Title == nil || *out.Title != "next" || out.ProjectID == nil || *out.ProjectID != "project" {
		t.Fatalf("persisted row attributes: %+v", out)
	}
	doc, err := historyDocument(out.Document)
	if err != nil || doc["title"] != "  next  " || doc["id"] != "canvas" || doc["revision"] != nil || doc["remoteContentHash"] != nil {
		t.Fatalf("document semantics changed: %s %v", out.Document, err)
	}
}
