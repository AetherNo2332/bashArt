package appearance

import (
	"net/url"
	"strings"
	"time"
)

type UpdateAnnouncement struct {
	Enabled        bool            `json:"enabled"`
	CurrentVersion string          `json:"currentVersion"`
	Releases       []UpdateRelease `json:"releases"`
}

type UpdateRelease struct {
	ID      string        `json:"id"`
	Version string        `json:"version"`
	Title   string        `json:"title"`
	Date    string        `json:"date"`
	Blocks  []UpdateBlock `json:"blocks"`
}

type UpdateBlock struct {
	ID         string `json:"id"`
	Type       string `json:"type"`
	Text       string `json:"text"`
	ResourceID string `json:"resourceId"`
	Caption    string `json:"caption"`
	Layout     string `json:"layout"`
	MediaURL   string `json:"mediaUrl,omitempty"`
}

// updateNormalizeState 在版本和内容块之间共享唯一性集合与累计大小。
type updateNormalizeState struct {
	seen         map[string]bool
	versions     map[string]bool
	total        int
	currentFound bool
}

func NormalizeUpdateAnnouncement(value UpdateAnnouncement) (UpdateAnnouncement, error) {
	value.CurrentVersion = NormalizeSingleLine(value.CurrentVersion)
	if err := ValidateCopy(value.CurrentVersion, "公告当前版本", 40, value.Enabled); err != nil {
		return value, err
	}
	if len(value.Releases) > 30 {
		return value, badRequest("更新公告最多 30 个版本")
	}
	if value.Enabled && len(value.Releases) == 0 {
		return value, badRequest("开启自定义更新公告前请添加版本和内容")
	}
	state := &updateNormalizeState{seen: map[string]bool{}, versions: map[string]bool{}}
	for i := range value.Releases {
		if err := state.normalizeRelease(&value.Releases[i], value.CurrentVersion); err != nil {
			return value, err
		}
	}
	if state.total > 200000 {
		return value, badRequest("公告内容总大小不能超过 200KB")
	}
	if value.Enabled && !state.currentFound {
		return value, badRequest("公告当前版本必须对应已添加的版本")
	}
	return value, nil
}

func (s *updateNormalizeState) normalizeRelease(r *UpdateRelease, currentVersion string) error {
	r.ID, r.Version = strings.TrimSpace(r.ID), NormalizeSingleLine(r.Version)
	r.Title, r.Date = NormalizeSingleLine(r.Title), strings.TrimSpace(r.Date)
	if r.ID == "" || len(r.ID) > 80 || s.seen[r.ID] {
		return badRequest("公告版本标识无效或重复")
	}
	s.seen[r.ID] = true
	if err := ValidateCopy(r.Version, "公告版本号", 40, true); err != nil {
		return err
	}
	if s.versions[r.Version] {
		return badRequest("公告版本号不能重复")
	}
	s.versions[r.Version] = true
	if r.Version == currentVersion {
		s.currentFound = true
	}
	if err := ValidateCopy(r.Title, "公告标题", 100, false); err != nil {
		return err
	}
	if r.Date != "" {
		if _, err := time.Parse("2006-01-02", r.Date); err != nil {
			return badRequest("公告日期须为 YYYY-MM-DD")
		}
	}
	if len(r.Blocks) == 0 || len(r.Blocks) > 50 {
		return badRequest("每个公告版本须包含 1 至 50 个内容块")
	}
	for j := range r.Blocks {
		if err := s.normalizeBlock(&r.Blocks[j]); err != nil {
			return err
		}
	}
	return nil
}

func (s *updateNormalizeState) normalizeBlock(b *UpdateBlock) error {
	b.ID, b.ResourceID = strings.TrimSpace(b.ID), strings.TrimSpace(b.ResourceID)
	b.Text, b.Caption, b.MediaURL = NormalizeCopy(b.Text), NormalizeSingleLine(b.Caption), ""
	if b.ID == "" || len(b.ID) > 80 || s.seen[b.ID] {
		return badRequest("公告内容块标识无效或重复")
	}
	s.seen[b.ID] = true
	if b.Layout == "" {
		b.Layout = "full"
	}
	if b.Layout != "full" && b.Layout != "half" {
		return badRequest("公告布局须为整行或半行")
	}
	if err := ValidateCopy(b.Text, "公告正文", 10000, b.Type == "text"); err != nil {
		return err
	}
	if err := ValidateCopy(b.Caption, "媒体说明", 200, false); err != nil {
		return err
	}
	if err := normalizeBlockContent(b); err != nil {
		return err
	}
	s.total += len(b.Text) + len(b.Caption)
	return nil
}

func normalizeBlockContent(b *UpdateBlock) error {
	switch b.Type {
	case "text":
		b.ResourceID = ""
	case "image", "video":
		if b.ResourceID == "" || len(b.ResourceID) > 80 {
			return badRequest("请上传公告图片或视频")
		}
		b.Text = ""
	default:
		return badRequest("公告内容块类型无效")
	}
	return nil
}

func UpdateResourceSlot(kind string) string {
	if kind == "video" {
		return AssetUpdateVideo
	}
	return AssetUpdateImage
}

func UpdateReferenced(value UpdateAnnouncement, id string) bool {
	for _, release := range value.Releases {
		for _, block := range release.Blocks {
			if block.ResourceID == id && (block.Type == "image" || block.Type == "video") {
				return true
			}
		}
	}
	return false
}

func PublicUpdateAnnouncement(value UpdateAnnouncement, revision string) UpdateAnnouncement {
	if !value.Enabled {
		return UpdateAnnouncement{Releases: []UpdateRelease{}}
	}
	result := value
	result.Releases = append([]UpdateRelease(nil), value.Releases...)
	for i := range result.Releases {
		result.Releases[i].Blocks = append([]UpdateBlock(nil), value.Releases[i].Blocks...)
		for j := range result.Releases[i].Blocks {
			b := &result.Releases[i].Blocks[j]
			if b.ResourceID != "" {
				b.MediaURL = "/api/public/appearance/updates/" + url.PathEscape(b.ResourceID) + "?v=" + url.QueryEscape(revision)
			}
		}
	}
	return result
}
