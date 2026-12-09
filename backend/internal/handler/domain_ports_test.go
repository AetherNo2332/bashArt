package handler

import (
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/inspirations"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/poselibrary"
	"yingce/backend/internal/prompts"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	"yingce/backend/internal/skills"
	"yingce/backend/internal/tools"
	"yingce/backend/internal/workbench"
)

func testCanvasAPIPorts(t *testing.T, db *gorm.DB, svc *service.Service, dataDirs ...string) CanvasAPIPorts {
	t.Helper()
	var repo *repository.Repository
	if db != nil {
		repo = svc.HostRepository()
		if repo == nil {
			t.Fatal("handler fixture requires the configured host repository")
		}
	}
	if repo != nil {
		installStep16IdentityFixture(t, repo, svc)
		if svc.LibraryApplication == nil {
			library, err := newStep16LibraryRuntime(repo, svc)
			if err != nil {
				t.Fatal(err)
			}
			svc.LibraryApplication = library
		}
	}
	var notifications NotificationPorts
	if db != nil {
		notifications = NotificationPorts{Verification: svc.Auth(), SMS: svc.SMS(), Identity: step16NotificationIdentity{identity: svc.Auth()}, Runtime: svc.Platform()}
	}
	var events CanvasEventsPort
	if db != nil {
		cmds, _ := svc.CanvasCommandServices()
		events = canvas.NewEventReader(cmds)
	}
	dataDir := t.TempDir()
	if len(dataDirs) != 0 {
		dataDir = dataDirs[0]
	}
	catalog := skills.New(repo, dataDir, nil)
	canvasDomain := canvas.New(repo, svc.CanvasHost())
	promptCatalog := prompts.New(repo, promptAuditGate{audit: channeladmin.New(repo, channeladmin.Deps{})})
	injectSupportTestDomains(t, repo, svc)
	execution := agentTestExecutionAdapter{Service: svc}
	return CanvasAPIPorts{
		Admin:     testStep14HTTPPorts(svc),
		Final:     testStep15HTTPPorts(svc),
		Shortplay: svc.ShortplayService, Diagnostics: svc.DiagnosticService,
		Agent:          AgentPorts{Conversations: execution, Settings: execution, RunCreation: execution, RunControl: execution, RunState: execution, Approvals: execution, Events: execution, Identity: svc, Scope: svc, Queue: svc, UISettings: svc, Scheduler: svc, WebSearch: svc, Workspace: svc, Memory: svc, Preferences: svc, ToolCount: service.CloudAgentToolCount()},
		TaskRead:       TaskReadPorts{Identity: svc, Media: svc},
		TaskWrite:      testTaskWritePorts(svc),
		SystemProxy:    SystemProxyPorts{Identity: svc, Proxy: boundaryTestAdapter{Service: svc}},
		Plugins:        PluginPorts{Access: svc, Management: boundaryTestAdapter{Service: svc}, Eagle: newStep16TestEagleRuntime()},
		Projects:       ProjectPorts{Identity: svc, Core: boundaryTestAdapter{Service: svc}, Assets: boundaryTestAdapter{Service: svc}},
		Library:        LibraryPorts{Identity: svc, Library: boundaryTestAdapter{Service: svc}},
		CustomRelay:    CustomRelayPorts{Identity: svc, Messages: svc},
		Platform:       PlatformPorts{Features: svc.Platform(), Policy: svc.Platform(), Runtime: svc.Platform(), Creation: svc.CreationPlatform(), CustomRelay: svc.Platform(), SystemProxy: svc.Platform()},
		Prompts:        PromptsPorts{Admin: promptCatalog, User: promptCatalog, Style: promptCatalog},
		UserData:       UserDataPorts{Canvas: canvasDomain, Assets: canvasDomain, AssetLibrary: boundaryTestAdapter{Service: svc}, Storyboard: svc, Prompts: promptCatalog},
		CanvasHistory:  canvasDomain,
		CanvasShots:    canvasDomain,
		CanvasShares:   canvasDomain,
		CanvasRealtime: canvas.NewRealtimeAPI(canvasDomain, svc.CanvasRealtimeHub()),
		CanvasCLI:      svc,
		Auth:           AuthPorts{Auth: svc.Auth(), Runtime: svc.Platform(), Session: svc},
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

func internalAgentTestPorts(svc *service.Service) InternalAgentPorts {
	execution := agentTestExecutionAdapter{Service: svc}
	return InternalAgentPorts{
		Bootstrap: svc, Auth: svc, Owners: svc, Grants: svc,
		Runtime: svc, Leases: execution, Runs: execution, Compaction: execution,
		Models: execution, Tools: execution, Wake: svc,
	}
}
