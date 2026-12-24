// axis: none
package api

import "bashart/backend/foundation/errclass"

// Classified error sentinels. Every sentinel is built through errclass so the
// HTTP surface can map classes and codes without parsing error strings.
var (
	ErrInvalidInput        = errclass.NewError(errclass.ClassInvalid, "providercatalog.invalid_input", "invalid provider catalog input")
	ErrNotFound            = errclass.NewError(errclass.ClassNotFound, "providercatalog.not_found", "catalog provider not found")
	ErrConflict            = errclass.NewError(errclass.ClassConflict, "providercatalog.conflict", "channel conflicts with an existing record")
	ErrUnavailable         = errclass.NewError(errclass.ClassUnavailable, "providercatalog.unavailable", "provider catalog is unavailable")
	ErrUpstreamUnavailable = errclass.NewError(errclass.ClassUnavailable, "providercatalog.unavailable", "upstream provider is unavailable")
	ErrInvalidCredentials  = errclass.NewError(errclass.ClassUnavailable, "providercatalog.invalid_credentials", "upstream rejected the API key")
	ErrForbidden           = errclass.NewError(errclass.ClassDenied, "providercatalog.forbidden", "administrator authorization is required")
)
