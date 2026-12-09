package agentadapter

import (
	"reflect"
	"testing"

	"yingce/backend/internal/canvas/layout"
)

func TestShellFieldRulesPreserveCoercionAndEncoding(t *testing.T) {
	if got := StringIDs([]any{nil, " n1 ", 3, false, "<nil>"}); !reflect.DeepEqual(got, []string{"n1", "3", "false"}) {
		t.Fatalf("JSON array coercion changed: %#v", got)
	}
	if got := StringIDs([]string{" n1 ", "", " n2"}); !reflect.DeepEqual(got, []string{"n1", "n2"}) {
		t.Fatalf("string array normalization changed: %#v", got)
	}
	if got := DedupeStrings([]string{"", "a", "a", ""}); !reflect.DeepEqual(got, []string{"", "a"}) {
		t.Fatalf("stable deduplication changed: %#v", got)
	}
	if got := EncodeArgs(map[string]any{"text": "<tag>&"}); got != `{"text":"<tag>&"}` {
		t.Fatalf("HTML escaping changed: %s", got)
	}
	if got := EncodeArgs(map[string]any{"bad": make(chan int)}); got != "{}" {
		t.Fatalf("encoding failure changed: %s", got)
	}
	if LocalID("scope", "scope__n1") != "n1" || LocalID("", "scope__n1") != "scope__n1" {
		t.Fatal("local node name changed")
	}
	if ResourceReferenceHint("n1") != "cat ./file/n1.txt（只读视图）" {
		t.Fatal("resource path changed")
	}
}

func TestArrangeModesPreserveAliasesAndErrors(t *testing.T) {
	for _, value := range []string{"byType", " BY_TYPE ", "lane", "lanes"} {
		mode, err := ArrangeMode(value)
		if err != nil || mode != layout.ModeByLane {
			t.Fatalf("mode %q: %q %v", value, mode, err)
		}
	}
	if align, err := ArrangeAlign(" centerX "); err != nil || align != layout.AlignMode("centerx") {
		t.Fatalf("align changed: %q %v", align, err)
	}
	_, err := ArrangeMode("unknown")
	field, ok := err.(*FieldError)
	if !ok || field.Field != "mode" || field.Issue != "invalid_value" {
		t.Fatalf("mode error contract changed: %#v", err)
	}
}
