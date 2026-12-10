package drama

import (
	"encoding/json"
	"yingce/backend/internal/model"
)

// SubmitJobTask uses the same authorized production and submission path as a
// scheduler tick. The caller's job snapshot retains the original job CAS.
func (s *Runtime) SubmitJobTask(userID, projectID string, job *model.DramaJob, choice ModelChoice, capability, operation, prompt string, input json.RawMessage) (*model.Task, error) {
	project, production, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return nil, err
	}
	if job == nil || job.ProjectID != project.ID {
		return nil, ErrTaskControlUnavailable
	}
	var fields map[string]any
	if err := decodeJSON(input, &fields); err != nil {
		return nil, err
	}
	run := &dramaRun{s: s, project: project, production: production, settings: parseDramaSettings(production.SettingsJSON), submitting: job}
	return run.createTaskWith(job, choice, capability, operation, prompt, fields)
}

func (s *Runtime) BillingTotals(userID, projectID string) (DramaBillingTotals, error) {
	_, production, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return DramaBillingTotals{}, err
	}
	return s.dramaBillingTotals(production)
}

// RecordJobAttempt keeps the bounded history policy with the drama owner.
func RecordJobAttempt(job *model.DramaJob, taskID, status, reason string, cost int64) {
	recordDramaAttempt(job, taskID, status, reason, cost)
}
