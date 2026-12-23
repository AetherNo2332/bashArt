// axis: workbench.batch | root: T

// Package batch owns the workbench batch grouping vocabulary. The rules are
// pure: the store enforces the unique slot, while this package decides whether
// a slot is valid and whether a replay is identical or conflicting.
package batch

import (
	"fmt"
	"strings"

	"bashart/backend/modules/workbench/api"
)

// Deps is intentionally empty; the batch rules have no IO.
type Deps struct{}

// T is the stateless batch rule facade.
type T struct{}

// New freezes the empty dependency statement.
func New(deps Deps) (*T, error) { _ = deps; return &T{}, nil }

// Validate enforces 8..64 id characters from [A-Za-z0-9_-], count 1..20 and
// 0 <= index < count.
func (t *T) Validate(batch *api.Batch) error {
	if batch == nil {
		return nil
	}
	id := strings.TrimSpace(batch.ID)
	if id != batch.ID || len(id) < 8 || len(id) > 64 {
		return fmt.Errorf("%w: batch id must be 8..64 characters", api.ErrInvalid)
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return fmt.Errorf("%w: batch id contains an invalid character", api.ErrInvalid)
		}
	}
	if batch.Count < 1 || batch.Count > 20 {
		return fmt.Errorf("%w: batch count must be 1..20", api.ErrInvalid)
	}
	if batch.Index < 0 || batch.Index >= batch.Count {
		return fmt.Errorf("%w: batch index must be in [0,count)", api.ErrInvalid)
	}
	return nil
}

// Decide answers a replay of an existing (user_id,batch_id,batch_index) slot.
// Same request hash is a replay; any different hash is a batch conflict.
func (t *T) Decide(storedHash, newHash string) (bool, error) {
	if strings.TrimSpace(storedHash) == "" || strings.TrimSpace(newHash) == "" {
		return false, fmt.Errorf("%w: request hashes are required", api.ErrInvalid)
	}
	if storedHash == newHash {
		return true, nil
	}
	return false, api.ErrBatchConflict
}
