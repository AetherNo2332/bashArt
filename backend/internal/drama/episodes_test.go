package drama

import (
	"strconv"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func chapterFixtures() []model.ProjectUnit {
	return []model.ProjectUnit{
		{ID: "ch1", Title: "第一章", Position: 0, WordCount: 1000},
		{ID: "ch2", Title: "第二章", Position: 1, WordCount: 1200},
		{ID: "ch3", Title: "第三章", Position: 2, WordCount: 900},
	}
}

func testIDs() func() string {
	next := 0
	return func() string {
		next++
		return "id-" + strconv.Itoa(next)
	}
}

func TestGroupChapterEpisodes(t *testing.T) {
	now := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	episodes, err := GroupChapterEpisodes("p1", 1, chapterFixtures(), 2, model.DramaSourceNovel, now, testIDs())
	if err != nil {
		t.Fatalf("group: %v", err)
	}
	if len(episodes) != 2 {
		t.Fatalf("episodes = %d, want 2", len(episodes))
	}
	if episodes[0].Number != 1 || episodes[1].Number != 2 {
		t.Fatalf("numbers = %d,%d", episodes[0].Number, episodes[1].Number)
	}
	if got := DecodeStringList(episodes[0].ChapterIDsJSON); len(got) != 2 || got[0] != "ch1" || got[1] != "ch2" {
		t.Fatalf("first chapter ids = %v", got)
	}
	if episodes[0].Title != "第一章 等 2 章" {
		t.Fatalf("first title = %q", episodes[0].Title)
	}
	if got := DecodeStringList(episodes[1].ChapterIDsJSON); len(got) != 1 || got[0] != "ch3" {
		t.Fatalf("second chapter ids = %v", got)
	}
	if episodes[1].Title != "第三章" {
		t.Fatalf("second title = %q", episodes[1].Title)
	}
	if episodes[0].Stage != model.DramaEpisodeQueued || episodes[0].Revision != 1 {
		t.Fatalf("episode row = %+v", episodes[0])
	}
	if !episodes[0].CreatedAt.Equal(now) {
		t.Fatalf("created at = %v", episodes[0].CreatedAt)
	}
}

func TestGroupChapterEpisodesKeepsGaps(t *testing.T) {
	chapters := []model.ProjectUnit{
		{ID: "ch1", Title: "一", Position: 0, WordCount: 1000},
		{ID: "ch3", Title: "三", Position: 2, WordCount: 1000},
	}
	episodes, err := GroupChapterEpisodes("p1", 1, chapters, 4, model.DramaSourceNovel, time.Now(), testIDs())
	if err != nil {
		t.Fatalf("group: %v", err)
	}
	if len(episodes) != 2 {
		t.Fatalf("gapped chapters must not merge, got %d episodes", len(episodes))
	}
}

func TestGroupChapterEpisodesRejectsOversizedEpisode(t *testing.T) {
	chapters := []model.ProjectUnit{
		{ID: "ch1", Title: "一", Position: 0, WordCount: EpisodeSourceRunes},
		{ID: "ch2", Title: "二", Position: 1, WordCount: 1},
	}
	if _, err := GroupChapterEpisodes("p1", 1, chapters, 2, model.DramaSourceNovel, time.Now(), testIDs()); err == nil {
		t.Fatal("oversized merged episode must fail")
	} else if _, ok := err.(*ValidationError); !ok {
		t.Fatalf("error type = %T, want *ValidationError", err)
	}
}

func TestGroupChapterEpisodesClampsPerEpisode(t *testing.T) {
	episodes, err := GroupChapterEpisodes("p1", 1, chapterFixtures(), 0, model.DramaSourceNovel, time.Now(), testIDs())
	if err != nil {
		t.Fatalf("group: %v", err)
	}
	if len(episodes) != 3 {
		t.Fatalf("per-episode 0 must fall back to 1, got %d episodes", len(episodes))
	}
	if _, err := GroupChapterEpisodes("p1", 1, chapterFixtures(), 2, model.DramaSourceNovel, time.Now(), nil); err == nil {
		t.Fatal("missing id generator must fail")
	}
}
