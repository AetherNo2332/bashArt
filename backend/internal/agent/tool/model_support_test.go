package tool

import "testing"

func TestModelSupportsTools(t *testing.T) {
	supported, unsupported := true, false
	tests := []struct {
		name  string
		facts ModelToolSupportFacts
		want  bool
	}{
		{name: "undeclared", facts: ModelToolSupportFacts{}, want: true},
		{name: "declared supported", facts: ModelToolSupportFacts{ChannelDeclared: &supported}, want: true},
		{name: "declared unsupported", facts: ModelToolSupportFacts{ChannelDeclared: &unsupported}, want: false},
		{name: "route unsupported", facts: ModelToolSupportFacts{ChannelDeclared: &supported, Routes: []ModelRouteSupport{{ToolCallingSupported: &unsupported}}}, want: false},
		{name: "route undeclared", facts: ModelToolSupportFacts{Routes: []ModelRouteSupport{{}}}, want: true},
		{name: "all supported", facts: ModelToolSupportFacts{Routes: []ModelRouteSupport{{ToolCallingSupported: &supported}}}, want: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := ModelSupportsTools(test.facts); got != test.want {
				t.Fatalf("ModelSupportsTools(%+v) = %v, want %v", test.facts, got, test.want)
			}
		})
	}
}
