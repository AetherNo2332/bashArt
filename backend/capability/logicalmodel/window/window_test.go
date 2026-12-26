package window

import (
	"errors"
	"testing"

	"bashart/backend/capability/logicalmodel/api"
)

func TestNew_ReturnsStatelessHandle(t *testing.T) {
	handle, err := New(Deps{})
	if err != nil {
		t.Fatalf("New(Deps{}) error = %v", err)
	}
	if handle != (T{}) {
		t.Fatalf("New(Deps{}) = %+v, want zero T", handle)
	}
}

func TestParse_AbsentOrNullFieldsAreNotDeclared(t *testing.T) {
	cases := []string{
		`{}`,
		`{"capability":"text"}`,
		`{"context_window":null}`,
		`{"max_output_tokens":null}`,
		`{"context_window":null,"max_output_tokens":null}`,
		`{"version":1,"capability":"text","operations":["text"],"reasoning":{"supported":true,"levels":["low"]},"resolutions":[{"name":"1080p"}]}`,
	}
	for _, raw := range cases {
		got, present, err := Parse(raw)
		if err != nil {
			t.Fatalf("Parse(%s) error = %v", raw, err)
		}
		if present || got.ContextWindow != 0 || got.MaxOutputTokens != 0 {
			t.Fatalf("Parse(%s) = (%+v, %v), want undeclared", raw, got, present)
		}
		if err := Validate(raw); err != nil {
			t.Fatalf("Validate(%s) error = %v", raw, err)
		}
	}
}

func TestParse_DeclaredPositiveIntegers(t *testing.T) {
	got, present, err := Parse(`{"version":1,"capability":"text","context_window":131072,"max_output_tokens":8192,"reasoning":{"supported":true,"levels":["low"]},"unknown_block":{"nested":[1,2,3]}}`)
	if err != nil {
		t.Fatalf("Parse error = %v", err)
	}
	if !present || got.ContextWindow != 131072 || got.MaxOutputTokens != 8192 {
		t.Fatalf("Parse = (%+v, %v), want 131072/8192 declared", got, present)
	}
	if err := Validate(`{"version":1,"capability":"text","context_window":1,"max_output_tokens":1}`); err != nil {
		t.Fatalf("Validate(min positives) error = %v", err)
	}
}

func TestParse_PartialDeclarationOmitsUndeclaredField(t *testing.T) {
	contextOnly, present, err := Parse(`{"capability":"text","context_window":65536}`)
	if err != nil {
		t.Fatalf("Parse context-only error = %v", err)
	}
	if !present || contextOnly.ContextWindow != 65536 || contextOnly.MaxOutputTokens != 0 {
		t.Fatalf("Parse context-only = (%+v, %v)", contextOnly, present)
	}
	outputOnly, present, err := Parse(`{"capability":"text","max_output_tokens":2048}`)
	if err != nil {
		t.Fatalf("Parse output-only error = %v", err)
	}
	if !present || outputOnly.ContextWindow != 0 || outputOnly.MaxOutputTokens != 2048 {
		t.Fatalf("Parse output-only = (%+v, %v)", outputOnly, present)
	}
	nullContext, present, err := Parse(`{"context_window":null,"max_output_tokens":4096}`)
	if err != nil {
		t.Fatalf("Parse null context error = %v", err)
	}
	if !present || nullContext.ContextWindow != 0 || nullContext.MaxOutputTokens != 4096 {
		t.Fatalf("Parse null context = (%+v, %v)", nullContext, present)
	}
}

func TestParse_RejectsInvalidRootSpec(t *testing.T) {
	cases := []string{
		``,
		`null`,
		`[]`,
		`"text"`,
		`{`,
		`{"context_window":1} trailing`,
		`{"context_window":1}{}`,
	}
	for _, raw := range cases {
		got, present, err := Parse(raw)
		if !errors.Is(err, api.ErrInvalid) {
			t.Errorf("Parse(%q) err = %v, want ErrInvalid", raw, err)
		}
		if present || got.ContextWindow != 0 || got.MaxOutputTokens != 0 {
			t.Errorf("Parse(%q) = (%+v, %v), want zero on failure", raw, got, present)
		}
		if err := Validate(raw); !errors.Is(err, api.ErrInvalid) {
			t.Errorf("Validate(%q) err = %v, want ErrInvalid", raw, err)
		}
	}
}

func TestParse_RejectsInvalidDeclaredFields(t *testing.T) {
	invalidValues := []string{
		`0`,
		`-1`,
		`-0`,
		`1.5`,
		`1.0`,
		`1e3`,
		`1E3`,
		`"128"`,
		`true`,
		`false`,
		`[]`,
		`{}`,
		`999999999999999999999999`,
	}
	for _, field := range []string{"context_window", "max_output_tokens"} {
		for _, value := range invalidValues {
			raw := `{"capability":"text","` + field + `":` + value + `}`
			got, present, err := Parse(raw)
			if !errors.Is(err, api.ErrInvalid) {
				t.Errorf("Parse(%s): err = %v, want ErrInvalid", raw, err)
				continue
			}
			if present || got.ContextWindow != 0 || got.MaxOutputTokens != 0 {
				t.Errorf("Parse(%s) = (%+v, %v), want zero on failure", raw, got, present)
			}
			if err := Validate(raw); !errors.Is(err, api.ErrInvalid) {
				t.Errorf("Validate(%s): err = %v, want ErrInvalid", raw, err)
			}
		}
	}
	// One valid field must not mask an invalid sibling.
	mixed := `{"context_window":131072,"max_output_tokens":0}`
	if _, _, err := Parse(mixed); !errors.Is(err, api.ErrInvalid) {
		t.Errorf("Parse(%s): err = %v, want ErrInvalid", mixed, err)
	}
}
