package bootstrap

import (
	"errors"
	"log"
	"yingce/backend/internal/agent/message"
	sessioncontrolstore "yingce/backend/internal/agent/sessioncontrol/store"
	"yingce/backend/internal/agent/sessionevent"
	"yingce/backend/internal/agent/sessionmemory/store"
	"yingce/backend/internal/agent/sessionprincipal"
	sessionprincipalstore "yingce/backend/internal/agent/sessionprincipal/store"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills"
)

func prepareStep17AgentFoundation(repo *repository.Repository, svc *Host, dataDir string) error {
	if repo == nil || svc == nil {
		return errors.New("Agent foundation dependencies unavailable")
	}
	workspace, err := newStep17AgentWorkspace(repo)
	if err != nil {
		return err
	}
	scheduler, err := newStep17AgentScheduler(repo)
	if err != nil {
		return err
	}
	wake, err := newStep17AgentWake(repo)
	if err != nil {
		return err
	}
	scopeMemory, err := newStep17AgentScopeMemory(repo)
	if err != nil {
		return err
	}
	worker, err := newStep17AgentWorker(repo)
	if err != nil {
		return err
	}
	search, err := newStep17AgentWebSearch(svc.AgentSearchSettings, svc.SettingsSecrets, nil)
	if err != nil {
		return err
	}
	canvas, err := newStep17CanvasBindings(repo, svc)
	if err != nil {
		return err
	}
	sessionSkills, err := newStep17SessionSkill(repo, skills.New(repo, dataDir, nil))
	if err != nil {
		return err
	}
	messages, err := newStep17AgentMessage(repo, svc)
	if err != nil {
		return err
	}
	images, err := newStep17AgentImages(repo, step17AgentCharacterImageKey)
	if err != nil {
		return err
	}
	control, err := sessioncontrolstore.New(repo, sessioncontrolstore.Hooks{
		RequireRun: svc.RequireAgentControlRun, Snapshot: svc.AgentControlSnapshot,
		Authorize:  svc.AuthorizeAgentControlRun,
		Apply:      svc.ApplyAgentControlDecision,
		QueueError: func(err error) error { return message.Error(step17AgentMessageError(err)) },
	})
	if err != nil {
		return err
	}
	history, err := newStep17SessionHistory(repo, svc)
	if err != nil {
		return err
	}
	operations, err := newStep17AgentOperations(repo, svc)
	if err != nil {
		return err
	}
	if repo == nil {
		return sessionevent.ErrUnavailable
	}
	events := &sessionevent.Service{Store: repo, Log: log.Printf}
	svc.AgentWorkspaceRuntime = workspace
	svc.AgentSchedulerRuntime = scheduler
	svc.AgentWakeRuntime = wake
	svc.AgentScopeMemoryRuntime = scopeMemory
	svc.AgentWorkerRuntime = worker
	svc.AgentWebSearchRuntime = search
	svc.AgentCanvasDocuments = canvas.Documents
	svc.AgentCanvasDocumentPortForStore = canvas.DocumentPortForStore
	svc.CreateCloudAgentHoldingRun = canvas.CreateHoldingRun
	svc.AgentSessionSkills = sessionSkills
	svc.AgentSessionMemoryAdmin = store.NewAdmin(repo)
	svc.AgentPrincipalStoreForStore = func(tx *repository.Repository) (sessionprincipal.Store, error) {
		if tx == nil {
			return nil, sessionprincipal.ErrUnavailable
		}
		return sessionprincipalstore.New(tx), nil
	}
	svc.AgentCanvasCommandsForStore = func(tx *repository.Repository) (*commands.Service, error) {
		host, err := newStep17CanvasHostForService(tx, svc)
		if err != nil {
			return nil, err
		}
		return host.strictCommands(tx)
	}
	svc.AgentMessageRuntime = messages
	svc.AgentImageRuntime = images
	svc.AgentSessionControl = control
	svc.AgentSessionHistory = history
	svc.AgentOperationsRuntime = operations
	svc.AgentSessionEvents = events
	svc.AgentPresencePublisher = agentadapter.NewSessionPresence(svc.CanvasRealtimeHub())
	return prepareStep17CanvasOperations(repo, svc)
}

func prepareStep17CanvasOperations(repo *repository.Repository, svc *Host) error {
	codec, catalog, err := svc.AgentCanvasCLIBindings()
	if err != nil {
		return err
	}
	cli, err := newStep17CanvasCLI(repo, codec, catalog)
	if err != nil {
		return err
	}
	svc.AgentCanvasCLI = cli
	svc.AgentCanvasStateReadForStore = newStep17CanvasStateRead
	svc.AgentCanvasReadRevisionForStore = newStep17CanvasReadRevision
	svc.AgentBusinessReadForStore = func(tx *repository.Repository) (runops.BusinessReadPort, error) {
		return newStep17BusinessRead(tx, svc.AgentPrincipalStoreForStore, svc.AgentCanvasCommandsForStore, svc.ShortplayService)
	}
	storyboard, err := newStep17StoryboardAdapter(svc)
	if err != nil {
		return err
	}
	svc.AgentStoryboardAdapter = storyboard
	svc.AgentStoryboard = newStep17StoryboardExecution(repo, svc)
	svc.AgentStoryboardTasks = newStep17StoryboardTasks(svc)
	approval, err := newStep17WriteApprovalBindings(repo, svc)
	if err != nil {
		return err
	}
	svc.AgentApprovalTransaction = approval.Transaction
	svc.AgentApprovalCanvasForStore = approval.CanvasForStore
	svc.AgentCanvasFacadeForStore = newStep17CanvasFacadeFactory(step17CanvasFacadeHooks{
		Documents: svc.AgentCanvasDocumentPortForStore,
		NodeHosts: func(tx *repository.Repository, userID string) (canvasruntime.NodeModelHost, canvasruntime.NodeProjectionHost, error) {
			if tx == nil || svc.AgentCanvasNodeHosts == nil {
				return nil, nil, runops.ErrUnavailable
			}
			return svc.AgentCanvasNodeHosts(tx, userID)
		},
		Media: func(tx *repository.Repository) (*mediaflow.Runtime, error) {
			if tx == nil || svc.AgentMediaForStore == nil {
				return nil, mediaflow.ErrUnavailable
			}
			return svc.AgentMediaForStore(tx)
		},
	})
	svc.AgentCanvasMediaLibraryForStore = func(tx *repository.Repository) (runops.MediaLibrary, error) {
		return newStep17CanvasMediaLibrary(tx, svc)
	}
	svc.AgentCanvasDirectorForStore = func(tx *repository.Repository) (runops.DirectorCanvas, error) {
		if tx == nil || svc.AgentCanvasDocumentPortForStore == nil {
			return nil, runops.ErrUnavailable
		}
		documents, err := svc.AgentCanvasDocumentPortForStore(tx)
		if err != nil {
			return nil, err
		}
		return newStep17CanvasDirectorCanvas(tx, documents, svc.AgentCanvasDocumentPortForStore)
	}
	svc.AgentCanvasDirectorRuns = step17CanvasDirectorReader{repo: repo}
	svc.AgentCanvasDirector = newStep17CanvasDirectorOperation(repo, step17CanvasDirectorHooks{
		Snapshot:       snapshotDirectorExecution,
		Apply:          applyDirectorCommit,
		canvasForStore: svc.AgentCanvasDirectorForStore,
		BusinessError:  cloudAgentToolErrorIsBusiness,
		Wake:           func() { svc.AgentOperationsRuntime.Wake() },
	})
	svc.AgentCanvasSplitModels = newStep17CanvasSplitModels(repo, svc.ResolveAgentCanvasSplitSelection)
	svc.AgentCanvasUndo = newStep17CanvasUndo(repo, svc.ResourceStorageLocker(), svc.AgentCanvasDocumentPortForStore, svc.RecordAgentCanvasUndo)
	svc.AgentCanvasNodeHosts = newStep17CanvasNodeHosts(step17CanvasNodeHooks{
		Resolve: svc.ResolveAgentCanvasNodeSelection,
		Issue:   svc.IssueAgentCanvasNodeSelection,
		Models: func(tx *repository.Repository) (*logicalmodel.Runtime, error) {
			if tx == nil || svc.ModelRuntimeForStore == nil {
				return nil, logicalmodel.ErrRuntimeUnavailable
			}
			return svc.ModelRuntimeForStore(tx)
		},
	})
	return nil
}

// Media requires the installed model, canvas and task owners before binding.
func prepareStep17MediaFoundation(repo *repository.Repository, svc *Host) error {
	media, err := newStep17MediaBindings(repo, svc, step17MediaHooks{
		Snapshot:             svc.AgentMediaSnapshot,
		Apply:                svc.ApplyAgentMediaCommit,
		RecordCompletion:     svc.RecordAgentMediaCompletion,
		RecordCanvasMutation: svc.RecordAgentMediaCanvasMutation,
		StartRunner:          svc.StartAgentMediaRunner,
		Terminate:            svc.TerminateAgentMedia,
		FinishCleanup:        svc.FinishAgentMediaCleanup,
		VerifyDirectory:      svc.VerifyAgentMediaDirectory,
	})
	if err != nil {
		return err
	}
	svc.AgentMedia = media.Runtime
	svc.AgentMediaForStore = media.ForStore
	svc.AgentMediaDraftForStore = media.DraftForStore
	return nil
}
