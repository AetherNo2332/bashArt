package providercatalog

import (
	"strings"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func NormalizeChannelModelTags(input []model.ChannelModelTag) ([]model.ChannelModelTag, error) {
	if len(input) > 5 {
		return nil, kernel.BadAuthRequest("每个模型最多配置 5 个标签")
	}
	tags := make([]model.ChannelModelTag, 0, len(input))
	seen := make(map[string]bool)
	for _, tag := range input {
		tag.Text = strings.TrimSpace(tag.Text)
		if len([]rune(tag.Text)) == 0 || len([]rune(tag.Text)) > 12 {
			return nil, kernel.BadAuthRequest("标签文字须为 1–12 字")
		}
		if seen[tag.Text] {
			return nil, kernel.BadAuthRequest("标签文字不能重复")
		}
		switch tag.Color {
		case "purple", "blue", "green", "gold", "orange", "pink":
		default:
			return nil, kernel.BadAuthRequest("请选择有效的标签颜色")
		}
		seen[tag.Text] = true
		tags = append(tags, tag)
	}
	return tags, nil
}
