// axis: none

// Package api is the only public surface of capability/affiliate: the
// affiliate policy keys, the value types, the outward contract interfaces and
// the error classification. It exports no functions, no entities and no store
// types.
//
// This file is the orientation of the package: every capability axis lives in
// its own file, and each file answers "which axis do I own":
//
//	policy.go            affiliate policy snapshot axis
//	binding.go           referred-user binding axis
//	commission.go        commission rule axis
//	credit.go            billing ledger credit axis
//	commissionlisting.go commission record listing axis
//	referral.go         referral read axis
//	admin.go             administrator promoter axis
package api
