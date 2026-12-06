// Package identity contains the global, storage-free identity value types.
//
// Consumers must receive a Principal, OwnerScope, Capability, or Grant from
// the authz layer (or an ExecutionLease from task). They must never construct
// identity values from request fields, persisted bindings, or bare user IDs,
// and must never grow a consumer-local owner/authorization implementation as a
// temporary fallback.
//
// The legacy fields on Principal and OwnerScopes are compatibility only. New
// code must use Actor/Owner/Capabilities and the authz factories; new call sites
// that mint owner-wide principals are architecture violations.
package identity
