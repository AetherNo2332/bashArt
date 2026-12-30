package main

import (
	"strings"
	"testing"
)

func projectionWireFixture() map[string]string {
	return map[string]string{
		"capability/foo/store/widget.go": `package store

type Widget struct {
	ID   string
	Name string
}

type WidgetRow struct {
	ID   string
	Name string
}

func WidgetToRow(w Widget) WidgetRow {
	return WidgetRow{ID: w.ID, Name: w.Name}
}
`,
	}
}

func TestProjectionWireAdvisory_ObservesUncoveredToRow(t *testing.T) {
	notes := projectionWireNotes(fixture(t, projectionWireFixture()), "")
	joined := strings.Join(notes, "\n")
	for _, want := range []string{
		"projection WidgetToRow",
		"capability/foo/store/widget.go:13",
		"capability/foo/store",
		"DEBT-ADMIN-PROJECTION-01",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected note containing %q, got:\n%s", want, joined)
		}
	}
	obs := captureObserve(t, func() {
		runProjectionWireAdvisory(fixture(t, projectionWireFixture()), "")
	})
	if !strings.Contains(obs, "arch: observe: projection-wire-advisory:") {
		t.Fatalf("expected advisory observe output, got %q", obs)
	}
}

func TestProjectionWireAdvisory_SilentWhenToRowIsTested(t *testing.T) {
	files := projectionWireFixture()
	files["capability/foo/store/widget_test.go"] = `package store

import "testing"

func TestWidgetToRowRoundTrip(t *testing.T) {
	row := WidgetToRow(Widget{ID: "a", Name: "b"})
	if row.ID != "a" || row.Name != "b" {
		t.Fatal("projection dropped a field")
	}
}
`
	if notes := projectionWireNotes(fixture(t, files), ""); len(notes) != 0 {
		t.Fatalf("expected no notes for a tested projection, got %v", notes)
	}
}