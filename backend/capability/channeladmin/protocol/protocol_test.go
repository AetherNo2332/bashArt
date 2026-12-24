package protocol

import "testing"

func TestAllowlistIsClosedAndOverrideFreezes(t *testing.T) {
	t1, err := New(Deps{})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{
		"chat-completion", "image.openai", "video.ark", "audio.doubao-tts",
		"newapi-chat", "seedance-videos-compatible",
	} {
		if !t1.IsSupported(id) {
			t.Fatalf("registry id %q rejected", id)
		}
	}
	for _, bad := range []string{"", " ", "p", "custom://evil", "chat-completion;drop", "CHAT-COMPLETION"} {
		if t1.IsSupported(bad) {
			t.Fatalf("arbitrary protocol %q accepted", bad)
		}
	}

	ids := []string{"only-this"}
	t2, err := New(Deps{IDs: ids})
	if err != nil {
		t.Fatal(err)
	}
	ids[0] = "mutated"
	if !t2.IsSupported("only-this") || t2.IsSupported("mutated") || t2.IsSupported("chat-completion") {
		t.Fatal("override set was not frozen or leaked the default set")
	}
	var nilT *T
	if nilT.IsSupported("chat-completion") {
		t.Fatal("nil allowlist must fail closed")
	}
}
