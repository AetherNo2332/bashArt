// Package internal holds the retention job's constants and the pure cutoff rule.
package internal

import "time"

// Window is the retention window: 90 days of delivery log rows.
const Window = 90 * 24 * time.Hour

// LeaseTTL bounds how long one instance may hold the sweep lease.
const LeaseTTL = 5 * time.Minute

// LeaseKey is the shared distributed lock key.
const LeaseKey = "bashart:identity:retention:sweep"

// Cutoff is the exclusive timestamp the purge uses.
func Cutoff(now time.Time) time.Time { return now.UTC().Add(-Window) }
