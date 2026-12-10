// Package modelaccess holds the shared model-access policy: how an account's
// role and status become an authz principal, and how a user group's channel
// visibility, price override, and multiplier are decided.
//
// It is a pure policy package: it may read model structs, but it never touches
// storage, HTTP, or the app service. Consumers migrate to it later; keeping the
// decision here means they stop re-deriving the same rules by hand.
package modelaccess
