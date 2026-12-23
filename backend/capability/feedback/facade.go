package feedback

import "bashart/backend/capability/feedback/api"

// Facade aliases the capability's public types, contracts and vocabulary.
// The facade holds no logic, state or branching; all methods live on Module.

type (
	Feedback           = api.Feedback
	SubmitRequest      = api.SubmitRequest
	ListMineQuery      = api.ListMineQuery
	AdminListQuery     = api.AdminListQuery
	FeedbackPage       = api.FeedbackPage
	AdminUpdateRequest = api.AdminUpdateRequest
	UserFeedback       = api.UserFeedback
	AdminFeedback      = api.AdminFeedback
)

const (
	CategoryBug     = api.CategoryBug
	CategoryFeature = api.CategoryFeature
	CategoryBilling = api.CategoryBilling
	CategoryOther   = api.CategoryOther

	StatusOpen       = api.StatusOpen
	StatusInProgress = api.StatusInProgress
	StatusResolved   = api.StatusResolved
	StatusArchived   = api.StatusArchived

	MinTitleRunes     = api.MinTitleRunes
	MaxTitleRunes     = api.MaxTitleRunes
	MinContentRunes   = api.MinContentRunes
	MaxContentRunes   = api.MaxContentRunes
	MaxAdminReplyRune = api.MaxAdminReplyRune
	DefaultPageSize   = api.DefaultPageSize
	MaxPageSize       = api.MaxPageSize
)
