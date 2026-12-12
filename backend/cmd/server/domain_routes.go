package main

import (
	"bytes"
	"context"
	"log/slog"
	"time"
	"yingce/backend/cmd/server/bootstrap"

	agentregistry "yingce/backend/internal/agent/registry"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/handler"
	"yingce/backend/internal/inspirations"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/poselibrary"
	"yingce/backend/internal/prompts"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills"
	"yingce/backend/internal/sms"
	"yingce/backend/internal/tools"
	"yingce/backend/internal/workbench"
)

func hostSMS(svc *bootstrap.Host) *sms.Service {
	if svc == nil || svc.AuthApplication == nil {
		return nil
	}
	delivery, _ := svc.AuthApplication.SMSDelivery().(*sms.Service)
	return delivery
}

type canvasAPIDomains struct {
	ports       handler.CanvasAPIPorts
	worker      platform.Worker
	coordinator *platform.Coordinator
}

func newCanvasAPIDomains(repo *repository.Repository, dataDir string, svc *bootstrap.Host) (*canvasAPIDomains, error) {
	catalog, err := bootstrap.ToolCatalog()
	if err != nil {
		return nil, err
	}
	coordinator, err := platform.NewCoordinator(repo.Dialect())
	if err != nil {
		if coordinator.HasRedis() {
			_ = coordinator.Redis().Close()
		}
		return nil, err
	}
	domains := &canvasAPIDomains{coordinator: coordinator}
	domains.worker.Start()
	domains.ports = newCanvasAPIPortsWithCatalog(repo, dataDir, svc, coordinator, &domains.worker, catalog)
	return domains, nil
}

func (d *canvasAPIDomains) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if err := d.worker.Stop(ctx); err != nil {
		slog.Error("stop domain workers", "error", err)
	}
	if d.coordinator.HasRedis() {
		_ = d.coordinator.Redis().Close()
	}
}

type domainAdminGate struct {
	audit *channeladmin.Service
}

func (g domainAdminGate) RequireAdmin(actor *model.User) error {
	return channeladmin.RequireAdmin(actor)
}

func (g domainAdminGate) AppendAudit(actor *model.User, action, targetType, targetID, summary string, metadata any) error {
	return g.audit.AppendAdminAudit(actor, action, targetType, targetID, summary, metadata)
}

func newCanvasAPIPorts(repo *repository.Repository, dataDir string, svc *bootstrap.Host, coordinator *platform.Coordinator, worker *platform.Worker) handler.CanvasAPIPorts {
	catalog, err := bootstrap.ToolCatalog()
	if err != nil {
		panic(err)
	}
	return newCanvasAPIPortsWithCatalog(repo, dataDir, svc, coordinator, worker, catalog)
}

func newCanvasAPIPortsWithCatalog(repo *repository.Repository, dataDir string, svc *bootstrap.Host, coordinator *platform.Coordinator, worker *platform.Worker, catalog *agentregistry.Catalog) handler.CanvasAPIPorts {
	admin := domainAdminGate{audit: channeladmin.New(repo, channeladmin.Deps{})}
	var lock inspirations.Locker
	var runLoop func(func(context.Context)) bool
	if coordinator != nil {
		lock = func(ctx context.Context, key string, ttl time.Duration) (func(), bool, error) {
			return coordinator.Acquire(ctx, key, 1, ttl)
		}
	}
	if worker != nil {
		runLoop = worker.GoLoop
	}
	feed := inspirations.New(repo, admin, lock, runLoop)
	feed.StartSyncWorker()
	skillCatalog := skills.New(repo, dataDir, runLoop)
	skillCatalog.StartSyncWorker(context.Background())
	cmds, _ := svc.CanvasCommandServices()
	canvasDomain := svc.Canvas()
	promptCatalog := prompts.New(repo, admin)
	runtime := svc.Platform()
	execution := agentExecutionAdapter{Host: svc}
	boundary := handlerBoundaryAdapter{Host: svc}
	ecommercePorts, resourcePorts := newCommerceHTTPPorts(svc)
	return handler.CanvasAPIPorts{
		Final:     newContentHTTPPorts(svc),
		Admin:     newAdminHTTPPorts(svc),
		Ecommerce: ecommercePorts, Resources: resourcePorts,
		Announcement: handler.AnnouncementPorts{Identity: svc, Announcements: svc.AnnouncementSupport},
		Feedback:     handler.FeedbackPorts{Identity: svc, Feedback: svc.FeedbackSupport},
		Referral:     handler.ReferralPorts{Identity: svc, Referral: svc.ReferralSupport},
		Shortplay:    svc.ShortplayService, Diagnostics: svc.DiagnosticService,
		Finance:        newFinancePorts(svc),
		Ark:            handler.ArkPorts{Identity: svc, Overview: svc.ArkRuntime, Groups: svc.ArkRuntime, Assets: svc.ArkRuntime, Sessions: svc.ArkRuntime, AdminGroups: svc.ArkRuntime, Review: svc.ArkRuntime, Settings: svc.ArkRuntime},
		Payment:        handler.PaymentPorts{Identity: svc, Payments: svc.PaymentApplication},
		TaskWrite:      handler.TaskWritePorts{Identity: svc, Tasks: boundary},
		SystemProxy:    handler.SystemProxyPorts{Identity: svc, Proxy: boundary},
		Plugins:        handler.PluginPorts{Access: svc, Management: boundary, Eagle: newEagleRuntime()},
		Projects:       handler.ProjectPorts{Identity: svc, Core: boundary, Assets: boundary},
		Library:        handler.LibraryPorts{Identity: svc, Library: boundary},
		TaskRead:       handler.TaskReadPorts{Identity: svc, Media: svc},
		CustomRelay:    handler.CustomRelayPorts{Identity: svc, Messages: svc},
		Agent:          handler.AgentPorts{Conversations: execution, Settings: execution, RunCreation: execution, RunControl: execution, RunState: execution, Approvals: execution, Events: execution, Identity: svc, Scope: svc, Queue: svc, UISettings: svc, Scheduler: svc, WebSearch: svc, Workspace: svc, Memory: svc, Preferences: svc, ToolCount: catalog.Count(), SupportedToolNames: catalog.SupportedToolNames()},
		Platform:       handler.PlatformPorts{Features: runtime, Policy: runtime, Runtime: runtime, Creation: svc.CreationPlatform(), CustomRelay: runtime, SystemProxy: runtime},
		Prompts:        handler.PromptsPorts{Admin: promptCatalog, User: promptCatalog, Style: promptCatalog},
		UserData:       handler.UserDataPorts{Canvas: canvasDomain, Assets: canvasDomain, AssetLibrary: boundary, Storyboard: svc, Prompts: promptCatalog},
		CanvasHistory:  canvasDomain,
		CanvasShots:    canvasDomain,
		CanvasShares:   canvasDomain,
		CanvasRealtime: canvas.NewRealtimeAPI(canvasDomain, svc.CanvasRealtimeHub()),
		CanvasCLI:      svc,
		Auth:           handler.AuthPorts{Auth: svc.AuthApplication, Runtime: runtime, Session: svc},
		Workbench: handler.WorkbenchPorts{Catalog: workbench.New(repo, admin, svc, workbench.FeatureGateFunc(func(kind string) error {
			feature := platform.FeatureImageWorkbench
			if kind == workbench.KindVideo {
				feature = platform.FeatureVideoWorkbench
			}
			return runtime.RequireFeature(feature)
		})), Tasks: svc.CreationGeneration, Runtime: runtime},
		CanvasEvents:  canvas.NewEventReader(cmds),
		Tools:         tools.New(repo, repo),
		Skills:        skillCatalog,
		AdminSkills:   skills.NewAdminService(skillCatalog, admin),
		Notifications: handler.NotificationPorts{Verification: svc.AuthApplication, SMS: hostSMS(svc), Identity: notificationIdentity{identity: svc.AuthApplication}, Runtime: runtime},
		PoseLibrary: poselibrary.New(repo, dataDir, admin, func(userID string, input poselibrary.ResourceImportRequest) (*model.Resource, error) {
			return svc.UploadResourceFile(userID, input.FileName, int64(len(input.Data)), "image", input.Width, input.Height, 0, bytes.NewReader(input.Data), input.UploadIdentity)
		}),
		SkillCuration:     skillCatalog,
		UserSubmapPresets: canvasDomain,
		InspirationFeed:   feed,
	}
}

func internalAgentPorts(svc *bootstrap.Host) handler.InternalAgentPorts {
	execution := agentExecutionAdapter{Host: svc}
	return handler.InternalAgentPorts{
		Bootstrap: svc, Auth: svc, Owners: svc, Grants: svc,
		Runtime: svc, Leases: execution, Runs: execution, Compaction: execution,
		Models: execution, Tools: execution, Wake: svc,
	}
}
