package refs

import (
	"encoding/json"
	"errors"
	"testing"

	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/node"
	"bashart/backend/modules/canvas/slot"
)

func mustPath(nodeType, key string) string {
	f, ok := node.FieldOf(nodeType, key)
	if !ok {
		panic("field " + nodeType + "/" + key + " not declared")
	}
	return f.Path
}

func raw(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// baseSnapshot builds: image target (id "img") + image source "src" with one output + text node "txt" + text+literal slots.
func baseSnapshot() api.Snapshot {
	targetRefsPath := mustPath("image", node.KeyReferences)
	return api.Snapshot{
		Canvas: api.CanvasRecord{ID: "c1", OwnerScope: "u1", Revision: 3},
		Nodes: []api.NodeRecord{
			{ID: "img", Type: "image", Version: 2},
			{ID: "src", Type: "image", Version: 2},
			{ID: "txt", Type: "text", Version: 1},
			{ID: "gone", Type: "image", Version: 1, Deleted: true},
		},
		Fields: []api.FieldRecord{
			{NodeID: "src", Path: mustPath("image", node.KeyCurrentOutputID), Value: raw("out-1"), Version: 4},
			{NodeID: "src", Path: mustPath("image", node.KeyOutputs), Value: raw([]map[string]any{
				{"id": "out-1", "assetId": "asset-1", "version": 2, "url": "https://cdn.example/asset-1.png", "kind": "image"},
			}), Version: 3},
			{NodeID: "txt", Path: mustPath("text", node.KeyContent), Value: raw("赛博朋克城市"), Version: 1},
			{NodeID: "img", Path: mustPath("image", node.KeyPrompt), Value: raw("一只猫 @参考图 1 @台词"), Version: 1},
			{NodeID: "img", Path: targetRefsPath, Version: 5, Value: raw(map[string]any{
				"slot-a": map[string]any{"kind": "media.image", "label": "参考图 1", "role": "style",
					"source": map[string]any{"type": "node", "nodeId": "src"}},
				"slot-b": map[string]any{"kind": "text", "label": "台词",
					"source": map[string]any{"type": "node", "nodeId": "txt"}},
			})},
		},
	}
}

func TestResolveOrdersAndExpands(t *testing.T) {
	snap := baseSnapshot()
	res, err := Resolve(snap, "img")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(res.Refs) != 2 {
		t.Fatalf("refs = %+v, want 2", res.Refs)
	}
	// role "" rank 0 first (text ref), style rank 40 second (image ref).
	if res.Refs[0].Index != 1 || res.Refs[0].Kind != "text" || res.Refs[0].Label != "台词" || res.Refs[0].Media.Text != "赛博朋克城市" {
		t.Fatalf("refs[0] = %+v", res.Refs[0])
	}
	if res.Refs[1].Index != 2 || res.Refs[1].Kind != "image" || res.Refs[1].Role != "style" || res.Refs[1].Label != "参考图 1" ||
		res.Refs[1].Media.AssetID != "asset-1" || res.Refs[1].Media.Version != 2 || res.Refs[1].Media.URL == "" {
		t.Fatalf("refs[1] = %+v", res.Refs[1])
	}
	if res.Text != "一只猫 [参考图 1] [台词]" {
		t.Fatalf("text = %q", res.Text)
	}
	// parts: text, ref(2), text, ref(1)
	if len(res.Parts) != 4 || res.Parts[1].Kind != "ref" || res.Parts[1].RefIndex != 2 || res.Parts[3].RefIndex != 1 {
		t.Fatalf("parts = %+v", res.Parts)
	}
	// Determinism: same snapshot resolves identically.
	again, err := Resolve(snap, "img")
	if err != nil {
		t.Fatalf("Resolve again: %v", err)
	}
	if again.Refs[0] != res.Refs[0] || again.Refs[1] != res.Refs[1] || again.Text != res.Text {
		t.Fatalf("non deterministic: %+v vs %+v", again, res)
	}
}

func TestResolveStaleAndInvalid(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(*api.Snapshot)
		reason  api.Reason
		subcode string
	}{
		{
			name: "deleted source node",
			mutate: func(s *api.Snapshot) {
				for i, n := range s.Nodes {
					if n.ID == "src" {
						s.Nodes[i].Deleted = true
					}
				}
			},
			reason: api.ReasonConflict, subcode: api.SubcodeStaleBinding,
		},
		{
			name: "source without current output",
			mutate: func(s *api.Snapshot) {
				out := s.Fields[:0]
				for _, f := range s.Fields {
					if f.NodeID == "src" && f.Path == mustPath("image", node.KeyCurrentOutputID) {
						continue
					}
					out = append(out, f)
				}
				s.Fields = out
			},
			reason: api.ReasonConflict, subcode: api.SubcodeStaleBinding,
		},
		{
			name: "asset source fail-closed",
			mutate: func(s *api.Snapshot) {
				for i, f := range s.Fields {
					if f.NodeID == "img" && f.Path == mustPath("image", node.KeyReferences) {
						s.Fields[i].Value = raw(map[string]any{
							"slot-a": map[string]any{"kind": "media.image", "label": "参考图 1", "role": "style",
								"source": map[string]any{"type": "asset", "assetId": "asset-9", "assetVersion": 1}},
						})
					}
				}
			},
			reason: api.ReasonConflict, subcode: api.SubcodeStaleBinding,
		},
		{
			name: "unresolved mention",
			mutate: func(s *api.Snapshot) {
				for i, f := range s.Fields {
					if f.NodeID == "img" && f.Path == mustPath("image", node.KeyPrompt) {
						s.Fields[i].Value = raw("一只猫 @不存在")
					}
				}
			},
			reason: api.ReasonInvalidCommand, subcode: api.SubcodeMentionUnresolved,
		},
		{
			name: "literal on non-text kind",
			mutate: func(s *api.Snapshot) {
				for i, f := range s.Fields {
					if f.NodeID == "img" && f.Path == mustPath("image", node.KeyReferences) {
						s.Fields[i].Value = raw(map[string]any{
							"slot-a": map[string]any{"kind": "media.image", "label": "参考图 1",
								"source": map[string]any{"type": "literal", "literal": "x"}},
						})
					}
				}
				for i, f := range s.Fields {
					if f.NodeID == "img" && f.Path == mustPath("image", node.KeyPrompt) {
						s.Fields[i].Value = raw("no mention")
					}
				}
			},
			reason: api.ReasonInvalidCommand, subcode: api.SubcodeInvalidReference,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap := baseSnapshot()
			tc.mutate(&snap)
			_, err := Resolve(snap, "img")
			if err == nil {
				t.Fatalf("Resolve succeeded, want %s/%s", tc.reason, tc.subcode)
			}
			if got := api.ReasonOf(err); got != tc.reason {
				t.Fatalf("reason = %q, want %q (%v)", got, tc.reason, err)
			}
			if got := api.SubcodeOf(err); got != tc.subcode {
				t.Fatalf("subcode = %q, want %q (%v)", got, tc.subcode, err)
			}
		})
	}
}

func TestResolveMissingTargetIsEntityDeleted(t *testing.T) {
	_, err := Resolve(baseSnapshot(), "nope")
	if !errors.Is(err, api.ErrEntityDeleted) {
		t.Fatalf("err = %v, want entity_deleted", err)
	}
}

func TestResolveDedupesSameSourceRoleButKeepsDifferentRole(t *testing.T) {
	snap := baseSnapshot()
	for i, f := range snap.Fields {
		if f.NodeID == "img" && f.Path == mustPath("image", node.KeyReferences) {
			snap.Fields[i].Value = raw(map[string]any{
				"slot-a": map[string]any{"kind": "media.image", "label": "A", "role": "style",
					"source": map[string]any{"type": "node", "nodeId": "src"}},
				"slot-b": map[string]any{"kind": "media.image", "label": "B", "role": "style",
					"source": map[string]any{"type": "node", "nodeId": "src"}},
				"slot-c": map[string]any{"kind": "media.image", "label": "C", "role": "first_frame",
					"source": map[string]any{"type": "node", "nodeId": "src"}},
			})
		}
		if f.NodeID == "img" && f.Path == mustPath("image", node.KeyPrompt) {
			snap.Fields[i].Value = raw("no mention")
		}
	}
	res, err := Resolve(snap, "img")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(res.Refs) != 2 {
		t.Fatalf("refs = %+v, want 2 (style deduped, first_frame kept)", res.Refs)
	}
	if res.Refs[0].Role != "first_frame" || res.Refs[1].Role != "style" {
		t.Fatalf("order/roles = %+v", res.Refs)
	}
	for i, r := range res.Refs {
		if r.Index != i+1 {
			t.Fatalf("refs[%d].Index = %d, want %d", i, r.Index, i+1)
		}
	}
}

func TestParseMentionsLongestMatchAndIDFallback(t *testing.T) {
	slots := map[string]slot.Slot{
		"s1": {Kind: "media.image", Label: "参考图", Source: slot.Source{Type: slot.SourceNode, NodeID: "a"}},
		"s2": {Kind: "media.image", Label: "参考图 1", Source: slot.Source{Type: slot.SourceNode, NodeID: "b"}},
		"s3": {Kind: "text", Source: slot.Source{Type: slot.SourceLiteral, Literal: "x"}},
	}
	mentions, err := ParseMentions("用 @参考图 1 和 @参考图，再 @s3", slots)
	if err != nil {
		t.Fatalf("ParseMentions: %v", err)
	}
	want := []struct{ id, display string }{{"s2", "参考图 1"}, {"s1", "参考图"}, {"s3", "s3"}}
	if len(mentions) != len(want) {
		t.Fatalf("mentions = %+v, want %d", mentions, len(want))
	}
	for i, w := range want {
		if mentions[i].SlotID != w.id || mentions[i].Display != w.display {
			t.Fatalf("mentions[%d] = %+v, want id=%s display=%s", i, mentions[i], w.id, w.display)
		}
	}
	if _, err := ParseMentions("用 @不存在 的槽位", slots); err == nil || api.SubcodeOf(err) != api.SubcodeMentionUnresolved {
		t.Fatalf("unresolved mention err = %v, want mention_unresolved", err)
	}
	if _, err := ParseMentions("没有提及", slots); err != nil {
		t.Fatalf("no mention should pass: %v", err)
	}
}
