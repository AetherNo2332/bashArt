package text

import (
	"context"
	"testing"
)

type fakeReplayStore struct {
	snapshot ReplaySnapshot
	deltas   []ReplayDelta
	after    int64
}

func (s *fakeReplayStore) ReplaySnapshot(context.Context, string, string) (ReplaySnapshot, error) {
	return s.snapshot, nil
}

func (s *fakeReplayStore) ReplayDeltas(_ context.Context, _, _ string, after int64, _ int) ([]ReplayDelta, error) {
	s.after = after
	result := make([]ReplayDelta, 0, len(s.deltas))
	for _, delta := range s.deltas {
		if delta.Sequence > after {
			result = append(result, delta)
		}
	}
	return result, nil
}

func TestIsReplayRequest(t *testing.T) {
	cases := []struct {
		input map[string]any
		want  bool
	}{
		{map[string]any{"replay": true}, true},
		{map[string]any{"replay": "true"}, true},
		{map[string]any{"replay": "TRUE"}, true},
		{map[string]any{"replay": false}, false},
		{map[string]any{"replay": ""}, false},
		{map[string]any{"replay": 1}, false},
		{map[string]any{"mode": "text"}, false},
	}
	for _, tc := range cases {
		if got := IsReplayRequest(tc.input); got != tc.want {
			t.Fatalf("IsReplayRequest(%v) = %v, want %v", tc.input, got, tc.want)
		}
	}
}

func TestLoadReplayProjectsTerminalStateAndCursor(t *testing.T) {
	store := &fakeReplayStore{
		snapshot: ReplaySnapshot{Status: "succeeded", Stage: "done", Progress: 100, TextDraft: "草稿", ResultJSON: `{"mode":"text","text":"最终"}`},
		deltas: []ReplayDelta{
			{ID: "1", UserID: "u", TaskID: "t", Sequence: 1, Content: "a"},
			{ID: "2", UserID: "u", TaskID: "t", Sequence: 2, Content: "b"},
		},
	}
	result, err := LoadReplay(context.Background(), store, "u", "t", 1)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Complete || result.FinalText != "最终" || result.TextDraft != "草稿" || result.Progress != 100 {
		t.Fatalf("replay = %#v", result)
	}
	if store.after != 1 || len(result.Deltas) != 1 || result.Deltas[0].Sequence != 2 {
		t.Fatalf("cursor = %d, deltas = %#v", store.after, result.Deltas)
	}

	store.snapshot = ReplaySnapshot{Status: "running", Stage: "generating"}
	result, err = LoadReplay(context.Background(), store, "u", "t", 0)
	if err != nil {
		t.Fatal(err)
	}
	if result.Complete || result.FinalText != "" {
		t.Fatalf("running replay = %#v", result)
	}
}

func TestEstimateReplayBytesCountsEveryField(t *testing.T) {
	small := &ReplayResult{}
	large := &ReplayResult{
		Deltas:    []ReplayDelta{{ID: "id", UserID: "user", TaskID: "task", Content: "content"}},
		TextDraft: "draft", FinalText: "final", Error: "error", Stage: "stage",
	}
	if EstimateReplayBytes(nil) != 0 || EstimateReplayBytes(small) == 0 {
		t.Fatal("byte estimate must be positive")
	}
	if EstimateReplayBytes(large) <= EstimateReplayBytes(small) {
		t.Fatal("larger replay must estimate larger")
	}
}

func TestReplayCacheKeySeparatesUsersAndCursors(t *testing.T) {
	first := ReplayCacheKey{UserID: "a", TaskID: "t", After: 0}
	if first == (ReplayCacheKey{UserID: "b", TaskID: "t", After: 0}) {
		t.Fatal("cache key must include user")
	}
	if first == (ReplayCacheKey{UserID: "a", TaskID: "t", After: 1}) {
		t.Fatal("cache key must include cursor")
	}
}
