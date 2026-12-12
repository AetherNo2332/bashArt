package handler

import (
	"testing"

	"gorm.io/gorm"
	"yingce/backend/cmd/server/bootstrap"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/inspirations"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/poselibrary"
	"yingce/backend/internal/prompts"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills"
	"yingce/backend/internal/tools"
	"yingce/backend/internal/workbench"
)

func testCanvasAPIPorts(t *testing.T, db *gorm.DB, svc *bootstrap.Host, dataDirs ...string) CanvasAPIPorts {
	t.Helper()
	// Registration-only tests intentionally pass no repository and no domains.
	dataDir := t.TempDir()
	if len(dataDirs) != 0 {
		dataDir = dataDirs[0]
	}
	var repo *repository.Repository
	var canvasDomain *canvas.Service
	var events CanvasEventsPort
	var notifications NotificationPorts
	if db != nil {
		if svc == nil || len(dataDirs) == 0 {
			t.Fatal("handler integration fixture requires its original host and data directory")
		}
		repo = svc.HostRepository()
		prepareHandlerDomains(t, svc, repo, dataDir)
		cmds, _, err := svc.CanvasCommandServicesStrict()
		if err != nil {
			t.Fatal(err)
		}
		canvasDomain = svc.CanvasService
		if canvasDomain == nil || svc.LibraryApplication == nil || svc.ShortplayService == nil || svc.DiagnosticService == nil {
			t.Fatal("handler integration bootstrap did not install required domain owners")
		}
		events = canvas.NewEventReader(cmds)
		notifications = NotificationPorts{Verification: svc.AuthApplication, SMS: hostSMS(svc), Identity: step16NotificationIdentity{identity: svc.AuthApplication}, Runtime: svc.Platform()}
	}
	toolCatalog, err := bootstrap.ToolCatalog()
	if err != nil {
		t.Fatalf("construct handler agent tool catalog: %v", err)
	}
	catalog := skills.New(repo, dataDir, nil)
	promptCatalog := prompts.New(repo, promptAuditGate{audit: channeladmin.New(repo, channeladmin.Deps{})})
	execution := agentTestExecutionAdapter{Host: svc}
	ecommercePorts, resourcePorts := testStep13HTTPPorts(svc)
	return CanvasAPIPorts{
		Admin:     testStep14HTTPPorts(svc),
		Final:     testStep15HTTPPorts(svc),
		Ecommerce: ecommercePorts, Resources: resourcePorts,
		Announcement: AnnouncementPorts{Identity: svc, Announcements: svc.AnnouncementSupport},
		Feedback:     FeedbackPorts{Identity: svc, Feedback: svc.FeedbackSupport},
		Referral:     ReferralPorts{Identity: svc, Referral: svc.ReferralSupport},
		Finance:      newFinanceTestPorts(svc),
		Ark:          ArkPorts{Identity: svc, Overview: svc.ArkRuntime, Groups: svc.ArkRuntime, Assets: svc.ArkRuntime, Sessions: svc.ArkRuntime, AdminGroups: svc.ArkRuntime, Review: svc.ArkRuntime, Settings: svc.ArkRuntime},
		Payment:      PaymentPorts{Identity: svc, Payments: svc.PaymentApplication},
		Shortplay:    svc.ShortplayService, Diagnostics: svc.DiagnosticService,
		Agent:          AgentPorts{Conversations: execution, Settings: execution, RunCreation: execution, RunControl: execution, RunState: execution, Approvals: execution, Events: execution, Identity: svc, Scope: svc, Queue: svc, UISettings: svc, Scheduler: svc, WebSearch: svc, Workspace: svc, Memory: svc, Preferences: svc, ToolCount: toolCatalog.Count(), SupportedToolNames: toolCatalog.SupportedToolNames()},
		TaskRead:       TaskReadPorts{Identity: svc, Media: svc},
		TaskWrite:      testTaskWritePorts(svc),
		SystemProxy:    SystemProxyPorts{Identity: svc, Proxy: boundaryTestAdapter{Host: svc}},
		Plugins:        PluginPorts{Access: svc, Management: boundaryTestAdapter{Host: svc}, Eagle: newStep16TestEagleRuntime()},
		Projects:       ProjectPorts{Identity: svc, Core: boundaryTestAdapter{Host: svc}, Assets: boundaryTestAdapter{Host: svc}},
		Library:        LibraryPorts{Identity: svc, Library: boundaryTestAdapter{Host: svc}},
		CustomRelay:    CustomRelayPorts{Identity: svc, Messages: svc},
		Platform:       PlatformPorts{Features: svc.Platform(), Policy: svc.Platform(), Runtime: svc.Platform(), Creation: svc.CreationPlatformRuntime, CustomRelay: svc.Platform(), SystemProxy: svc.Platform()},
		Prompts:        PromptsPorts{Admin: promptCatalog, User: promptCatalog, Style: promptCatalog},
		UserData:       UserDataPorts{Canvas: canvasDomain, Assets: canvasDomain, AssetLibrary: boundaryTestAdapter{Host: svc}, Storyboard: svc, Prompts: promptCatalog},
		CanvasHistory:  canvasDomain,
		CanvasShots:    canvasDomain,
		CanvasShares:   canvasDomain,
		CanvasRealtime: canvas.NewRealtimeAPI(canvasDomain, svc.CanvasRealtime),
		CanvasCLI:      svc,
		Auth:           AuthPorts{Auth: svc.AuthApplication, Runtime: svc.Platform(), Session: svc},
		Workbench: WorkbenchPorts{Catalog: workbench.New(repo, nil, svc, workbench.FeatureGateFunc(func(kind string) error {
			feature := platform.FeatureImageWorkbench
			if kind == workbench.KindVideo {
				feature = platform.FeatureVideoWorkbench
			}
			return svc.Platform().RequireFeature(feature)
		})), Tasks: svc.CreationGeneration, Runtime: svc.Platform()},
		CanvasEvents:      events,
		Tools:             tools.New(repo, repo),
		Skills:            catalog,
		AdminSkills:       skills.NewAdminService(catalog, nil),
		Notifications:     notifications,
		PoseLibrary:       poselibrary.New(repo, t.TempDir(), nil, nil),
		InspirationFeed:   inspirations.New(repo, nil, nil, nil),
		SkillCuration:     catalog,
		UserSubmapPresets: canvas.New(repo, nil),
	}
}

func internalAgentTestPorts(svc *bootstrap.Host) InternalAgentPorts {
	execution := agentTestExecutionAdapter{Host: svc}
	return InternalAgentPorts{
		Bootstrap: svc, Auth: svc, Owners: svc, Grants: svc,
		Runtime: svc, Leases: execution, Runs: execution, Compaction: execution,
		Models: execution, Tools: execution, Wake: svc,
	}
}
