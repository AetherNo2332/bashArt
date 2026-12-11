package supportstore

import (
	"yingce/backend/internal/feedback"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func (s *Store) CreateFeedback(row *model.UserFeedback) error {
	return s.Repository.CreateFeedback(row)
}

func (s *Store) ListFeedbacksByUser(userID string) ([]model.UserFeedback, error) {
	return s.Repository.ListFeedbacksByUser(userID)
}

func (s *Store) GetFeedback(id string) (*model.UserFeedback, error) {
	return s.Repository.GetFeedback(id)
}

func (s *Store) ListAllFeedbacks(filter feedback.FeedbackFilter) ([]model.UserFeedback, int64, error) {
	return s.Repository.ListAllFeedbacks(repository.FeedbackFilter{Type: filter.Type, Status: filter.Status, Keyword: filter.Keyword, Archived: filter.Archived, Page: filter.Page, Limit: filter.Limit})
}

func (s *Store) UpdateFeedback(row *model.UserFeedback) error {
	return s.Repository.UpdateFeedback(row)
}

func (s *Store) DeleteFeedback(id string) error {
	return s.Repository.DeleteFeedback(id)
}
