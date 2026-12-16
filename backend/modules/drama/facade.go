// Package drama is the short-drama production domain. Its root composes the
// catalog, versioning, progress, scheduling, billing, prompt and delivery
// invariants into one thin service boundary over api.Store and injected ports.
package drama

import "bashart/backend/modules/drama/api"

// Public aliases only; no logic or state at the domain root.
type (
	Module         = dramaModule
	Caller         = api.Caller
	Work           = api.Work
	WorkSettings   = api.WorkSettings
	Chapter        = api.Chapter
	ChapterInput   = api.ChapterInput
	Episode        = api.Episode
	Shot           = api.Shot
	Version        = api.Version
	Job            = api.Job
	BillingItem    = api.BillingItem
	Receipt        = api.Receipt
	Package        = api.Package
	ExportArtifact = api.ExportArtifact
	Confirmation   = api.Confirmation
	Cut            = api.Cut
)
