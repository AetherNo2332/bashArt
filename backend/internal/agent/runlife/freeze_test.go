package runlife

import (
	"errors"
	"reflect"
	"testing"
	"yingce/backend/internal/generation"
)

func TestFreezeOrderAndEarlyFailure(t *testing.T) {
	var stages []string
	mark := func(name string) func() error { return func() error { stages = append(stages, name); return nil } }
	p := FreezePorts{SetHistory: func([]generation.TextMessage) { stages = append(stages, "history") }, FreezeAnchor: mark("anchor"), Features: mark("features"), Workspace: mark("workspace"), Preset: mark("preset"), ValidatePrewarm: mark("validate"), Context: mark("context"), Search: mark("search"), Directory: mark("directory"), AdmitPrewarm: mark("prewarm"), ModelTools: mark("model"), DirectoryIdentity: mark("identity"), Summary: mark("summary")}
	if err := FreezeInputs(p); err != nil {
		t.Fatal(err)
	}
	want := []string{"history", "anchor", "features", "workspace", "preset", "validate", "context", "search", "directory", "prewarm", "model", "identity", "summary"}
	if !reflect.DeepEqual(stages, want) {
		t.Fatalf("freeze order: %v", stages)
	}
	cause := errors.New("context failed")
	stages = nil
	p.Context = func() error { return cause }
	if err := FreezeInputs(p); !errors.Is(err, cause) {
		t.Fatalf("error identity: %v", err)
	}
	if len(stages) != 6 {
		t.Fatalf("continued after context failed: %v", stages)
	}
}
