package bootstrap

import (
	"yingce/backend/internal/announcement"
	announcementadapters "yingce/backend/internal/announcement/adapters"
	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/feedback"
	feedbackadapters "yingce/backend/internal/feedback/adapters"
	"yingce/backend/internal/referral"
	referraladapters "yingce/backend/internal/referral/adapters"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/supportstore"
)

type productSupportRuntime struct {
	Announcement *announcement.Service
	Feedback     *feedback.Service
	Referral     *referral.Service
}

var (
	announcementStoreError = supportstore.MapAnnouncementError
	referralStoreError     = supportstore.MapReferralError
)

func newProductSupportRuntime(repo *repository.Repository, svc *Host) productSupportRuntime {
	// An absent store stays absent at the domain boundary; no typed nil repository is embedded.
	if repo == nil || svc == nil {
		return productSupportRuntime{Announcement: announcement.New(nil, announcement.Deps{}), Feedback: feedback.New(nil, nil), Referral: referral.New(nil, nil)}
	}
	store := supportstore.New(repo)
	resources := func() *resource.Service { return svc.ResourceService }
	return productSupportRuntime{
		Announcement: announcement.New(store, announcementadapters.NewResourceDeps(resources, svc.ResourceStorageLocker())),
		Feedback:     feedback.New(store, feedbackadapters.NewUploader(resources)),
		Referral: referral.New(store, referraladapters.NewSettingAudit(func() referraladapters.AdminAudit {
			if svc.ChannelRuntime == nil || svc.ChannelRuntime.Legacy == nil {
				return nil
			}
			return svc.ChannelRuntime.Legacy
		})),
	}
}
