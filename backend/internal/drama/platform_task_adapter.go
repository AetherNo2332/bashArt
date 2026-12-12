package drama

import (
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/model"
)

// PlatformSettledFunc counts already settled submissions for one drama job. It
// is a function so composition can bind the configured repository method
// directly, keeping the repository's own error values unchanged.
type PlatformSettledFunc func(userID, application, operationPrefix string) (int64, error)

// PlatformSubmissionPort resolves and submits a task through the creation owner.
type PlatformSubmissionPort interface {
	SubmitResolved(cpapp.ResolvedSubmission) (*model.Task, bool, error)
}

// PlatformTaskOptions binds the drama job identity to the settled counter and
// the creation runtime.
type PlatformTaskOptions struct {
	Settled     PlatformSettledFunc
	Submissions PlatformSubmissionPort
	// MapError keeps the owner's repository error translation; nil leaves the
	// creation error unchanged.
	MapError func(error) error
}

// PlatformTaskAdapter implements PlatformTaskPort over the narrow options above.
type PlatformTaskAdapter struct{ options PlatformTaskOptions }

var _ PlatformTaskPort = (*PlatformTaskAdapter)(nil)

func NewPlatformTaskAdapter(options PlatformTaskOptions) *PlatformTaskAdapter {
	return &PlatformTaskAdapter{options: options}
}

func (p *PlatformTaskAdapter) SubmitPlatformTask(userID string, job *model.DramaJob, request TaskRequest) (*model.Task, bool, error) {
	if p == nil || p.options.Settled == nil || nilPort(p.options.Submissions) {
		return nil, false, ErrRuntimeUnavailable
	}
	business, key := PlatformJobIdentity(request.ProjectID, nil, 0)
	if job != nil {
		settled, err := p.options.Settled(userID, "drama", job.ID+":")
		if err != nil {
			return nil, false, err
		}
		business, key = PlatformJobIdentity(request.ProjectID, job, settled)
	}
	row, replayed, err := p.options.Submissions.SubmitResolved(cpapp.ResolvedSubmission{UserID: userID, Business: business, Key: key, DramaJob: job,
		Request: cpapp.TaskRequest{ProjectID: request.ProjectID, Type: request.Type, Operation: request.Operation, Prompt: request.Prompt, LogicalModelID: request.LogicalModelID, Model: request.Model, Input: request.Input},
	})
	if p.options.MapError != nil {
		err = p.options.MapError(err)
	}
	return row, replayed, err
}
