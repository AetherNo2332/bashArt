package api

// Deps is intentionally empty. Time is passed explicitly to polling methods so
// there is no hidden clock and no package-level mutable singleton.
type Deps struct {
	// Cache is optional. The core engine stays stateless when it is nil.
	Cache ProfileCache
}
