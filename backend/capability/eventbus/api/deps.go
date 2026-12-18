package api

// Deps is the complete dependency statement of the eventbus capability. The
// in-process hub has no external ports; the single Deps argument keeps New's
// shape stable if an optional backplane is ever promoted to a real port.
type Deps struct{}
