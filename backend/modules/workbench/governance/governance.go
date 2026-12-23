// axis: workbench.governance | root: T

// Package governance is the workbench's thin policy gate seam. It owns no gate
// implementation: admin access, resource ownership, feature flags and audit are
// all delegated to the capability ports injected through workbench/api/deps.go.
package governance

import (
	"context"
	"fmt"
	"strings"

	policysettingsapi "bashart/backend/capability/policysettings/api"
	"bashart/backend/modules/workbench/api"
)

type access interface {
	AllowAdmin(ctx context.Context, principal api.Principal) error
}

type resources interface {
	CheckReference(ctx context.Context, userID, resourceID, kind string) error
}

type features interface {
	Enabled(ctx context.Context, key string) (bool, error)
}

type audit interface {
	Record(ctx context.Context, actor, action, targetType, targetID, summary string, metadata map[string]string) error
}

// Deps are the four governance ports; none of them is implemented here.
type Deps struct {
	Access    access
	Resources resources
	Features  features
	Audit     audit
}

// T is the governance facade.
type T struct {
	access    access
	resources resources
	features  features
	audit     audit
}

// New validates the injected gate ports.
func New(deps Deps) (*T, error) {
	if deps.Access == nil || deps.Resources == nil || deps.Features == nil || deps.Audit == nil {
		return nil, fmt.Errorf("workbench/governance: Access, Resources, Features and Audit are required")
	}
	return &T{access: deps.Access, resources: deps.Resources, features: deps.Features, audit: deps.Audit}, nil
}

// RequireAdmin delegates the administrator decision to the injected access gate
// and requires the workbench feature switch to be explicitly enabled.
func (t *T) RequireAdmin(ctx context.Context, principal api.Principal) error {
	if strings.TrimSpace(principal.UserID) == "" || principal.OwnerKind != "user" {
		return fmt.Errorf("%w: a user principal is required", api.ErrDenied)
	}
	if err := t.access.AllowAdmin(ctx, principal); err != nil {
		return fmt.Errorf("%w: %w", api.ErrDenied, err)
	}
	return t.requireFeature(ctx, policysettingsapi.KeyWorkbenchEnabled)
}

// RequireSubmit enforces the global workbench switch and the per-kind switch
// before a submission can touch the task capability or persist anything. The
// feature gate reports a missing or unreadable setting as an error, so every
// configuration hole fails closed.
func (t *T) RequireSubmit(ctx context.Context, kind string) error {
	var kindKey string
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "image":
		kindKey = policysettingsapi.KeyWorkbenchImageEnabled
	case "video":
		kindKey = policysettingsapi.KeyWorkbenchVideoEnabled
	default:
		return fmt.Errorf("%w: kind must be image or video", api.ErrInvalid)
	}
	if err := t.requireFeature(ctx, policysettingsapi.KeyWorkbenchEnabled); err != nil {
		return err
	}
	return t.requireFeature(ctx, kindKey)
}

func (t *T) requireFeature(ctx context.Context, key string) error {
	enabled, err := t.features.Enabled(ctx, key)
	if err != nil {
		return fmt.Errorf("%w: feature switch %s is unavailable: %w", api.ErrUnavailable, key, err)
	}
	if !enabled {
		return fmt.Errorf("%w: %s is disabled", api.ErrDenied, key)
	}
	return nil
}

// CheckReferences delegates every ownership check to the assets-backed gate.
func (t *T) CheckReferences(ctx context.Context, userID string, refs []api.Reference) error {
	if strings.TrimSpace(userID) == "" {
		return fmt.Errorf("%w: user id is required", api.ErrInvalid)
	}
	for _, ref := range refs {
		if err := t.resources.CheckReference(ctx, userID, ref.ResourceID, ref.Kind); err != nil {
			return err
		}
	}
	return nil
}

// Record appends one administrative audit row through the audit-backed port.
func (t *T) Record(ctx context.Context, actor, action, targetType, targetID, summary string, metadata map[string]string) error {
	if strings.TrimSpace(actor) == "" || strings.TrimSpace(action) == "" {
		return fmt.Errorf("%w: audit actor and action are required", api.ErrInvalid)
	}
	return t.audit.Record(ctx, actor, action, targetType, targetID, summary, metadata)
}
