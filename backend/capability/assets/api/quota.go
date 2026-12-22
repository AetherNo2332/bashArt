package api

import (
	"time"
)

// Axis: the storage-quota admission vocabulary this capability mirrors. The quota
// status read model and the reservation request are one invariant: both describe
// one account's admission against the injected storagequota port.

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
