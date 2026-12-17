package toolcatalog

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"bashart/backend/foundation/toolapi"
)

type stubProvider struct {
	specs   []toolapi.Spec
	invoked int
}

func (p *stubProvider) Tools() []toolapi.Spec { return p.specs }

func (p *stubProvider) Invoke(_ context.Context, call toolapi.Call) (toolapi.Result, error) {
	p.invoked++
	return toolapi.Result{Content: []toolapi.Content{{Kind: "text", Text: "ok:" + string(call.Name)}}}, nil
}

func readSpec(name string, version int) toolapi.Spec {
	return toolapi.Spec{
		Name:        toolapi.Name(name),
		Version:     version,
		InputSchema: json.RawMessage(`{"type":"object"}`),
		Approval:    toolapi.ApprovalNone,
	}
}

func writeSpec(name string, version int, approval toolapi.Approval) toolapi.Spec {
	s := readSpec(name, version)
	s.Write = true
	s.Approval = approval
	return s
}

func TestNewBuildsSortedReadOnlyCatalog(t *testing.T) {
	read := &stubProvider{specs: []toolapi.Spec{readSpec("canvas.node.get", 1)}}
	write := &stubProvider{specs: []toolapi.Spec{writeSpec("canvas.node.set", 1, toolapi.ApprovalAlways)}}
	cat, err := New(Deps{Providers: []toolapi.Provider{write, read}})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	catalog := cat.Catalog()
	if len(catalog) != 2 || catalog[0].Name != "canvas.node.get" || catalog[1].Name != "canvas.node.set" {
		t.Fatalf("catalog order wrong: %+v", catalog)
	}
	if _, _, ok := cat.Lookup("canvas.node.get"); !ok {
		t.Fatal("lookup of registered tool failed")
	}
	spec, p, err := cat.Resolve("canvas.node.set", 1)
	if err != nil || spec.Version != 1 || p != write {
		t.Fatalf("resolve: spec=%+v err=%v", spec, err)
	}
	if _, _, err := cat.Resolve("canvas.node.set", 2); !errors.Is(err, ErrUnknownTool) {
		t.Fatalf("wrong version must be rejected, got %v", err)
	}

	// The catalog must not alias caller-visible schema/slice memory.
	catalog[0].InputSchema[0] = 'X'
	catalog[0].Surfaces = append(catalog[0].Surfaces, "tampered")
	again := cat.Catalog()
	if strings.HasPrefix(string(again[0].InputSchema), "X") || len(again[0].Surfaces) != 0 {
		t.Fatalf("Catalog returned aliased memory: %s %v", again[0].InputSchema, again[0].Surfaces)
	}

	_, provider, err := cat.Resolve("canvas.node.get", 1)
	if err != nil {
		t.Fatalf("resolve for invocation: %v", err)
	}
	result, err := provider.Invoke(context.Background(), toolapi.Call{Name: "canvas.node.get"})
	if err != nil || read.invoked != 1 || len(result.Content) != 1 || result.Content[0].Text != "ok:canvas.node.get" {
		t.Fatalf("resolved provider did not reach the owner provider: %+v %v", result, err)
	}
}

func TestNewRejectsBadRegistrations(t *testing.T) {
	t.Run("nil provider", func(t *testing.T) {
		_, err := New(Deps{Providers: []toolapi.Provider{nil}})
		if !errors.Is(err, ErrMissingExecutor) {
			t.Fatalf("want ErrMissingExecutor, got %v", err)
		}
	})
	t.Run("typed nil provider", func(t *testing.T) {
		var p *stubProvider
		_, err := New(Deps{Providers: []toolapi.Provider{p}})
		if !errors.Is(err, ErrMissingExecutor) {
			t.Fatalf("want ErrMissingExecutor, got %v", err)
		}
	})
	t.Run("duplicate name different version", func(t *testing.T) {
		a := &stubProvider{specs: []toolapi.Spec{readSpec("canvas.node.get", 1)}}
		b := &stubProvider{specs: []toolapi.Spec{readSpec("canvas.node.get", 2)}}
		_, err := New(Deps{Providers: []toolapi.Provider{a, b}})
		if !errors.Is(err, ErrDuplicateName) {
			t.Fatalf("want ErrDuplicateName, got %v", err)
		}
	})
	t.Run("duplicate name same version", func(t *testing.T) {
		a := &stubProvider{specs: []toolapi.Spec{readSpec("canvas.node.get", 1)}}
		b := &stubProvider{specs: []toolapi.Spec{readSpec("canvas.node.get", 1)}}
		_, err := New(Deps{Providers: []toolapi.Provider{a, b}})
		if !errors.Is(err, ErrDuplicateVersion) {
			t.Fatalf("want ErrDuplicateVersion, got %v", err)
		}
	})
	t.Run("reserved names", func(t *testing.T) {
		for _, name := range []string{"agent.tool.call", "system.exec.run", "internal.memory.read"} {
			p := &stubProvider{specs: []toolapi.Spec{readSpec(name, 1)}}
			if _, err := New(Deps{Providers: []toolapi.Provider{p}}); !errors.Is(err, ErrReservedName) {
				t.Errorf("%s: want ErrReservedName, got %v", name, err)
			}
		}
	})
	t.Run("invalid policy", func(t *testing.T) {
		p := &stubProvider{specs: []toolapi.Spec{func() toolapi.Spec {
			s := readSpec("canvas.node.get", 1)
			s.Approval = toolapi.Approval(9)
			return s
		}()}}
		if _, err := New(Deps{Providers: []toolapi.Provider{p}}); !errors.Is(err, ErrInvalidSpec) {
			t.Errorf("want ErrInvalidSpec for unknown approval, got %v", err)
		}
		p = &stubProvider{specs: []toolapi.Spec{writeSpec("canvas.node.set", 1, toolapi.ApprovalNone)}}
		if _, err := New(Deps{Providers: []toolapi.Provider{p}}); !errors.Is(err, ErrInvalidSpec) {
			t.Errorf("want ErrInvalidSpec for write without approval, got %v", err)
		}
	})
	t.Run("invalid specs", func(t *testing.T) {
		cases := []toolapi.Spec{
			func() toolapi.Spec { s := readSpec("NotQualified", 1); return s }(),
			func() toolapi.Spec { s := readSpec("canvas.node", 1); return s }(),
			func() toolapi.Spec { s := readSpec("canvas.node.get", 0); return s }(),
			func() toolapi.Spec {
				s := readSpec("canvas.node.get", 1)
				s.InputSchema = json.RawMessage(`{not json`)
				return s
			}(),
			func() toolapi.Spec { s := readSpec("canvas.node.get", 1); s.Cost.PerCall = -1; return s }(),
		}
		for i, spec := range cases {
			p := &stubProvider{specs: []toolapi.Spec{spec}}
			if _, err := New(Deps{Providers: []toolapi.Provider{p}}); !errors.Is(err, ErrInvalidSpec) {
				t.Errorf("case %d (%s): want ErrInvalidSpec, got %v", i, spec.Name, err)
			}
		}
	})
}

func TestExportSchemaIsDeterministicAndSorted(t *testing.T) {
	specA := readSpec("canvas.node.get", 1)
	specB := writeSpec("canvas.node.set", 2, toolapi.ApprovalByPolicy)
	specB.Cost = toolapi.CostHint{Unit: "call", PerCall: 3}

	first, err := ExportSchema([]toolapi.Spec{specB, specA})
	if err != nil {
		t.Fatalf("ExportSchema: %v", err)
	}
	second, err := ExportSchema([]toolapi.Spec{specA, specB})
	if err != nil {
		t.Fatalf("ExportSchema second: %v", err)
	}
	if string(first) != string(second) {
		t.Fatalf("export is not deterministic across ordering:\n%s\n%s", first, second)
	}
	if !json.Valid(first) {
		t.Fatalf("export is not valid json: %s", first)
	}
	text := string(first)
	if !strings.Contains(text, `"schema_version": "agent-tool-schema/v1"`) ||
		!strings.Contains(text, `"protocol": "agentprotocol/v1"`) {
		t.Fatalf("missing doc identity: %s", text)
	}
	indexGet := strings.Index(text, `"canvas.node.get"`)
	indexSet := strings.Index(text, `"canvas.node.set"`)
	if indexGet < 0 || indexSet < 0 || indexGet > indexSet {
		t.Fatalf("tools are not name-sorted: get=%d set=%d", indexGet, indexSet)
	}
	if !strings.HasSuffix(text, "\n") {
		t.Fatal("export must end with a trailing newline")
	}
	empty, err := ExportSchema(nil)
	if err != nil {
		t.Fatalf("empty export: %v", err)
	}
	if string(empty) != "{\n  \"schema_version\": \"agent-tool-schema/v1\",\n  \"protocol\": \"agentprotocol/v1\",\n  \"tools\": []\n}\n" {
		t.Fatalf("unexpected empty export bytes: %q", string(empty))
	}
}
