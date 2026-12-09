package service

import (
	"yingce/backend/internal/feedback"
	"yingce/backend/internal/model"
)

type UserFeedback = model.UserFeedback
type FeedbackType = model.FeedbackType
type FeedbackStatus = model.FeedbackStatus
type FeedbackAttachment = model.FeedbackAttachment

type SubmitFeedbackRequest = feedback.SubmitFeedbackRequest
type AdminUpdateFeedbackRequest = feedback.AdminUpdateFeedbackRequest
type FeedbackListResult = feedback.FeedbackListResult
type FeedbackFilter = feedback.FeedbackFilter
