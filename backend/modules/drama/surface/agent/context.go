package agent

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	agentcontextapi "bashart/backend/capability/agentcontext/api"
	"bashart/backend/modules/drama/api"
)

// ContextProviderName is the S4 agentcontext provider name of Drama.
const ContextProviderName = "drama.episode.context"

// ContextProvider implements capability/agentcontext/api.Provider over the
// Drama read-only episode context. Fetch is retryable and side-effect free: it
// only calls EpisodeContext, which authorizes the caller on every attempt, so a
// restored session re-checks the current permission. Suggestions never write a
// script, confirm or submit generation.
type ContextProvider struct {
	reader Reader
}

// NewContextProvider validates the provider dependency.
func NewContextProvider(reader Reader) (*ContextProvider, error) {
	if reader == nil {
		return nil, fmt.Errorf("%w: drama agent reader is required", api.ErrInvalid)
	}
	return &ContextProvider{reader: reader}, nil
}

// Name is the unique provider name.
func (p *ContextProvider) Name() string { return ContextProviderName }

// Requirement is optional: missing context never blocks the agent step.
func (p *ContextProvider) Requirement() agentcontextapi.Requirement {
	return agentcontextapi.Optional
}

// Fetch returns one bounded read-only fragment for the selected drama episode.
// The episode is located from the server-side scope first and the turn
// selections only as locators; both work and episode ids must be present, the
// reader authorization still decides access. Without a complete episode
// locator no fragment is produced.
func (p *ContextProvider) Fetch(ctx context.Context, turn agentcontextapi.Turn) ([]agentcontextapi.Fragment, error) {
	if strings.TrimSpace(turn.OwnerUserID) == "" {
		return nil, fmt.Errorf("%w: an authenticated owner is required for drama context", api.ErrInvalid)
	}
	workID, episodeID, ok := episodeFromTurn(turn)
	if !ok {
		return nil, nil
	}
	caller := api.Caller{UserID: turn.OwnerUserID}
	view, err := p.reader.EpisodeContext(ctx, caller, workID, episodeID)
	if err != nil {
		return nil, err
	}
	text := episodeContextText(view)
	return []agentcontextapi.Fragment{{
		ID:       "drama.episode." + view.Episode.ID,
		Key:      fmt.Sprintf("drama.episode:%s:%s:%s:%s", view.Episode.ID, view.Episode.Stage, view.Episode.PromptFingerprint, view.Episode.ConfirmedFingerprint),
		Provider: ContextProviderName,
		Title:    fmt.Sprintf("短剧分集 第%d集 %s", view.Episode.Index, view.Episode.Title),
		Text:     text,
		Tokens:   utf8.RuneCountInString(text),
	}}, nil
}

// episodeFromTurn resolves the drama work and episode locators. The scope may
// directly be a work (type drama/drama_work) or an episode (drama_episode); a
// selection fills the missing locator. Selection values never grant access.
func episodeFromTurn(turn agentcontextapi.Turn) (string, string, bool) {
	workID, episodeID := "", ""
	scopeID := strings.TrimSpace(turn.Scope.ID)
	switch strings.ToLower(strings.TrimSpace(turn.Scope.Type)) {
	case "drama", "drama_work":
		workID = scopeID
	case "drama_episode", "episode":
		episodeID = scopeID
	}
	for _, sel := range turn.Selections {
		kind := strings.ToLower(strings.TrimSpace(sel.Kind))
		value := strings.TrimSpace(sel.Ref)
		if value == "" {
			value = strings.TrimSpace(sel.ID)
		}
		if value == "" {
			continue
		}
		switch kind {
		case "drama", "drama_work", "work":
			if workID == "" {
				workID = value
			}
		case "drama_episode", "episode":
			if episodeID == "" {
				episodeID = value
			}
		}
	}
	if workID == "" || episodeID == "" {
		return "", "", false
	}
	return workID, episodeID, true
}

// episodeContextText renders a bounded read-only summary of the episode,
// its shots, current cuts and prompt coverage. Prompt bodies are not copied;
// only version identities are listed.
func episodeContextText(view api.EpisodeContext) string {
	var b strings.Builder
	ep := view.Episode
	fmt.Fprintf(&b, "短剧分集（只读）：work=%s episode=%s 第%d集《%s》\n", view.WorkID, ep.ID, ep.Index, ep.Title)
	fmt.Fprintf(&b, "阶段=%s 状态=%s 章节=%v 字数=%d\n", ep.Stage, ep.Status, ep.ChapterIndexes, ep.CharCount)
	fmt.Fprintf(&b, "提示词指纹=%s 确认指纹=%s 剧本哈希=%s\n", ep.PromptFingerprint, ep.ConfirmedFingerprint, view.ScriptHash)
	currentClips, staleClips, currentFinal, staleFinal := 0, 0, 0, 0
	for _, c := range view.Cuts {
		switch {
		case c.Kind == api.CutClip && c.State == api.CutCurrent:
			currentClips++
		case c.Kind == api.CutClip:
			staleClips++
		case c.Kind == api.CutFinal && c.State == api.CutCurrent:
			currentFinal++
		case c.Kind == api.CutFinal:
			staleFinal++
		}
	}
	fmt.Fprintf(&b, "镜头=%d 当前镜头片段=%d 过期片段=%d 当前成片=%d 过期成片=%d 提示词版本=%d\n",
		len(view.Shots), currentClips, staleClips, currentFinal, staleFinal, len(view.Prompts))
	promptByShot := map[string]api.Version{}
	for _, v := range view.Prompts {
		promptByShot[v.SubjectID] = v
	}
	limit := len(view.Shots)
	if limit > 60 {
		limit = 60
	}
	for _, sh := range view.Shots[:limit] {
		promptState := "无提示词"
		if v, ok := promptByShot[sh.ID]; ok {
			promptState = fmt.Sprintf("prompt v%d", v.Version)
		}
		fmt.Fprintf(&b, "- 镜头 #%d id=%s 段落=%s 时长=%ds 状态=%s %s\n", sh.Index, sh.ID, sh.ParagraphID, sh.DurationSeconds, sh.Status, promptState)
	}
	if len(view.Shots) > limit {
		fmt.Fprintf(&b, "… 其余 %d 个镜头未列出\n", len(view.Shots)-limit)
	}
	b.WriteString("仅建议：不写剧本、不确认、不提交生成。恢复会话仍需重新授权。")
	return b.String()
}
