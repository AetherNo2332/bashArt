// Canvas wiring lives here, in the composition root: the only place allowed to
// know the concrete store, the identity authorizer and the wake bus. The canvas
// domain itself names none of them — it declares Store / Authorizer / ChangeSink
// / ChangeSource ports and receives implementations through api.Deps.
package assembly

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"bashart/backend/capability/eventbus"
	eventbusapi "bashart/backend/capability/eventbus/api"
	"bashart/backend/capability/identity"
	identityapi "bashart/backend/capability/identity/api"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/modules/canvas"
	canvasapi "bashart/backend/modules/canvas/api"
	canvasstore "bashart/backend/modules/canvas/store"
	canvashttp "bashart/backend/modules/canvas/surface/http"
)

// Compile-time proof that the identity capability satisfies canvas's authorizer
// port with zero translation: Principal / AccessRequest / Capability are aliases
// of the same foundation/identity types on both sides. Any drift in the port
// signature breaks here instead of at request time.
var _ canvasapi.Authorizer = (*identity.Module)(nil)

// Compile-time proof that the canvas module itself is the delete-arbitration
// reference projection the assembly checker consumes (no adapter).
var _ canvasapi.ResourceReferenceCheck = (*canvas.Module)(nil)

// canvasTopicPrefix namespaces one wake topic per canvas, so a publish only
// reaches the subscribers of that canvas. Topics and payloads are opaque to the
// bus: the command log stays the sole authority and the wake is only a hint.
const canvasTopicPrefix = "canvas:"

// canvasChangeSink is the ChangeSink adapter: a committed change wakes
// subscribers through the generic eventbus. It is fire-and-forget by contract —
// the command log (Store.Command / Store.History) is the authority, so a
// publish failure never turns a committed write into a failed one and never
// adds an event table.
type canvasChangeSink struct {
	bus *eventbus.Module
}

func (s canvasChangeSink) Publish(ctx context.Context, canvasID string, c canvasapi.Change) error {
	payload, err := json.Marshal(c)
	if err != nil {
		return errclass.Wrap(errclass.ClassInternal, "assembly.canvas.sink", "encode canvas change failed", err)
	}
	if err := s.bus.Publish(ctx, eventbusapi.Message{Topic: canvasTopicPrefix + canvasID, Payload: payload}); err != nil {
		return errclass.Wrap(errclass.ClassInternal, "assembly.canvas.sink", "publish canvas change failed", err)
	}
	return nil
}

// canvasChangeSource is the ChangeSource adapter: it turns the eventbus
// subscription of one canvas topic into a coalescing wake channel. The channel
// closes when ctx ends or the bus subscription closes.
type canvasChangeSource struct {
	bus *eventbus.Module
}

func (s canvasChangeSource) Watch(ctx context.Context, canvasID string) (<-chan struct{}, error) {
	messages, err := s.bus.Subscribe(ctx, canvasTopicPrefix+canvasID)
	if err != nil {
		return nil, err
	}
	wake := make(chan struct{}, 1)
	go func() {
		defer close(wake)
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-messages:
				if !ok {
					return
				}
				select {
				case wake <- struct{}{}:
				default:
				}
			}
		}
	}()
	return wake, nil
}

// wireCanvas builds the canvas domain graph: a SQL store over the canvas_*
// tables, the identity capability as the authorizer (directly, no adapter), and
// the generic eventbus as the wake seam for changes. The authorizer requires
// "canvas" to be among the identity scopes registered by the process shell (see
// IdentityDeps.Scopes).
func wireCanvas(handle *sqldb.DB, identityModule *identity.Module, catalog canvasapi.ModelCatalog, now func() time.Time) (*canvas.Module, http.Handler, error) {
	store, err := canvasstore.New(canvasstore.Deps{
		DB: handle,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.canvas.store", "canvas store wiring failed", err)
	}
	if identityModule == nil {
		return nil, nil, errclass.NewError(errclass.ClassInternal, "assembly.canvas", "identity authorizer is required (fail-closed)")
	}
	bus, err := eventbus.New(eventbusapi.Deps{})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.canvas.bus", "eventbus wiring failed", err)
	}
	module, err := canvas.New(canvasapi.Deps{
		Store:        store,
		Directory:    store,
		References:   store,
		Authorizer:   identityModule,
		ChangeSink:   canvasChangeSink{bus: bus},
		ChangeSource: canvasChangeSource{bus: bus},
		Catalog:      catalog,
		Now:          now,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.canvas", "canvas module wiring failed", err)
	}
	handler, err := canvashttp.New(canvashttp.Deps{
		Reader:    module,
		Writer:    module,
		Lifecycle: module,
		Subscribe: module,
		Principal: func(r *http.Request) (canvasapi.Principal, error) {
			return resolveRequestPrincipal(identityModule, r)
		},
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.canvas.surface", "canvas http wiring failed", err)
	}
	return module, handler, nil
}

// canvasTargetResolver binds a task control grant for a canvas target. The
// target's owner fact belongs to the canvas domain: the resolver asks the
// canvas read façade (as the submitting principal) whether the canvas exists
// and is owned by the caller; anything else fails closed. Non-canvas kinds are
// delegated to the workbench resolver unchanged.
type canvasTargetResolver struct {
	canvas apiCanvasReader
	base   workbenchTargetResolver
}

// apiCanvasReader is the narrow read method the resolver needs from canvas.
type apiCanvasReader interface {
	Canvas(ctx context.Context, p identityapi.Principal, canvasID string) (canvasapi.View, error)
}

func (r canvasTargetResolver) ResolveTarget(ctx context.Context, principal taskapi.Principal, target taskapi.Target) (string, int64, error) {
	if target.Kind != canvasapi.TargetCanvas {
		return r.base.ResolveTarget(ctx, principal, target)
	}
	if r.canvas == nil {
		return "", 0, errclass.NewError(errclass.ClassInternal, "assembly.canvas.target", "canvas target resolver is not wired")
	}
	canvasID := strings.TrimSpace(target.ID)
	if canvasID == "" {
		return "", 0, errclass.NewError(errclass.ClassInternal, "assembly.canvas.target", "canvas target id is required")
	}
	caller := identityapi.Principal{
		UserID: principal.UserID, SessionID: principal.SessionID, OwnerKind: principal.OwnerKind,
		Actor: principal.Actor, Role: principal.Role, Status: principal.Status,
		IssuedAt: principal.IssuedAt, ExpiresAt: principal.ExpiresAt,
	}
	for _, capability := range principal.Capabilities {
		caller.Capabilities = append(caller.Capabilities, identityapi.Capability(capability))
	}
	if _, err := r.canvas.Canvas(ctx, caller, canvasID); err != nil {
		return "", 0, errclass.Wrap(errclass.ClassDenied, "assembly.canvas.target", "canvas target is not owned by the caller", err)
	}
	return principal.UserID, 1, nil
}

// compile-time proof that *canvas.Module satisfies the narrow reader.
var _ apiCanvasReader = (*canvas.Module)(nil)
