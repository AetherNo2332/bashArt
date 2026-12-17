package assembly

import (
	"context"
	"errors"
	"fmt"
	"log"
	nethttp "net/http"
	"strings"
	"time"

	agentapi "bashart/backend/capability/agent/api"
	"bashart/backend/capability/agent/api/dto"
	agentstore "bashart/backend/capability/agent/store"
	agenthttp "bashart/backend/capability/agent/surface/http"
	"bashart/backend/capability/agent/surface/workerhttp"
	"bashart/backend/capability/agent/tasklease"
	"bashart/backend/capability/identity"
	taskapi "bashart/backend/capability/task/api"
)

const (
	// agentMaintenanceInterval is how often RunDispatchLoop runs the bounded
	// cleanup and pending control-lease release sweep by default.
	agentMaintenanceInterval = 30 * time.Second
	// agentMaintenanceLimit bounds the rows one sweep asks each store operation
	// to process. The next scheduled sweep continues from durable state.
	agentMaintenanceLimit = 50
	// agentMaintenanceMaxBackoff caps the in-loop retry delay after consecutive
	// maintenance failures. The delay is local to one RunDispatchLoop call, so
	// a restarted process re-scans immediately from durable state.
	agentMaintenanceMaxBackoff = 5 * time.Minute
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
	// Control is the worker control service. RunMaintenance uses it to retry
	// terminal Runs whose control-Task release failed.
	Control *workerhttp.StoreControl
	// ModelSteps is the runtime model-step port handed to the worker control
	// service. It wraps the real Task/Billing/provider runner with the
	// platform's read-only context providers so context reaches every model
	// step before any upstream call is quoted or made.
	ModelSteps workerhttp.ModelStepRunner
	// MaintenanceInterval and MaintenanceLimit configure the bounded sweep
	// RunDispatchLoop runs next to dispatch. Zero values use the assembly
	// defaults (30s and 50 rows); a nil/direct RunMaintenance call does not
	// depend on them.
	MaintenanceInterval time.Duration
	MaintenanceLimit    int
}

// agentIdentityOwnerGate is the trusted identity account gate wired into the
// agent store for new sends, promotions, claims and run starts. It mints the
// background principal for the durable owner and requires the live active
// status, so a suspended or disabled account is refused before any agent row
// is written. Request/model fields can never choose the owner.
type agentIdentityOwnerGate struct{ identity *identity.Module }

func (g agentIdentityOwnerGate) CheckActiveOwner(ctx context.Context, userID string) error {
	if g.identity == nil || strings.TrimSpace(userID) == "" {
		return errors.New("assembly: agent owner gate requires identity and an owner")
	}
	principal, err := g.identity.TaskPrincipal(ctx, userID)
	if err != nil {
		return err
	}
	if principal.UserID != userID || principal.Status != "active" {
		return fmt.Errorf("assembly: agent owner %s is not active", userID)
	}
	return nil
}

// agentTaskInFlight is the narrow capability/task read used by the cleanup
// occupancy port. *task.Module satisfies it in production; the assembly test
// supplies a fake to pin the owner-scoped read shape.
type agentTaskInFlight interface {
	InFlight(ctx context.Context, principal taskapi.Principal, target taskapi.Target) ([]taskapi.TaskSnapshot, error)
}

// agentTaskRunOccupancy adapts capability/task's public owner-scoped InFlight
// read into the agent store's cleanup port. It reads only Task's DTO surface and
// never a task table. The owner comes from the agent's durable owner field; the
// principal is only an owner-scoped read subject, not an authority, so cleanup
// still works after the account has been disabled.
type agentTaskRunOccupancy struct{ tasks agentTaskInFlight }

func (o agentTaskRunOccupancy) InFlightForRun(ctx context.Context, userID, runID string) (bool, error) {
	if o.tasks == nil || strings.TrimSpace(userID) == "" || strings.TrimSpace(runID) == "" {
		return false, errors.New("assembly: agent run occupancy requires the task module, an owner and a run")
	}
	snapshots, err := o.tasks.InFlight(ctx, taskapi.Principal{UserID: userID, OwnerKind: "user"},
		taskapi.Target{Kind: "agent", ID: userID})
	if err != nil {
		return false, err
	}
	for _, snap := range snapshots {
		if snap.BusinessRef == runID {
			return true, nil
		}
	}
	return false, nil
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
		OwnerGate:    agentIdentityOwnerGate{identity: p.Workbench.Slice1.Identity},
		RunOccupancy: agentTaskRunOccupancy{tasks: p.Workbench.Task},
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
		Send: send, HTTP: managementHandler, Definitions: definitions, Control: control,
		ModelSteps: contextSteps}, nil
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

// AgentMaintenanceReport is the bounded outcome of one RunMaintenance pass.
type AgentMaintenanceReport struct {
	// CleanedSessions counts soft-deleted sessions fully purged by this pass.
	CleanedSessions int
	// PendingReleasesConverged counts pending control-Task releases this pass
	// moved to a resolved trace ("released" or bounded "abandoned").
	PendingReleasesConverged int
}

// RunMaintenance runs one bounded, idempotent maintenance pass: it retries
// pending control-Task releases first, then purges soft-deleted sessions whose
// evidence is fully resolved. Both steps are driven only by durable state, so a
// stopped process resumes on its next call, and failed rows stay durable for
// retry. Errors are joined; a failure in one step does not skip the other.
func (a *AgentRuntime) RunMaintenance(ctx context.Context, limit int) (AgentMaintenanceReport, error) {
	if a == nil || a.Store == nil || a.Control == nil {
		return AgentMaintenanceReport{}, errors.New("assembly: AgentRuntime has no store/control for maintenance")
	}
	if limit <= 0 {
		limit = agentMaintenanceLimit
	}
	var report AgentMaintenanceReport
	var errs []error
	// Release convergence runs before cleanup so a run whose pending control
	// release just converged can be purged in this same pass.
	converged, releaseErr := a.Control.RetryPendingControlLeaseReleases(ctx, limit)
	report.PendingReleasesConverged = converged
	if releaseErr != nil {
		errs = append(errs, fmt.Errorf("retry pending control lease releases: %w", releaseErr))
	}
	cleaned, cleanupErr := a.Store.CleanupDeletedSessions(ctx, limit)
	report.CleanedSessions = cleaned
	if cleanupErr != nil {
		errs = append(errs, fmt.Errorf("cleanup deleted sessions: %w", cleanupErr))
	}
	return report, errors.Join(errs...)
}

// agentMaintenanceBackoff doubles the sweep interval after each consecutive
// failure, bounded by cap. State is local to one RunDispatchLoop call; a
// restarted process starts with a zero next-maintenance time and re-scans.
func agentMaintenanceBackoff(base time.Duration, failures int, cap time.Duration) time.Duration {
	if base <= 0 {
		base = time.Second
	}
	if cap < base {
		cap = base
	}
	if failures < 1 {
		failures = 1
	}
	delay := base
	for i := 1; i < failures; i++ {
		if delay >= cap/2 {
			return cap
		}
		delay *= 2
	}
	if delay > cap {
		return cap
	}
	return delay
}

// RunDispatchLoop ticks the dispatcher on a fixed interval until ctx is done and
// also runs the bounded maintenance sweep (pending control-lease release retry
// plus deleted-session cleanup). The first tick runs a sweep, so a restarted
// process re-scans durable state immediately. A maintenance failure is retried
// with a bounded exponential backoff held only inside this loop while dispatch
// keeps working; a dispatcher tick error is returned (the caller decides
// whether to report/restart).
func (a *AgentRuntime) RunDispatchLoop(ctx context.Context, interval time.Duration) error {
	if a == nil || a.Dispatcher == nil {
		return errors.New("assembly: AgentRuntime has no dispatcher")
	}
	if interval <= 0 {
		interval = time.Second
	}
	maintenanceInterval := a.MaintenanceInterval
	if maintenanceInterval <= 0 {
		maintenanceInterval = agentMaintenanceInterval
	}
	if maintenanceInterval < interval {
		maintenanceInterval = interval
	}
	limit := a.MaintenanceLimit
	if limit <= 0 {
		limit = agentMaintenanceLimit
	}
	backoffCap := agentMaintenanceMaxBackoff
	if backoffCap < maintenanceInterval {
		backoffCap = maintenanceInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var (
		failures        int
		nextMaintenance time.Time // zero value: sweep on the first tick
	)
	for {
		select {
		case <-ctx.Done():
			return nil
		case now := <-ticker.C:
			if _, err := a.Dispatcher.Tick(ctx, 20); err != nil {
				return err
			}
			if now.Before(nextMaintenance) {
				continue
			}
			report, err := a.RunMaintenance(ctx, limit)
			if err != nil {
				if ctx.Err() != nil {
					return nil
				}
				failures++
				delay := agentMaintenanceBackoff(maintenanceInterval, failures, backoffCap)
				nextMaintenance = now.Add(delay)
				log.Printf("assembly: agent maintenance failed (attempt %d, retry in %s): %v", failures, delay, err)
				continue
			}
			if failures > 0 || report.CleanedSessions > 0 || report.PendingReleasesConverged > 0 {
				log.Printf("assembly: agent maintenance cleaned=%d control_releases=%d",
					report.CleanedSessions, report.PendingReleasesConverged)
			}
			failures = 0
			nextMaintenance = now.Add(maintenanceInterval)
		}
	}
}
