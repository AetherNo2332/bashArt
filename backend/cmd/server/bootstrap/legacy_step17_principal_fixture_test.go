package bootstrap

import (
	"errors"
	"gorm.io/gorm"
	"yingce/backend/internal/agent/sessionprincipal"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
)

// Tests bind the same principal owner through a local persistence adapter.
type step17PrincipalFixtureStore struct{ repo *repository.Repository }

func (s step17PrincipalFixtureStore) User(id string) (*model.User, error) { return s.repo.User(id) }
func (s step17PrincipalFixtureStore) CloudAgent(userID, id string) (*model.CloudAgentExecution, error) {
	return s.repo.CloudAgent(userID, id)
}
func (s step17PrincipalFixtureStore) CloudAgentPiLease(userID, id string) (*model.CloudAgentPiSession, error) {
	return s.repo.CloudAgentPiLease(userID, id)
}
func (s step17PrincipalFixtureStore) Missing(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}

func cloudAgentPrincipal(repo *repository.Repository, run *model.CloudAgentExecution, caps ...identity.Capability) (identity.Principal, error) {
	if repo == nil {
		return identity.Principal{}, sessionprincipal.ErrUnavailable
	}
	return sessionprincipal.ForRun(step17PrincipalFixtureStore{repo}, run, caps...)
}
func cloudAgentRunPrincipal(repo *repository.Repository, state *cloudAgentRuntime, userID string, caps ...identity.Capability) (identity.Principal, error) {
	if repo == nil || state == nil {
		return identity.Principal{}, sessionprincipal.ErrUnavailable
	}
	return sessionprincipal.ForState(step17PrincipalFixtureStore{repo}, userID, state.RuntimeRunID, caps...)
}
func cloudAgentCanvasCommandService(repo *repository.Repository, services ...*Host) (*commands.Service, error) {
	if s := firstService(services...); s != nil && s.AgentCanvasCommandsForStore != nil {
		return s.AgentCanvasCommandsForStore(repo)
	}
	if repo == nil {
		return nil, commands.ErrRepositoryRequired
	}
	auth, err := canvasadapter.NewAuthorizer(canvasadapter.AuthorizerOptions{Repository: repo})
	if err != nil {
		return nil, err
	}
	return commands.NewServiceStrict(repo, commands.ServiceOptions{Authorize: canvasadapter.CommandAuthorizer(auth)})
}

func injectStep17PrincipalFixture(s *Host) {
	s.AgentPrincipalStoreForStore = func(tx *repository.Repository) (sessionprincipal.Store, error) {
		if tx == nil {
			return nil, sessionprincipal.ErrUnavailable
		}
		return step17PrincipalFixtureStore{tx}, nil
	}
	s.AgentCanvasCommandsForStore = func(tx *repository.Repository) (*commands.Service, error) {
		return cloudAgentCanvasCommandService(tx)
	}
}
