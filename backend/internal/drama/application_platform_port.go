package drama

import "yingce/backend/internal/model"

// PlatformTaskPort resolves and submits through the existing creation owner;
// job binding and billing commit through JobTaskPort in the same transaction.
type PlatformTaskPort interface {
	SubmitPlatformTask(string, *model.DramaJob, TaskRequest) (*model.Task, bool, error)
}
