package kernel

import (
	"reflect"
	"testing"
)

func TestObjectOrderPreservesLegacyObjectShapes(t *testing.T) {
	for _, value := range []any{
		[]any{map[string]any{"id": " b "}, false, map[string]any{}, map[string]any{"id": 3}, map[string]any{"id": "b"}},
		[]map[string]any{{"id": " b "}, {}, {"id": 3}, {"id": "b"}},
	} {
		if got := ObjectOrder(value); !reflect.DeepEqual(got, []string{"b", "", "3", "b"}) {
			t.Fatalf("object IDs changed: %#v", got)
		}
	}
	if got := ObjectOrder(nil); got == nil || len(got) != 0 {
		t.Fatalf("empty order must remain a non-nil empty slice: %#v", got)
	}
	if !SameObjectOrder(nil, []string{}) || SameObjectOrder([]string{"a"}, []string{"b"}) || SameObjectOrder([]string{"a"}, nil) {
		t.Fatal("positional order comparison changed")
	}
}
