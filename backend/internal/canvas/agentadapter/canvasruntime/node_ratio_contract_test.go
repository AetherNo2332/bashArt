package canvasruntime

import "testing"

func TestNodeProjectionWithoutHostUnknownRatioSyntax(t *testing.T) {
	projection := NewNodeFieldProjection(nil, nil)
	for _, mode := range []string{"image", "video"} {
		t.Run(mode, func(t *testing.T) {
			node := map[string]any{"type": mode}
			for _, test := range []struct {
				raw  string
				want string
			}{
				{raw: "32:18", want: "32:18"},
				{raw: " 032.00 ： 018.0 ", want: "32:18"},
				{raw: "1.5:1", want: "1.5:1"},
				{raw: " AUTO "},
				{},
			} {
				if got, err := projection.AspectRatioWrite(node, test.raw); err != nil || got != test.want {
					t.Errorf("input %q: got %q %v, want %q", test.raw, got, err, test.want)
				}
			}
			for _, raw := range []string{"1280x720", "0:9", "-16:9", "NaN:9", "Inf:9", "16:9:1"} {
				if got, err := projection.AspectRatioWrite(node, raw); err == nil || got != "" {
					t.Errorf("invalid input %q accepted: %q %v", raw, got, err)
				}
			}
			if len(node) != 1 {
				t.Fatalf("ratio validation mutated node: %#v", node)
			}
		})
	}
}

func TestNodeProjectionWithoutHostSelectedRatioRequiresCapability(t *testing.T) {
	projection := NewNodeFieldProjection(nil, nil)
	for _, mode := range []string{"image", "video"} {
		t.Run(mode, func(t *testing.T) {
			node := map[string]any{
				"type": mode,
				"metadata": map[string]any{
					"generationSettings": map[string]any{
						"mode":           mode,
						"modelSelection": map[string]any{"kind": "channel", "channelId": "c", "modelKey": "m"},
					},
				},
			}
			got, err := projection.AspectRatioWrite(node, "32:18")
			if err == nil || err.Error() != "模型能力解析服务不可用" || got != "" {
				t.Fatalf("selected model bypassed capability lookup: %q %v", got, err)
			}
		})
	}
}
