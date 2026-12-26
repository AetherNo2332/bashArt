// axis: assets.api.deletion | root: ResourceOutcome

package api

// ResourceOutcome classifies one requested resource in a delete, trash or
// restore call. Outcome is one of the Outcome* constants; Reason is a stable
// machine-readable cause code ("" for a plain success).
type ResourceOutcome struct {
	ResourceID string `json:"resource_id"`
	Outcome    string `json:"outcome"`
	Reason     string `json:"reason"`
}

// Outcome values of ResourceOutcome.Outcome.
const (
	OutcomeDeleted    = "deleted"
	OutcomeTrashed    = "trashed"
	OutcomeRestored   = "restored"
	OutcomeFailed     = "failed"
	OutcomeReferenced = "referenced"
	OutcomeNotFound   = "not_found"
)

// Reason values of ResourceOutcome.Reason and of ErrDeletionPending. They are
// stable wire tokens; callers branch on them, never on an error string.
const (
	ReasonReferenced         = "referenced"
	ReasonNotFound           = "not_found"
	ReasonDeleteFailed       = "delete_failed"
	ReasonDeleteCommitFailed = "delete_commit_failed"
	ReasonDeletionPending    = "deletion_pending"
	ReasonAlreadyTrashed     = "already_trashed"
	ReasonAlreadyActive      = "already_active"
)

// DeleteResult reports which resources were removed and which were kept because
// the physical delete failed (their outbox job is now failed and retrying).
// Referenced lists the resources that were skipped because a reference still
// points at them: only the shared resources are left out, every other target
// of the same call is still deleted (the old purge semantics). NotFound lists
// targets that do not exist or do not belong to the caller (never confirmed as
// existing). Outcomes classifies every requested id (deleted / failed /
// referenced / not_found) with a stable reason, in request order.
type DeleteResult struct {
	Deleted    []string          `json:"deleted"`
	Failed     []string          `json:"failed"`
	Referenced []string          `json:"referenced"`
	NotFound   []string          `json:"not_found"`
	Outcomes   []ResourceOutcome `json:"outcomes"`
	// References carries the consumer detail for the resources that stayed
	// referenced (kind/id/title), capped and totaled by the HTTP surface.
	References []ResourceReference `json:"references"`
	// ReferenceTotal is the full count of reference details before the wire
	// cap; the surface keeps the first four for the summary.
	ReferenceTotal int `json:"reference_total"`
}

// TrashResult is the classified outcome of moving resources into the recycle
// bin. Trashed lists resources whose row now carries the trash seal; Failed
// lists resources already owned by a failed deletion retry; Referenced lists
// resources left active because a reference still points at them; NotFound
// lists missing or foreign ids. Outcomes classifies every requested id in
// request order.
type TrashResult struct {
	Trashed    []string          `json:"trashed"`
	Failed     []string          `json:"failed"`
	Referenced []string          `json:"referenced"`
	NotFound   []string          `json:"not_found"`
	Outcomes   []ResourceOutcome `json:"outcomes"`
}

// RestoreResult is the classified outcome of restoring resources from the
// recycle bin. Restored lists resources that are active again (restoring an
// already active resource is an idempotent restore); Failed lists resources
// whose hard delete failed and is owned by the deletion outbox; NotFound lists
// missing or foreign ids. Outcomes classifies every requested id in request
// order.
type RestoreResult struct {
	Restored []string          `json:"restored"`
	Failed   []string          `json:"failed"`
	NotFound []string          `json:"not_found"`
	Outcomes []ResourceOutcome `json:"outcomes"`
}

// ResourceReference is one durable consumer binding or catalog reference of a
// referenced resource, surfaced for the admin delete arbitration. Title is the
// asset name when the catalog owns the reference; it is empty when only the
// external RefChecker knows about the reference (no title is fabricated).
type ResourceReference struct {
	ResourceID string `json:"resource_id"`
	Kind       string `json:"kind"`
	ID         string `json:"id"`
	Title      string `json:"title"`
}
