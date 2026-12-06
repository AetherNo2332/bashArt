// Package identity contains the global, storage-free identity value types.
//
// Principals and grants are minted only by the authz layer (task execution
// leases stay in task). Consumers must never reconstruct identity values from
// user IDs, owner IDs, bindings, request bodies, metadata, cookies, or
// persisted rows, and must never grow a consumer-local fallback identity or
// authorization implementation. Missing identity, owner, target, capability,
// epoch, or a matching registered authorizer always fails closed.
//
// Principal.ID, Principal.OwnerID, Principal.Scopes, OwnerScopes, and
// Principal.HasScope are legacy compatibility only. New code must use
// Actor/Owner/Capabilities and the authz factories; new call sites that mint
// owner-wide principals are architecture violations.
package identity
