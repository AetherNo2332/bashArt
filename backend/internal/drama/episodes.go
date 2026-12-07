package drama

import (
	"fmt"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// Chapter grouping is the "chapter" episode mode: every perEpisode consecutive
// chapters become one episode, appended after the existing ones. Gaps (chapters
// not yet produced) never merge into the same episode.
//
// GroupChapterEpisodes builds episodes from consecutive chapters, numbering from
// startNumber. A merged episode over EpisodeSourceRunes is rejected because the
// script prompt would lose plot. The ID generator is injected so the rule stays
// free of global identity state.
func GroupChapterEpisodes(projectID string, startNumber int, chapters []model.ProjectUnit, perEpisode int, format string, now time.Time, newID func() string) ([]model.DramaEpisode, error) {
	if newID == nil {
		return nil, &ValidationError{Message: "缺少集 ID 生成器"}
	}
	perEpisode = max(1, min(MaxChaptersPerEpisode, perEpisode))
	episodes := make([]model.DramaEpisode, 0, (len(chapters)+perEpisode-1)/perEpisode)
	for start := 0; start < len(chapters); {
		end := start + 1
		for end < len(chapters) && end-start < perEpisode && chapters[end].Position == chapters[end-1].Position+1 {
			end++
		}
		group := chapters[start:end]
		start = end
		if len(group) == 1 {
			episodes = append(episodes, chapterEpisode(projectID, startNumber+len(episodes), group[0], format, now, newID))
			continue
		}
		ids, runes := make([]string, 0, len(group)), 0
		for _, chapter := range group {
			ids = append(ids, chapter.ID)
			runes += chapter.WordCount
		}
		first, last := group[0].Position+1, group[len(group)-1].Position+1
		if runes > EpisodeSourceRunes {
			return nil, &ValidationError{Message: fmt.Sprintf("第 %d–%d 章合计 %d 字，每集原文不超过 %d 字，请减少每集章数", first, last, runes, EpisodeSourceRunes)}
		}
		title := kernel.TruncateRunes(group[0].Title, 40) + fmt.Sprintf(" 等 %d 章", len(group))
		episodes = append(episodes, model.DramaEpisode{ID: newID(), ProjectID: projectID, Number: startNumber + len(episodes), Title: kernel.TruncateRunes(title, 60), ChapterIDsJSON: EncodeStringList(ids), SourceFormat: format, Stage: model.DramaEpisodeQueued, Revision: 1, CreatedAt: now, UpdatedAt: now})
	}
	return episodes, nil
}

// chapterEpisode turns one chapter's source text into one episode. Synopsis,
// hook and cliffhanger stay empty and are filled during the script stage.
func chapterEpisode(projectID string, number int, chapter model.ProjectUnit, format string, now time.Time, newID func() string) model.DramaEpisode {
	return model.DramaEpisode{ID: newID(), ProjectID: projectID, Number: number, Title: kernel.TruncateRunes(chapter.Title, 60), ChapterIDsJSON: EncodeStringList([]string{chapter.ID}), SourceFormat: format, Stage: model.DramaEpisodeQueued, Revision: 1, CreatedAt: now, UpdatedAt: now}
}
