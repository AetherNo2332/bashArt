package feedback

import "bashart/backend/capability/feedback/api"

// Facade aliases the capability's public types and vocabulary. The capability
// root exposes only this file; assembly and other domains depend on the api
// contract, never on the subpackage or store packages.

type (
	Feedback            = api.Feedback
	FeedbackPage        = api.FeedbackPage
	MyFeedbackQuery     = api.MyFeedbackQuery
	AdminFeedbackQuery  = api.AdminFeedbackQuery
	SubmitFeedbackInput = api.SubmitFeedbackInput
	HandleFeedbackInput = api.HandleFeedbackInput
)

// Feedback kind vocabulary.
const (
	KindBug         = api.KindBug
	KindFeature     = api.KindFeature
	KindImprovement = api.KindImprovement
	KindOther       = api.KindOther
)

// Feedback lifecycle vocabulary.
const (
	StatusPending    = api.StatusPending
	StatusProcessing = api.StatusProcessing
	StatusResolved   = api.StatusResolved
	StatusClosed     = api.StatusClosed
)
