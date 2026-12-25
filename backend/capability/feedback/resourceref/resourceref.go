// axis: feedback.resourceref | root: T

// Package resourceref is the delete-arbitration read projection over feedback
// attachments: it answers whether any feedback row still names one stored
// resource.
//
// It is a system-level existence check, not a caller-facing read: it takes no
// caller, returns no content and grants nothing. The caller (capability/assets
// deletion arbitration) has already verified ownership and only uses the answer
// to decide whether physical deletion is safe. Resource ids are globally
// unique, so any owner's live feedback still naming one must keep the bytes.
//
// A read error is returned untouched so the arbiter fails closed instead of
// treating an unreadable table as "not referenced".
package resourceref

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"bashart/backend/capability/feedback/api"
)

// source is the narrow persistence read this projection needs.
type source interface {
	ResourceReferenced(ctx context.Context, resourceID string) (bool, error)
}

// Deps is the projection's complete dependency statement.
type Deps struct {
	Source source
}

// T is the projection facade. Its only field is an immutable port reference, so
// every method is safe for concurrent use.
type T struct {
	source source
}

// New validates the port and freezes it.
func New(deps Deps) (*T, error) {
	if deps.Source == nil {
		return nil, errors.New("feedback/resourceref: Deps.Source is required")
	}
	return &T{source: deps.Source}, nil
}

// ResourceReferenced reports whether any feedback row still lists resourceID as
// an attachment. A blank id is not a reference.
func (t *T) ResourceReferenced(ctx context.Context, resourceID string) (bool, error) {
	resourceID = strings.TrimSpace(resourceID)
	if resourceID == "" {
		return false, nil
	}
	referenced, err := t.source.ResourceReferenced(ctx, resourceID)
	if err != nil {
		return false, fmt.Errorf("feedback/resourceref: read attachments: %w", err)
	}
	return referenced, nil
}

var _ api.ResourceReferenceCheck = (*T)(nil)
