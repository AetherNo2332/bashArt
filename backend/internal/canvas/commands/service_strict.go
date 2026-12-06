package commands

import (
	"errors"
	"strings"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/repository"
)

var (
	// ErrAuthorizeRequired means a command service was built without the
	// authorization dependency. Production composition roots must use
	// NewServiceStrict and treat this as a construction failure.
	ErrAuthorizeRequired = errors.New("canvas commands: authorize is required")
	// ErrRepositoryRequired means a command service was built without storage.
	ErrRepositoryRequired = errors.New("canvas commands: repository is required")
)

// NewServiceStrict builds the production command service. Unlike NewService it
// refuses to construct a service that would silently fall back to the legacy
// self-owner check when no authorizer is wired.
func NewServiceStrict(repo *repository.Repository, options ServiceOptions) (*Service, error) {
	if repo == nil {
		return nil, ErrRepositoryRequired
	}
	if options.Authorize == nil {
		return nil, ErrAuthorizeRequired
	}
	return NewService(repo, options), nil
}

// principalAllowsCanvasScope decides the coarse capability gate that runs
// before the transaction authorizer. Authz-minted principals carry
// Capabilities and are decided by capability only; legacy principals without a
// capability snapshot keep their scope strings until ID-08 removes them.
func principalAllowsCanvasScope(p identity.Principal, scope string) bool {
	if !p.Capabilities.Empty() {
		capability, ok := capabilityForScope(scope)
		return ok && p.HasCapability(capability)
	}
	return p.HasScope(scope)
}

func capabilityForScope(scope string) (identity.Capability, bool) {
	switch strings.TrimSpace(scope) {
	case "canvas.read":
		return identity.CapabilityRead, true
	case "canvas.write":
		return identity.CapabilityWrite, true
	default:
		return "", false
	}
}
