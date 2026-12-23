package refs

import (
	"testing"

	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/slot"
)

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
