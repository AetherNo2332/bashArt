package main

import (
	"errors"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

// prepareExtractedDomains builds each instance once before task control and
// HTTP consumers bind to it. Worker starters use the app's existing lifecycle.
func prepareExtractedDomains(repo *repository.Repository, svc *service.Service) error {
	if repo == nil || svc == nil {
		return errors.New("domain bootstrap: repository and service are required")
	}
	products := newProductSupportRuntime(repo, svc)
	svc.AnnouncementSupport, svc.FeedbackSupport, svc.ReferralSupport = products.Announcement, products.Feedback, products.Referral
	admin := channeladmin.New(repo, channeladmin.Deps{})
	arkRuntime, err := newArkRuntime(newArkStore(repo), svc, svc.Platform(), admin)
	if err != nil {
		return err
	}
	svc.ArkRuntime = arkRuntime
	arkStart, err := newArkMaintenanceStarter(arkRuntime, svc.WorkerRuntime().GoLoop)
	if err != nil {
		return err
	}
	finance, err := newFinanceRuntime(repo, svc)
	if err != nil {
		return err
	}
	svc.BillingApplication = finance
	cmds, _, err := svc.CanvasCommandServicesStrict()
	if err != nil {
		return err
	}
	support, err := newSupportRuntime(repo, cmds, svc.WorkerRuntime(), step16TaskSupportHost{svc})
	if err != nil {
		return err
	}
	svc.ShortplayService, svc.DiagnosticService = support.Shortplay, support.Diagnostics
	payments, err := newPaymentRuntime(repo, payment.AppDeps{
		Registry: svc.PaymentRegistrySnapshot(), RequireAdmin: svc.RequireAdmin,
		AppendAudit: func(actor *model.User, record payment.AuditRecord) error {
			var metadata any
			if len(record.Metadata) != 0 {
				metadata = record.Metadata
			}
			return admin.AppendAdminAudit(actor, record.Action, record.TargetType, record.TargetID, record.Summary, metadata)
		},
		CreditsEnabled: func() (bool, error) { return svc.Platform().FeatureEnabled(platform.FeatureCredits) },
		RequireCredits: func() error { return svc.Platform().RequireFeature(platform.FeatureCredits) },
		Encrypt:        svc.EncryptSettingSecret, Decrypt: svc.DecryptSettingSecret,
		PluginState: svc.PaymentPluginState, PluginManifest: svc.PaymentPluginManifest,
		AfterStorageGranted: func(order *model.PaymentOrder) { svc.StorageApplication.AfterStorageOrderGranted(order) },
		ReferralCommission:  func(order *model.PaymentOrder) { svc.ReferralSupport.GrantReferralCommission(order) },
		StartWorker:         svc.WorkerRuntime().GoLoop,
	})
	if err != nil {
		return err
	}
	svc.PaymentApplication = payments
	svc.SetDomainWorkerStarters(finance.StartWorkers, payments.StartWorkers, support.Shortplay.StartWorker, arkStart)
	return nil
}
