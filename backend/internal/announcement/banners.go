package announcement

import (
	"errors"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type CreateBannerAnnouncementRequest struct {
	Title string `json:"title"`
	// TitleRuns 是标题的样式分段；非空时 Title 由分段文本拼接得出，请求里的 Title 只作兼容兜底。
	TitleRuns []model.BannerTitleRun `json:"titleRuns"`
	// NoticeType 通知类型，决定通知条底色；空值按默认类型（公告）处理。
	// 图标素材（emoji）内嵌在 TitleRuns 的文本里，不单独存字段。
	NoticeType string     `json:"noticeType"`
	Link       string     `json:"link"`
	Status     string     `json:"status"` // "active" | "disabled"
	SortOrder  int        `json:"sortOrder"`
	StartsAt   *time.Time `json:"startsAt"`
	EndsAt     *time.Time `json:"endsAt"`
}

type UpdateBannerAnnouncementRequest = CreateBannerAnnouncementRequest

type BannerAnnouncementPage struct {
	Banners []model.BannerAnnouncement `json:"banners"`
	Total   int64                      `json:"total"`
	Page    int                        `json:"page"`
	Limit   int                        `json:"pageSize"`
}

func (s *Service) ActiveBannerAnnouncements() ([]model.BannerAnnouncement, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	banners, err := s.store.ActiveBannerAnnouncements(time.Now())
	if err != nil {
		return nil, err
	}
	if banners == nil {
		banners = []model.BannerAnnouncement{}
	}
	return banners, nil
}

func (s *Service) AdminBannerAnnouncementPage(actor *model.User, query ListQuery) (*BannerAnnouncementPage, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	page, limit := normalizeAdminPage(query.Page, query.Limit)
	banners, total, err := s.store.AdminBannerAnnouncements(query.Keyword, query.Status, limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	if banners == nil {
		banners = []model.BannerAnnouncement{}
	}
	return &BannerAnnouncementPage{Banners: banners, Total: total, Page: page, Limit: limit}, nil
}

func (s *Service) CreateBannerAnnouncement(actor *model.User, req CreateBannerAnnouncementRequest) (*model.BannerAnnouncement, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	title, titleRuns, err := normalizeBannerTitle(req.Title, req.TitleRuns)
	if err != nil {
		return nil, err
	}
	link, err := normalizeBannerLink(req.Link)
	if err != nil {
		return nil, err
	}
	noticeType, err := normalizeBannerNoticeType(req.NoticeType)
	if err != nil {
		return nil, err
	}
	status := strings.TrimSpace(req.Status)
	if status != "active" && status != "disabled" {
		return nil, kernel.BadAuthRequest("通知状态无效，仅支持 active 或 disabled")
	}
	if req.StartsAt != nil && req.EndsAt != nil && req.EndsAt.Before(*req.StartsAt) {
		return nil, kernel.BadAuthRequest("有效期结束时间不能早于开始时间")
	}
	now := time.Now()
	banner := &model.BannerAnnouncement{
		ID:         kernel.NewID(),
		Title:      title,
		TitleRuns:  titleRuns,
		NoticeType: noticeType,
		Link:       link,
		Status:     status,
		SortOrder:  req.SortOrder,
		StartsAt:   req.StartsAt,
		EndsAt:     req.EndsAt,
		CreatedBy:  actor.ID,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := s.store.CreateBannerAnnouncement(banner); err != nil {
		return nil, err
	}
	return banner, nil
}

func (s *Service) UpdateBannerAnnouncement(actor *model.User, id string, req UpdateBannerAnnouncementRequest) (*model.BannerAnnouncement, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	banner, err := s.store.BannerAnnouncement(strings.TrimSpace(id))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, kernel.BadAuthRequest("常驻通知不存在")
		}
		return nil, err
	}
	title, titleRuns, err := normalizeBannerTitle(req.Title, req.TitleRuns)
	if err != nil {
		return nil, err
	}
	link, err := normalizeBannerLink(req.Link)
	if err != nil {
		return nil, err
	}
	noticeType, err := normalizeBannerNoticeType(req.NoticeType)
	if err != nil {
		return nil, err
	}
	status := strings.TrimSpace(req.Status)
	if status != "active" && status != "disabled" {
		return nil, kernel.BadAuthRequest("通知状态无效，仅支持 active 或 disabled")
	}
	if req.StartsAt != nil && req.EndsAt != nil && req.EndsAt.Before(*req.StartsAt) {
		return nil, kernel.BadAuthRequest("有效期结束时间不能早于开始时间")
	}
	banner.Title = title
	banner.TitleRuns = titleRuns
	banner.NoticeType = noticeType
	banner.Link = link
	banner.Status = status
	banner.SortOrder = req.SortOrder
	banner.StartsAt = req.StartsAt
	banner.EndsAt = req.EndsAt
	banner.UpdatedAt = time.Now()

	if err := s.store.UpdateBannerAnnouncement(banner); err != nil {
		return nil, err
	}
	return banner, nil
}

func (s *Service) DeleteBannerAnnouncement(actor *model.User, id string) error {
	if err := s.requireAdmin(actor); err != nil {
		return err
	}
	_, err := s.store.BannerAnnouncement(strings.TrimSpace(id))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return kernel.BadAuthRequest("常驻通知不存在")
		}
		return err
	}
	return s.store.DeleteBannerAnnouncement(strings.TrimSpace(id))
}
