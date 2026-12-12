package announcement

import (
	"errors"
	"fmt"
	"log"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Service) UploadAnnouncementImage(actor *model.User, header *multipart.FileHeader) (*model.Resource, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	if err := validateAnnouncementImageUpload(header); err != nil {
		return nil, err
	}
	resource, err := s.upload(actor.ID, header, "image")
	if err != nil {
		return nil, err
	}
	draft := &model.AnnouncementImageDraft{ResourceID: resource.ID, UserID: actor.ID, CreatedAt: time.Now()}
	if err := s.store.CreateAnnouncementImageDraft(draft); err != nil {
		cleanupErr := s.deleteFreshAnnouncementImageResource(resource)
		if cleanupErr != nil {
			return nil, errors.Join(err, fmt.Errorf("清理未登记的公告配图失败：%w", cleanupErr))
		}
		return nil, err
	}
	resource.PublicURL = ""
	return resource, nil
}

func (s *Service) DiscardAnnouncementImage(actor *model.User, resourceID string) error {
	if err := s.requireAdmin(actor); err != nil {
		return err
	}
	return s.discardAnnouncementImageDraft(actor.ID, resourceID)
}

func (s *Service) OpenAnnouncementImage(actor *model.User, announcementID string, rangeHeader string) (*assets.ResourceStream, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if actor == nil {
		return nil, kernel.Unauthorized("请先登录")
	}
	announcement, err := s.store.Announcement(strings.TrimSpace(announcementID))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, kernel.NotFound("公告不存在")
		}
		return nil, err
	}
	if actor.Role != model.UserRoleAdmin && announcement.Status != model.AnnouncementStatusActive {
		return nil, kernel.Forbidden("公告不可访问")
	}
	if announcement.ImageResourceID == "" {
		return nil, kernel.NotFound("公告配图不存在")
	}
	resource, err := s.store.Resource(announcement.ImageResourceID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, kernel.NotFound("公告配图不存在")
		}
		return nil, err
	}
	if resource.Kind != "image" || resource.Status != model.ResourceStatusReady {
		return nil, kernel.BadAuthRequest("公告配图资源不可用")
	}
	if s.deps.OpenRange == nil {
		return nil, kernel.NewAppError(503, "公告配图读取不可用")
	}
	return s.deps.OpenRange(resource.UserID, resource, rangeHeader)
}

func (s *Service) PrepareAnnouncementImageDelivery(actor *model.User, announcementID string, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if actor == nil {
		return nil, kernel.Unauthorized("请先登录")
	}
	announcement, err := s.store.Announcement(strings.TrimSpace(announcementID))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, kernel.NotFound("公告不存在")
		}
		return nil, err
	}
	if actor.Role != model.UserRoleAdmin && announcement.Status != model.AnnouncementStatusActive {
		return nil, kernel.Forbidden("公告不可访问")
	}
	if announcement.ImageResourceID == "" {
		return nil, kernel.NotFound("公告配图不存在")
	}
	resource, err := s.store.Resource(announcement.ImageResourceID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, kernel.NotFound("公告配图不存在")
		}
		return nil, err
	}
	if resource.Kind != "image" || resource.Status != model.ResourceStatusReady {
		return nil, kernel.BadAuthRequest("公告配图资源不可用")
	}
	if options.Purpose == "" {
		options.Purpose = assets.PurposeDisplay
	}
	if s.deps.PrepareDelivery == nil {
		return nil, kernel.NewAppError(503, "公告配图投递不可用")
	}
	return s.deps.PrepareDelivery(resource.UserID, resource, options, rangeHeader)
}

func (s *Service) CleanupStaleAnnouncementImageDrafts() {
	if err := s.ready(); err != nil {
		log.Printf("announcement cleanup unavailable: %v", err)
		return
	}
	for {
		drafts, err := s.store.StaleAnnouncementImageDrafts(time.Now().Add(-announcementImageDraftTTL), 50)
		if err != nil {
			log.Printf("announcement image draft cleanup query failed: %v", err)
			return
		}
		if len(drafts) == 0 {
			return
		}
		cleaned := 0
		for _, draft := range drafts {
			if err := s.discardAnnouncementImageDraft(draft.UserID, draft.ResourceID); err != nil {
				log.Printf("announcement image draft cleanup failed for %s: %v", draft.ResourceID, err)
				continue
			}
			cleaned++
		}
		if len(drafts) < 50 || cleaned == 0 {
			return
		}
	}
}

func (s *Service) discardAnnouncementImageDraft(userID string, resourceID string) error {
	resourceID = strings.TrimSpace(resourceID)
	if resourceID == "" || len(resourceID) > 64 {
		return kernel.BadAuthRequest("公告配图资源 ID 无效")
	}
	release, lockErr := s.lockImages()
	if lockErr != nil {
		return lockErr
	}
	defer release()
	if _, err := s.store.AnnouncementImageDraftForUser(userID, resourceID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return kernel.NotFound("公告配图草稿不存在")
		}
		return err
	}
	resource, err := s.store.ResourceForUser(userID, resourceID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			if deleteErr := s.store.DeleteAnnouncementImageDraft(userID, resourceID); deleteErr != nil {
				return errors.Join(err, fmt.Errorf("清理失效公告配图草稿失败：%w", deleteErr))
			}
			return nil
		}
		return err
	}
	if err := s.EnsureResourceHasNoBusinessReferences(resource, assets.DirectReference{Kind: "公告草稿", ID: resource.ID}); err != nil {
		return err
	}
	sharedCount, err := s.store.ResourceStorageReferenceCount(resource, []string{resource.ID})
	if err != nil {
		return err
	}
	var deletionJob *model.ResourceDeletionJob
	if sharedCount == 0 {
		jobs := s.deps.DeletionJobs(resource)
		if len(jobs) != 1 {
			return errors.New("无法创建公告配图删除任务")
		}
		deletionJob = &jobs[0]
	}
	if err := s.store.DiscardAnnouncementImageDraft(userID, resource, deletionJob); err != nil {
		if errors.Is(err, ErrImageReferenced) {
			return kernel.BadAuthRequest("公告配图已经发布，不能按草稿删除")
		}
		return err
	}
	return nil
}

func (s *Service) EnsureResourceHasNoBusinessReferences(resource *model.Resource, ignoredDirect ...assets.DirectReference) error {
	if err := s.ready(); err != nil {
		return err
	}
	if resource == nil {
		return kernel.NotFound("资源不存在")
	}
	snapshot, err := s.store.ResourceReferenceSnapshot(resource.UserID, "", []string{resource.ID})
	if err != nil {
		return err
	}
	hasBlocking := false
DirectLoop:
	for _, direct := range snapshot.Direct {
		for _, ignored := range ignoredDirect {
			if direct.Kind == ignored.Kind && direct.ID == ignored.ID {
				continue DirectLoop
			}
		}
		hasBlocking = true
		break
	}
	if hasBlocking {
		return kernel.BadAuthRequest("公告配图仍被其他业务数据引用，已停止删除")
	}
	resourceIDs := map[string]struct{}{resource.ID: {}}
	for _, document := range snapshot.Documents {
		if assets.DocumentReferences(document.PrimaryJSON, resourceIDs) || assets.DocumentReferences(document.SecondaryJSON, resourceIDs) {
			return kernel.BadAuthRequest("公告配图仍被其他业务数据引用，已停止删除")
		}
	}
	return nil
}

func (s *Service) validateAnnouncementImageDraft(actor *model.User, resourceID string) (string, error) {
	resourceID = strings.TrimSpace(resourceID)
	if resourceID == "" {
		return "", nil
	}
	if len(resourceID) > 64 {
		return "", kernel.BadAuthRequest("公告配图资源 ID 无效")
	}
	if _, err := s.store.AnnouncementImageDraftForUser(actor.ID, resourceID); err != nil {
		return "", kernel.BadAuthRequest("公告配图草稿不存在或不属于当前管理员")
	}
	resource, err := s.store.ResourceForUser(actor.ID, resourceID)
	if err != nil {
		return "", kernel.BadAuthRequest("公告配图资源不存在或不属于当前管理员")
	}
	if resource.Kind != "image" || resource.Status != model.ResourceStatusReady || !strings.HasPrefix(strings.ToLower(resource.MimeType), "image/") {
		return "", kernel.BadAuthRequest("公告配图必须是上传完成的图片")
	}
	return resourceID, nil
}

func validateAnnouncementImageUpload(header *multipart.FileHeader) error {
	if header == nil {
		return kernel.BadAuthRequest("请选择公告配图")
	}
	if header.Size <= 0 || header.Size > AnnouncementImageMaxBytes {
		return kernel.BadAuthRequest("公告配图大小必须在 10MB 以内")
	}
	file, err := header.Open()
	if err != nil {
		return err
	}
	defer file.Close()
	buffer := make([]byte, 512)
	read, err := file.Read(buffer)
	if err != nil && read == 0 {
		return kernel.BadAuthRequest("公告配图内容无法读取")
	}
	if detected := http.DetectContentType(buffer[:read]); !strings.HasPrefix(strings.ToLower(detected), "image/") {
		return kernel.BadAuthRequest("公告配图必须是真实图片文件")
	}
	return nil
}

func (s *Service) deleteFreshAnnouncementImageResource(resource *model.Resource) error {
	if resource == nil {
		return nil
	}
	if err := s.deps.DeleteObject(resource.UserID, resource); err != nil {
		return err
	}
	return s.store.DeleteResource(resource.UserID, resource.ID)
}

func decorateAnnouncement(announcement *model.Announcement) {
	if announcement == nil || strings.TrimSpace(announcement.ImageResourceID) == "" {
		return
	}
	announcement.ImageURL = "/api/announcements/" + announcement.ID + "/image"
}
