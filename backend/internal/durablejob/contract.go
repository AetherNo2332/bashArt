package durablejob

import (
	"time"

	"gorm.io/gorm"
)

// Outcome is the terminal state a caller wants to commit.
type Outcome string

const (
	OutcomeSucceeded Outcome = "succeeded"
	OutcomeFailed    Outcome = "failed"
	OutcomeCancelled Outcome = "cancelled"
)

// Columns maps the logical job fields onto a domain-owned table.
// Required columns are validated by ValidateTable.
type Columns struct {
	ID             string
	Status         string
	Attempts       string
	NextAttemptAt  string
	LeaseOwner     string
	LeaseExpiresAt string
	ClaimToken     string
	ClaimEpoch     string
	UpdatedAt      string
	FinishedAt     string
	LastErrorCode  string
	LastError      string
}

// Statuses maps the durablejob lifecycle onto the domain's own status values.
// Claimable must not contain Running; expired Running rows are claimable by the
// lease predicate. Retry must be one of Claimable.
type Statuses struct {
	Claimable []string
	Running   string
	Retry     string
	Succeeded string
	Failed    string
	Cancelled string
}

// Table describes a domain table without taking ownership of its payload,
// priority, business status machine, or indexes.
type Table struct {
	Name     string
	Columns  Columns
	Statuses Statuses
	OrderBy  []string
}

// Lease is the fencing token returned by Claim/ClaimNext.
type Lease struct {
	JobID     string
	Owner     string
	Token     string
	Epoch     int64
	Attempt   int
	ExpiresAt time.Time
}

// Assignment is a business column write. Core lifecycle columns are rejected.
type Assignment struct {
	Column string
	Value  any
}

// Filter adds domain predicates only. It must not change ordering or limits.
type Filter func(*gorm.DB) *gorm.DB

type ClaimOptions struct {
	Owner    string
	LeaseTTL time.Duration
	Now      time.Time
	Filter   Filter
}

// Store owns the mechanical claim/lease/terminal protocol for one database.
type Store struct {
	db      *gorm.DB
	dialect string
}
