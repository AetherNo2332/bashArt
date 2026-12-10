package bootstrap

import (
	"context"
	"encoding/json"
	"sync"
	"yingce/backend/internal/canvas/agentadapter/runops"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
)

// Legacy tests explicitly instantiate the transaction host. Production callers
// receive the same capabilities from cmd; no app global or Service copy exists.
func step17LegacyCanvasHost(repo *repository.Repository) (*legacyFixtureStep17CanvasHost, error) {
	return legacyFixtureNewStep17CanvasHost(repo, &sync.Mutex{}, func(*repository.Repository) (*logicalmodel.Runtime, error) {
		return nil, logicalmodel.ErrRuntimeUnavailable
	})
}

func injectStep17CanvasTestRuntime(s *Host) error {
	if s == nil || s.repo == nil {
		return canvasapp.ErrUnavailable
	}
	injectStep17PrincipalFixture(s)
	bindings, err := legacyFixtureNewStep17CanvasBindings(s.repo, s)
	if err != nil {
		return err
	}
	s.AgentCanvasDocuments = bindings.Documents
	s.AgentCanvasDocumentPortForStore = bindings.DocumentPortForStore
	s.AgentCanvasDirectorForStore = func(tx *repository.Repository) (runops.DirectorCanvas, error) {
		documents, err := bindings.DocumentPortForStore(tx)
		if err != nil {
			return nil, err
		}
		return newStep17FixtureDirectorCanvas(tx, documents, bindings.DocumentPortForStore)
	}
	s.CreateCloudAgentHoldingRun = bindings.CreateHoldingRun
	codec, catalog, err := s.AgentCanvasCLIBindings()
	if err != nil {
		return err
	}
	s.AgentCanvasCLI, err = legacyFixtureNewStep17CanvasCLI(s.repo, codec, catalog)
	if err != nil {
		return err
	}
	return nil
}

func newStrictCanvasCommands(repo *repository.Repository, validation func(context.Context, *repository.Repository, identity.Principal) (commands.ValidationContext, error)) (*commands.Service, error) {
	authorizer, err := canvasadapter.NewAuthorizer(canvasadapter.AuthorizerOptions{Repository: repo})
	if err != nil {
		return nil, err
	}
	return commands.NewServiceStrict(repo, commands.ServiceOptions{Validation: validation, Authorize: canvasadapter.CommandAuthorizer(authorizer)})
}

func saveCreationCanvasDocumentWithHistory(repo *repository.Repository, row *model.CanvasProject, before, desired map[string]any) error {
	host, err := step17LegacyCanvasHost(repo)
	if err != nil {
		return err
	}
	beforeRaw, err := json.Marshal(before)
	if err != nil {
		return err
	}
	desiredRaw, err := json.Marshal(desired)
	if err != nil {
		return err
	}
	_, err = canvasapp.SaveAgentDocumentHistory(context.Background(), host, row, beforeRaw, desiredRaw)
	return err
}

func saveCloudAgentDocument(repo *repository.Repository, row *model.CanvasProject, doc map[string]any, _ platform.RuntimePolicySetting) error {
	host, err := step17LegacyCanvasHost(repo)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	raw, err = canvasapp.SaveAgentDocument(context.Background(), host, row, raw)
	if err != nil {
		return err
	}
	var next map[string]any
	if err := json.Unmarshal(raw, &next); err != nil {
		return err
	}
	for key := range doc {
		delete(doc, key)
	}
	for key, value := range next {
		doc[key] = value
	}
	return nil
}
