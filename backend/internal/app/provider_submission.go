package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/provider"
)

type providerSubmissionKeyContext struct{}

// CreateDirectTaskAttempt returns the original error so uncertainty remains discoverable through errors.As.
func (s *Service) CreateDirectTaskAttempt(task *model.Task) (*model.RouteAttempt, error) {
	return s.createDirectTaskAttempt(task)
}

func isRouteDispatchUncertain(err error) bool {
	return logicalmodel.IsRouteDispatchUncertain(err)
}

// RouteFailureFacts projects the provider host's existing failure rules for routing.
func (s *Service) RouteFailureFacts(err error) logicalmodel.FailureFacts {
	facts := logicalmodel.FailureFacts{
		Code:          routeFailureCode(err),
		Message:       taskFailureMessage(err),
		SafeRejection: safeRouteRejection(err),
	}
	var upstream providerHTTPError
	if errors.As(err, &upstream) {
		facts.RetryAfter = upstream.RetryAfter
	}
	return facts
}

func routeFailureCode(err error) string {
	if code, _ := platform.ChannelSlotFailureDetails(err); code != "" {
		return code
	}
	var upstream providerHTTPError
	if errors.As(err, &upstream) {
		return fmt.Sprintf("upstream_%d", upstream.StatusCode)
	}
	return "submission_unknown"
}

func safeRouteRejection(err error) bool {
	if err == nil {
		return false
	}
	if code, _ := platform.ChannelSlotFailureDetails(err); code != "" {
		return true
	}
	var upstream providerHTTPError
	if errors.As(err, &upstream) {
		switch upstream.StatusCode {
		case 401, 403, 404, 429:
			return true
		}
	}
	return false
}

func withProviderSubmissionKey(ctx context.Context, attempt *model.RouteAttempt) context.Context {
	if attempt == nil {
		return ctx
	}
	// Stable for this persisted attempt across worker/process recovery; an
	// explicitly new user retry or a safely rejected route gets a new attempt.
	key := provider.SubmissionKey(attempt.TaskID, attempt.ID)
	if key == "" {
		return ctx
	}
	return context.WithValue(ctx, providerSubmissionKeyContext{}, key)
}

func (s *Service) createDirectTaskAttempt(task *model.Task) (*model.RouteAttempt, error) {
	if task.Attempts > 1 && task.ProviderRequestID == "" {
		return nil, logicalmodel.NewRouteDispatchUncertain("旧任务已尝试执行但缺少提交记录，为避免重复扣费已停止自动重发")
	}
	id, err := s.repo.NextPrefixedID("ATTEMPT")
	if err != nil {
		return nil, err
	}
	attempt := &model.RouteAttempt{ID: id, TaskID: task.ID, RouteRun: task.RouteRun, AttemptNumber: 1, ChannelModelID: task.ChannelModelID, Status: "selected", DispatchState: "not_sent", StartedAt: time.Now()}
	if task.ProviderRequestID != "" {
		attempt.ProviderRequestID, attempt.DispatchState = task.ProviderRequestID, "accepted"
	}
	if err := s.repo.CreateRouteAttempt(attempt); err != nil {
		return nil, err
	}
	return attempt, nil
}
