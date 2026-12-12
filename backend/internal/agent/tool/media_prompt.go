package tool

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"yingce/backend/internal/kernel"
)

var mediaMention = regexp.MustCompile(`@(图片|视频|音频)[0-9]+`)

// MediaMentions returns provider slot mentions in source order, including repeats.
func MediaMentions(prompt string) []string {
	return mediaMention.FindAllString(prompt, -1)
}

// MediaPromptReference contains only the reference facts used by prompt rules.
type MediaPromptReference struct {
	Name                string
	StorageKey          string
	CanvasReferenceKind string
}

// MediaPromptReferences keeps provider slot order within each media kind.
type MediaPromptReferences struct {
	Images []MediaPromptReference
	Videos []MediaPromptReference
	Audios []MediaPromptReference
}

type mediaPromptGroup struct {
	label string
	refs  []MediaPromptReference
}

func (refs MediaPromptReferences) groups() []mediaPromptGroup {
	return []mediaPromptGroup{
		{"图片", refs.Images}, {"视频", refs.Videos}, {"音频", refs.Audios},
	}
}

// MediaComposerPrompt maps provider slot labels to canvas character labels.
// Task submission continues to use the original provider slots.
func MediaComposerPrompt(prompt string, refs MediaPromptReferences) string {
	labels := map[string]string{}
	counts := map[string]int{}
	for _, kind := range refs.groups() {
		for index, ref := range kind.refs {
			if ref.StorageKey == "" {
				continue
			}
			label := kind.label
			if ref.CanvasReferenceKind == "character" {
				label = "角色"
			}
			counts[label]++
			labels[fmt.Sprintf("@%s%d", kind.label, index+1)] = fmt.Sprintf("@%s%d", label, counts[label])
		}
	}
	return mediaMention.ReplaceAllStringFunc(prompt, func(token string) string {
		if label := labels[token]; label != "" {
			return label
		}
		return token
	})
}

// MediaReferencePrompt validates mentions and appends unmentioned stored assets.
// Transient annotation images occupy slots without creating canvas chips.
func MediaReferencePrompt(prompt string, refs MediaPromptReferences) (string, error) {
	type reference struct{ token, title string }
	references := []reference{}
	available := map[string]bool{}
	for _, kind := range refs.groups() {
		for index, ref := range kind.refs {
			token := fmt.Sprintf("@%s%d", kind.label, index+1)
			available[token] = true
			if ref.StorageKey == "" {
				continue
			}
			title := strings.Join(strings.Fields(ref.Name), " ")
			title = strings.ReplaceAll(title, "@", "＠")
			if title == "" {
				title = kind.label + "参考"
			}
			references = append(references, reference{token, title})
		}
	}
	mentioned := map[string]bool{}
	for _, token := range MediaMentions(prompt) {
		if !available[token] {
			return "", kernel.BadAuthRequest(fmt.Sprintf("提示词中的 %s 没有对应的参考素材；请按 referenceNodeIds 中各媒体类型的顺序修正引用", token))
		}
		mentioned[token] = true
	}
	missing := []string{}
	for _, ref := range references {
		if !mentioned[ref.token] {
			missing = append(missing, ref.title+"："+ref.token)
		}
	}
	if len(missing) > 0 {
		prompt += "\n\n【资产参考】\n" + strings.Join(missing, "\n")
	}
	if count := utf8.RuneCountInString(prompt); count > 16000 {
		return "", kernel.BadAuthRequest(fmt.Sprintf("补齐素材引用后的提示词共%d字符，超过16000字符上限；请缩短提示词后重试，不会自动截断", count))
	}
	return prompt, nil
}
