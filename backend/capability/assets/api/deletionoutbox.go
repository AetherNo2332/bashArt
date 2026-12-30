// axis: assets.api.deletion-outbox | root: DeletionJob

package api

import (
	"time"
)

// DeletionJob is one row of the deletion outbox.
type DeletionJob struct {
	ID             string    `json:"id"`
	ResourceID     string    `json:"resource_id"`
	UserID         string    `json:"user_id"`
	ObjectKey      string    `json:"object_key"`
	Status         string    `json:"status"`
	Attempts       int       `json:"attempts"`
	NextAttemptAt  time.Time `json:"next_attempt_at"`
	LastError      string    `json:"last_error"`
	LeaseOwner     string    `json:"lease_owner"`
	LeaseExpiresAt time.Time `json:"lease_expires_at"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// DeletionJobPage is one page of deletion outbox rows plus its total.
type DeletionJobPage struct {
	Items    []DeletionJob `json:"items"`
	Total    int64         `json:"total"`
	Page     int           `json:"page"`
	PageSize int           `json:"page_size"`
}
