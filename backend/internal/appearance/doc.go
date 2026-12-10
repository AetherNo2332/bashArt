// Package appearance owns the administrator-configured brand, skin, update
// announcement, Live2D and Agent avatar-bundle contracts.
//
// It owns defaults, validation, setting changes and asset publication rules.
// Persistence, authorization, audit and media access use narrow ports wired
// by cmd/server. The shared resource lock remains owned by the host.
package appearance
