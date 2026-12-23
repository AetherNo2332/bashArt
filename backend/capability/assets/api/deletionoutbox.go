// axis: assets.api.deletion-outbox | root: DeletionJob

package api

import (
	"time"
)

// DeletionJob is one row of the deletion outbox.
type DeletionJob struct {
	ID             string
	ResourceID     string
	UserID         string
	ObjectKey      string
	Status         string
	Attempts       int
	NextAttemptAt  time.Time
	LastError      string
	LeaseOwner     string
	LeaseExpiresAt time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// DeletionJobPage is one page of deletion outbox rows plus its total.
type DeletionJobPage struct {
	Items    []DeletionJob
	Total    int64
	Page     int
	PageSize int
}
