// axis: assets.api.offload | root: OffloadJob

package api

import (
	"time"
)

// OffloadJob is one row of the OSS-offload outbox: a local copy waiting for a
// healthy object store, and its cleanup pass after the retention window.
type OffloadJob struct {
	ID             string
	ResourceID     string
	UserID         string
	LocalPath      string
	Size           int64
	Status         string
	Attempts       int
	NextAttemptAt  time.Time
	LastError      string
	LeaseOwner     string
	LeaseExpiresAt time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// OffloadJobPage is one page of offload outbox rows plus its total.
type OffloadJobPage struct {
	Items    []OffloadJob
	Total    int64
	Page     int
	PageSize int
}
