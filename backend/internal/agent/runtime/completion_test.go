package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
)

func TestCompletionFingerprintPreservesJSONEncodedStringIdentity(t *testing.T) {
	blockers := []CompletionBlocker{{Kind: "pending_interjection"}, {Kind: "pending_images", Detail: "还有图片批次待处理"}}
	raw, _ := json.Marshal("pending_images\n还有图片批次待处理\npending_interjection\n")
	sum := sha256.Sum256(raw)
	if got, want := CompletionFingerprint(blockers), hex.EncodeToString(sum[:]); got != want {
		t.Fatalf("fingerprint = %s, want %s", got, want)
	}
}

func TestCompletionInterjectionIsSoftUntilOutputIsTruncated(t *testing.T) {
	block := EvaluateCompletion(CompletionFacts{PendingInterjection: true})
	if block.Final || !block.Interjected {
		t.Fatalf("soft block = %#v", block)
	}
	block = BlockTruncatedCompletion(block, true)
	if block.Final || block.Interjected || !CompletionHasBlocker(block, CompletionTruncatedKind) {
		t.Fatalf("truncated block = %#v", block)
	}
	before := len(block.Blockers)
	if got := BlockTruncatedCompletion(block, true); len(got.Blockers) != before {
		t.Fatalf("duplicate truncation blocker: %#v", got)
	}
}

func TestCompletionChangingFingerprintStillExhaustsTotalBudget(t *testing.T) {
	var state CompletionNudgeState
	for _, fingerprint := range []string{"a", "b", "c", "d", "e", "f"} {
		if attempt, exhausted := state.NoteBlocked(fingerprint); attempt != 1 || exhausted {
			t.Fatalf("state = %#v, exhausted=%v", state, exhausted)
		}
	}
	if _, exhausted := state.NoteBlocked("g"); !exhausted {
		t.Fatalf("total budget bypassed: %#v", state)
	}
}
