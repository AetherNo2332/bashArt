package scopeauthz

import "time"

// MaxResolvedOwners is the hard cap on owner references in one access request: a
// request cannot fan out into an unbounded owner resolution.
const MaxResolvedOwners = 100

// DecisionTTL is the longest a principal may stay authoritative before the
// decision must be re-derived.
const DecisionTTL = 5 * time.Minute
