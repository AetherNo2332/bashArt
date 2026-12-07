// Package appearance owns the administrator-configured brand, skin, update
// announcement, Live2D and Agent avatar-bundle contracts.
//
// Owner: the appearance capability. It holds DTOs, defaults and pure
// validation/projection rules only.
//
// Non-goals: this package never touches persistence, resource storage, object
// storage, HTTP handlers, authorization or the Service composition root.
// Reading and writing the "appearance" system setting, probing whether a
// resource still exists and serving asset bytes stay in internal/app Service
// methods until the composition root moves to cmd/server.
package appearance
