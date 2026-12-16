package api

import "time"

// Deps is the complete dependency statement of capability/channeladmin.
type Deps struct {
	Store Store
	Audit Audit
	Now   func() time.Time
	NewID func() (string, error)
	// AllowInsecureBaseURL and AllowedProxyHosts are explicit construction-time
	// policy values (default false/empty). They exist so a composition root can
	// test or run an internal gateway without weakening the default URL policy.
	AllowInsecureBaseURL bool
	AllowedProxyHosts    []string
}
