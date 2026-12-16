package critique

import "bashart/backend/modules/critique/api"

// Public aliases only; no logic or state at the domain root.
type (
	Caller              = api.Caller
	ScopeRef            = api.ScopeRef
	SourceRef           = api.SourceRef
	ReviewIntent        = api.ReviewIntent
	StartReviewRequest  = api.StartReviewRequest
	ReviewView          = api.ReviewView
	ReviewJob           = api.ReviewJob
	ReviewStep          = api.ReviewStep
	ReportView          = api.ReportView
	CritiqueReport      = api.CritiqueReport
	RubricVersion       = api.RubricVersion
	SourceSnapshot      = api.ReviewSnapshot
	ReviewSource        = api.CanvasReviewSource
	Store               = api.Store
	CritiquePersistence = api.CritiqueStore
)
