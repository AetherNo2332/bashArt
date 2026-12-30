// axis: assets.api.offload | root: OffloadJob

package api

import (
	"time"
)

// OffloadJob is one row of the OSS-offload outbox: a local copy waiting for a
// healthy object store, and its cleanup pass after the retention window.
type OffloadJob struct {
	ID             string    `json:"id"`
	ResourceID     string    `json:"resource_id"`
	UserID         string    `json:"user_id"`
	LocalPath      string    `json:"local_path"`
	Size           int64     `json:"size"`
	Status         string    `json:"status"`
	Attempts       int       `json:"attempts"`
	NextAttemptAt  time.Time `json:"next_attempt_at"`
	LastError      string    `json:"last_error"`
	LeaseOwner     string    `json:"lease_owner"`
	LeaseExpiresAt time.Time `json:"lease_expires_at"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// OffloadJobPage is one page of offload outbox rows plus its total.
type OffloadJobPage struct {
	Items    []OffloadJob `json:"items"`
	Total    int64        `json:"total"`
	Page     int          `json:"page"`
	PageSize int          `json:"page_size"`
}
