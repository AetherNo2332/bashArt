// axis: generation.submission | root: T

package submission

import (
	"bashart/backend/capability/generation/api"
	"bashart/backend/capability/generation/submission/internal"
)

// Deps is empty: submission freezing is deterministic and independent of IO.
type Deps struct{}

// T applies the capability profile and returns a deep immutable snapshot.
type T struct {
	inner *internal.T
}

// New builds the freeze rule.
func New(deps Deps) (*T, error) {
	inner, err := internal.New(internal.Deps{})
	if err != nil {
		return nil, err
	}
	return &T{inner: inner}, nil
}

// Freeze validates the profile, operation, references, options and resolution
// tolerance, then returns the immutable snapshot and fingerprint.
func (t *T) Freeze(spec *api.CapabilitySpec, request api.SubmissionRequest, capabilityVersion int64) (api.FrozenSubmission, error) {
	return t.inner.Freeze(spec, request, capabilityVersion)
}
