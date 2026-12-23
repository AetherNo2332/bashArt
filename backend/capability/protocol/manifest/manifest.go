// axis: protocol.manifest | root: T

package manifest

import (
	"bashart/backend/capability/protocol/api"
	"bashart/backend/capability/protocol/manifest/internal"
)

// Deps is the declarative manifest document supplied by an installer.
type Deps struct {
	Data []byte
}

// T is a parsed manifest that has not yet been added to a registry.
type T struct {
	inner *internal.T
}

// New validates and parses one manifest document.
func New(deps Deps) (*T, error) {
	inner, err := internal.New(internal.Deps{Data: deps.Data})
	if err != nil {
		return nil, err
	}
	return &T{inner: inner}, nil
}

// Adapter builds the immutable adapter described by the manifest.
func (t *T) Adapter() (api.Adapter, error) { return t.inner.Adapter() }
