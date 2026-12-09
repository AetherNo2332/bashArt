package shortplay

import (
	"encoding/json"
	"errors"
	"time"

	"yingce/backend/internal/model"
)

// SubmissionTx is the job-side effect of a task creation transaction.
// The host writes its control binding in this same transaction before invoking it.
type SubmissionTx interface {
	LinkShortplayJobTaskIfEmpty(jobID, taskID, payload string) (bool, error)
	UpdateShortplayAssetImageStatus(shortplayID string, assetID int, status string) error
	UpdateShortplayAssetAudioStatus(shortplayID string, assetID int, status string) error
}

type TaskCreatedEffect func(SubmissionTx, *model.Task) error

type TaskSubmitter interface {
	Submit(userID, shortplayID string, req TaskRequest, effect TaskCreatedEffect) (*model.Task, error)
}

var ErrJobNotSubmitting = errors.New("shortplay: job is no longer submitting")

// Submission owns job transitions; the host only supplies admission and the transaction.
type Submission struct{ Tasks TaskSubmitter }

func (s Submission) SubmitTaskForJob(job *model.ShortplayJob, userID string, req TaskRequest, payload string) (*model.Task, error) {
	if nilDependency(s.Tasks) || job == nil || !json.Valid(req.Input) {
		return nil, errors.New("shortplay: task submitter, job and valid task input are required")
	}
	linked := false
	task, err := s.Tasks.Submit(userID, job.ShortplayID, req, func(tx SubmissionTx, task *model.Task) error {
		if nilDependency(tx) || task == nil {
			return errors.New("shortplay: creation transaction and task are required")
		}
		applied, err := tx.LinkShortplayJobTaskIfEmpty(job.ID, task.ID, payload)
		if err != nil {
			return err
		}
		if !applied {
			return ErrJobNotSubmitting
		}
		switch job.Kind {
		case JobAssetImage:
			err = tx.UpdateShortplayAssetImageStatus(job.ShortplayID, ParseAssetImageJob(payload).AssetID, ImageRunning)
		case JobAssetAudio:
			err = tx.UpdateShortplayAssetAudioStatus(job.ShortplayID, ParseAssetAudioJob(payload).AssetID, ImageRunning)
		}
		if err != nil {
			return err
		}
		linked = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !linked || task == nil {
		return nil, errTaskCreatedWithoutBinding
	}
	job.TaskID, job.Status, job.UpdatedAt = task.ID, JobRunning, time.Now()
	if payload != "" {
		job.PayloadJSON = payload
	}
	return task, nil
}
