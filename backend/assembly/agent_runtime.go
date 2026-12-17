package assembly

import (
	"context"
	"errors"
	"fmt"
	nethttp "net/http"
	"time"

	agentapi "bashart/backend/capability/agent/api"
	"bashart/backend/capability/agent/api/dto"
	agentstore "bashart/backend/capability/agent/store"
	agenthttp "bashart/backend/capability/agent/surface/http"
	"bashart/backend/capability/agent/surface/workerhttp"
	"bashart/backend/capability/agent/tasklease"
	"bashart/backend/capability/identity"
)

// AgentRuntime is the S4 wiring attached to the shared M1 platform graph: the
// agent store, the Task lease adapter and the /internal-agent HTTP handler.
type AgentRuntime struct {
	Store       *agentstore.S
	Leases      *tasklease.T
	Handler     *workerhttp.Handler
	Dispatcher  *workerhttp.Dispatcher
	Send        *agenthttp.SendService
	HTTP        *agenthttp.Handler
	Definitions agentapi.DefinitionResolver
	// ModelSteps is the runtime model-step port handed to the worker control
	// service. It wraps the real Task/Billing/provider runner with the
	// platform's read-only context providers so context reaches every model
	// step before any upstream call is quoted or made.
	ModelSteps workerhttp.ModelStepRunner
}

// AttachAgent builds the S4 agent runtime on the platform's existing DB, Task
// and Identity modules, then registers /internal-agent on the same mux. The
// caller supplies worker token authentication (the token must resolve to a
// non-empty worker id); an absent authenticator refuses attach.
func AttachAgent(p *Platform, deps PlatformDeps, authenticate func(ctx context.Context, token string) (string, error)) (*AgentRuntime, error) {
	if p == nil || p.Workbench == nil || p.Workbench.Task == nil || p.Workbench.Slice1 == nil ||
		p.Workbench.Slice1.Identity == nil || p.Routes == nil {
		return nil, errors.New("assembly: AttachAgent requires the platform DB/Task/Identity/router graph")
	}
	if authenticate == nil {
		return nil, errors.New("assembly: AttachAgent requires worker token authentication")
	}
	sd := deps.Workbench.Slice1
	if sd.DB == nil || sd.Now == nil || sd.NewID == nil {
		return nil, errors.New("assembly: AttachAgent requires Slice1 DB/Now/NewID")
	}
	st, err := agentstore.New(agentstore.Deps{
		DB: agentstore.WrapSQL(sd.DB), Dialect: agentstore.Dialect(sd.SQLDialect), Now: sd.Now, NewID: sd.NewID,
	})
	if err != nil {
		return nil, fmt.Errorf("assembly: agent store: %w", err)
	}
	leases, err := NewAgentTaskLeases(p.Workbench.Task, p.Workbench.Slice1.Identity)
	if err != nil {
		return nil, fmt.Errorf("assembly: agent task leases: %w", err)
	}
	modelSteps, err := newAgentModelStepRunner(p.Workbench)
	if err != nil {
		return nil, fmt.Errorf("assembly: agent model-step runner: %w", err)
	}
	contextProviders := p.AgentContextProviders()
	if len(contextProviders) == 0 {
		return nil, errors.New("assembly: AttachAgent requires the assembled agent context providers")
	}
	contextSteps, err := newAgentContextStepRunner(modelSteps, st, contextProviders, sd.Now)
	if err != nil {
		return nil, fmt.Errorf("assembly: agent context-step runner: %w", err)
	}
	catalog := p.AgentToolCatalog()
	if catalog == nil {
		return nil, errors.New("assembly: AttachAgent requires the assembled agent tool catalog")
	}
	toolRunner, err := newAgentToolRunner(catalog, st, sd.Now, sd.NewID)
	if err != nil {
		return nil, fmt.Errorf("assembly: agent tool runner: %w", err)
	}
	control, err := workerhttp.NewStoreControl(workerhttp.StoreControlDeps{
		Store: st, Leases: leases, LeaseTTL: 2 * time.Minute, ModelSteps: contextSteps, Tools: toolRunner,
	})
	if err != nil {
		return nil, fmt.Errorf("assembly: agent control: %w", err)
	}
	handler, err := workerhttp.New(workerhttp.Deps{Service: control, Authenticate: authenticate})
	if err != nil {
		return nil, fmt.Errorf("assembly: agent HTTP: %w", err)
	}
	handler.Register(p.Routes)
	definitions := newPlatformAgentDefinitionResolver(catalog, p.Workbench.LogicalModel)
	scopes := newPlatformAgentScopeGate()
	send, err := agenthttp.NewSend(agenthttp.SendDeps{
		Store: st, Definitions: definitions, Scopes: scopes,
		Authorizer: newPlatformAgentAuthorizer(p.Workbench.Slice1.Identity),
	})
	if err != nil {
		return nil, fmt.Errorf("assembly: agent message entry: %w", err)
	}
	managementHandler, err := agenthttp.New(agenthttp.Deps{
		Send: send, Store: st, ResolveCaller: agentCallerResolver(p.Workbench.Slice1.Identity),
	})
	if err != nil {
		return nil, fmt.Errorf("assembly: agent management HTTP: %w", err)
	}
	managementHandler.Register(p.Routes)
	dispatcher, err := workerhttp.NewDispatcher(workerhttp.DispatcherDeps{
		Store: st, Definitions: definitions, Scopes: scopes, Now: sd.Now, NewID: sd.NewID,
		TaskPrincipal:      p.Workbench.Slice1.Identity.TaskPrincipal,
		SubmitControlLease: p.Workbench.Task.SubmitControlLease,
	})
	if err != nil {
		return nil, fmt.Errorf("assembly: agent dispatcher: %w", err)
	}
	return &AgentRuntime{Store: st, Leases: leases, Handler: handler, Dispatcher: dispatcher,
		Send: send, HTTP: managementHandler, Definitions: definitions, ModelSteps: contextSteps}, nil
}

func agentCallerResolver(auth *identity.Module) func(*nethttp.Request) (dto.Caller, error) {
	return func(r *nethttp.Request) (dto.Caller, error) {
		principal, err := resolveRequestPrincipal(auth, r)
		if err != nil {
			return dto.Caller{}, err
		}
		return dto.Caller{UserID: principal.UserID, SessionID: principal.SessionID,
			IssuedAt: principal.IssuedAt, ExpiresAt: principal.ExpiresAt}, nil
	}
}

// RunDispatchLoop ticks the dispatcher on a fixed interval until ctx is done.
// The controller starts it next to the other consumer workers; a tick error is
// returned (the caller decides whether to report/restart).
func (a *AgentRuntime) RunDispatchLoop(ctx context.Context, interval time.Duration) error {
	if a == nil || a.Dispatcher == nil {
		return errors.New("assembly: AgentRuntime has no dispatcher")
	}
	if interval <= 0 {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if _, err := a.Dispatcher.Tick(ctx, 20); err != nil {
				return err
			}
		}
	}
}
