package assembly

import (
	"context"
	"net/http"
	"time"

	"bashart/backend/capability/audit"
	auditapi "bashart/backend/capability/audit/api"
	auditstore "bashart/backend/capability/audit/store"
	auditsurface "bashart/backend/capability/audit/surface/http"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/redact"
	"bashart/backend/foundation/sqldb"
)

// wireAudit adapts the audit store to the capability's declared port.
//
// The compile-time assertion records that the audit module is the injected
// governance sink itself: billing and payment name foundation/audit.Sink in
// their Deps and receive this module with no adapter in between.
var _ auditmodel.Sink = (*audit.Module)(nil)

func wireAudit(handle *sqldb.DB, now func() time.Time, newID func() (string, error),
	authorize func(context.Context, *http.Request) (string, error)) (*audit.Module, http.Handler, error) {
	store, err := auditstore.New(auditstore.Deps{
		DB: handle,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.audit.store", "audit store wiring failed", err)
	}
	module, err := audit.New(auditapi.Deps{Journal: store, Now: now, NewID: newID, Redact: redact.Scrub})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.audit", "audit module wiring failed", err)
	}
	handler, err := auditsurface.New(auditsurface.Deps{Recorder: module, Authorize: authorize})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.audit.surface", "audit http wiring failed", err)
	}
	return module, handler, nil
}
