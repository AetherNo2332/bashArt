package bootstrap

import (
	sessioncontrolstore "yingce/backend/internal/agent/sessioncontrol/store"
)

// step17SessionControlHooks are the Host business callbacks used while a run is
// mutated. Persistence and transactions live in sessioncontrolstore.
type step17SessionControlHooks = sessioncontrolstore.Hooks
