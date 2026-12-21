// Package manifests exposes the generated protocol capability declarations.
// The JSON files beside this package are the single source of truth; the
// generated function is compiled into the binary so no runtime file IO is
// required.
package manifests

// Deps is empty: declarations are generated at build time, not injected.
type Deps struct{}

// T is the zero-value handle for the generated declaration set.
type T struct{}

// New is the package's constructor; the generated set has no dependencies.
func New(deps Deps) (T, error) { return T{}, nil }

// Documents returns the generated declaration documents in byte-stable order.
func Documents() [][]byte { return documents() }
