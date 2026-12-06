// Package access is the public boundary for resource access and delivery decisions.
//
// The package owns access policy, delivery DTOs, and the resource delivery
// descriptor. ResourceStream remains in package assets because byte streaming
// is also used outside access decisions.
package access
