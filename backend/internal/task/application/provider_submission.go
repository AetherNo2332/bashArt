package application

import (
	"errors"
	"fmt"
	"time"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider"
)

func (r *Runtime) CreateDirectTaskAttempt(t *model.Task) (*model.RouteAttempt, error) {
	if r == nil {
		return nil, ErrUnavailable
	}
	return CreateDirectAttempt(r.store, t)
}

type AttemptStore interface {
	NextPrefixedID(string) (string, error)
	CreateRouteAttempt(*model.RouteAttempt) error
}

func CreateDirectAttempt(store AttemptStore, t *model.Task) (*model.RouteAttempt, error) {
	if replayNil(store) || t == nil {
		return nil, ErrUnavailable
	}
	if t.Attempts > 1 && t.ProviderRequestID == "" {
		return nil, logicalmodel.NewRouteDispatchUncertain("旧任务已尝试执行但缺少提交记录，为避免重复扣费已停止自动重发")
	}
	id, err := store.NextPrefixedID("ATTEMPT")
	if err != nil {
		return nil, err
	}
	attempt := &model.RouteAttempt{ID: id, TaskID: t.ID, RouteRun: t.RouteRun, AttemptNumber: 1, ChannelModelID: t.ChannelModelID, Status: "selected", DispatchState: "not_sent", StartedAt: time.Now()}
	if t.ProviderRequestID != "" {
		attempt.ProviderRequestID = t.ProviderRequestID
		attempt.DispatchState = "accepted"
	}
	if err := store.CreateRouteAttempt(attempt); err != nil {
		return nil, err
	}
	return attempt, nil
}

// RouteFailureFacts preserves dispatch uncertainty and the existing safe retry
// policy: channel admission failures and HTTP 401/403/404/429 created no job.
type RouteAdmissionFailure struct{ Code string }

func RouteFailureFacts(err error) logicalmodel.FailureFacts {
	return RouteFailureFactsWithAdmission(err, RouteAdmissionFailure{})
}

// The composition root supplies the channel admission fact. The task owner
// classifies retry safety without importing the platform coordinator.
func RouteFailureFactsWithAdmission(err error, admission RouteAdmissionFailure) logicalmodel.FailureFacts {
	facts := logicalmodel.FailureFacts{Code: "submission_unknown", Message: FailureMessage(err)}
	if admission.Code != "" {
		facts.Code = admission.Code
		facts.SafeRejection = true
	}
	var upstream provider.HTTPError
	if errors.As(err, &upstream) {
		if facts.Code == "submission_unknown" {
			facts.Code = fmt.Sprintf("upstream_%d", upstream.StatusCode)
		}
		facts.RetryAfter = upstream.RetryAfter
		switch upstream.StatusCode {
		case 401, 403, 404, 429:
			facts.SafeRejection = true
		}
	}
	return facts
}
