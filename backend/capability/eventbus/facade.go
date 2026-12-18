// Package eventbus is the generic in-process wake bus capability. The domain
// root is a thin aggregate: it exposes public aliases only.
package eventbus

import "bashart/backend/capability/eventbus/api"

// Public aliases only: no logic, no state, no branches (facade.go discipline).
type (
	Bus     = api.Bus
	Message = api.Message
)
