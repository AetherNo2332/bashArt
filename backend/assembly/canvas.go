// Canvas wiring lives here, in the composition root: the only place allowed to
// know the concrete store, the identity authorizer and the change bus. The canvas
// domain itself names none of them — it declares Store / Authorizer / ChangeSink
// ports and receives implementations through api.Deps.
package assembly

import (
	"context"
	"database/sql"
	"encoding/json"

	"bashart/backend/capability/identity"
	"bashart/backend/foundation/errclass"
	"bashart/backend/modules/canvas"
	canvasapi "bashart/backend/modules/canvas/api"
	canvasstore "bashart/backend/modules/canvas/store"
)

// Compile-time proof that the identity capability satisfies canvas's authorizer
// port with zero translation: Principal / AccessRequest / Capability are aliases
// of the same foundation/identity types on both sides. Any drift in the port
// signature breaks here instead of at request time.
var _ canvasapi.Authorizer = (*identity.Module)(nil)

// canvasSink is the ChangeSink adapter: a committed change wakes subscribers via
// the shared pub/sub seam. It is fire-and-forget by contract — the command log
// (Store.Command / Store.History) is the authority, so a publish failure never
// turns a committed write into a failed one and never adds an event table.
type canvasSink struct {
	kv      KV
	channel string
}

func (s canvasSink) Publish(ctx context.Context, c canvasapi.Change) error {
	payload, err := json.Marshal(c)
	if err != nil {
		return errclass.Wrap(errclass.ClassInternal, "assembly.canvas.sink", "encode canvas change failed", err)
	}
	return s.kv.Publish(ctx, s.channel, string(payload))
}

// wireCanvas builds the canvas domain graph: a SQL store over the canvas_* tables,
// the identity capability as the authorizer (directly, no adapter), and the KV
// pub/sub seam as the change sink. The authorizer requires "canvas" to be among
// the identity scopes registered by the process shell (see IdentityDeps.Scopes).
func wireCanvas(db *sql.DB, dialect string, kv KV, identityModule *identity.Module) (*canvas.Module, error) {
	store, err := canvasstore.New(canvasstore.Deps{
		DB:      canvasstore.WrapSQL(db),
		Dialect: canvasstore.Dialect(dialect),
	})
	if err != nil {
		return nil, errclass.Wrap(errclass.ClassInternal, "assembly.canvas.store", "canvas store wiring failed", err)
	}
	if identityModule == nil {
		return nil, errclass.NewError(errclass.ClassInternal, "assembly.canvas", "identity authorizer is required (fail-closed)")
	}
	module, err := canvas.New(canvasapi.Deps{
		Store:      store,
		Authorizer: identityModule,
		ChangeSink: canvasSink{kv: kv, channel: "canvas.changes"},
	})
	if err != nil {
		return nil, errclass.Wrap(errclass.ClassInternal, "assembly.canvas", "canvas module wiring failed", err)
	}
	return module, nil
}
