package api

import (
	"time"
)

// Axis: the storage-quota admission vocabulary this capability mirrors. The quota
// status read model and the reservation request are one invariant: both describe
// one account's admission against the injected storagequota port.

// DeleteResult reports which resources were removed and which were kept because
// the physical delete failed (their outbox job is now failed and retrying).
// Referenced lists the resources that were skipped because a reference still
// points at them: only the shared resources are left out, every other target
// of the same call is still deleted (the old purge semantics). NotFound lists
// targets that do not exist or do not belong to the caller (never confirmed as
// existing). Outcomes classifies every requested id (deleted / failed /
// referenced / not_found) with a stable reason, in request order.
// QuotaStatus is the read model handed back by the injected storagequota
// port. Fields mirror the storagequota contract; assembly maps the capability's
// own status into this shape.
type QuotaStatus struct {
	UserID           string
	UsedBytes        int64
	ReservedBytes    int64
	EffectiveBytes   int64
	BaseBytes        int64
	DailyUsedBytes   int64
	DailyBudgetBytes int64
	OverLimitSince   time.Time
	OverLimit        bool
	GraceExpired     bool
	ReadOnly         bool
}

// ReserveRequest is the identity and size of one upload being reserved.
type ReserveRequest struct {
	UserID    string
	UploadKey string
	SizeBytes int64
}
