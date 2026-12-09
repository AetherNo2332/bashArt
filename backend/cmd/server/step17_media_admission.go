package main

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/service"
	taskapp "yingce/backend/internal/task/application"
)

type step17MediaAdmission struct {
	svc          *service.Service
	holdsStorage bool
}

func (h *step17MediaAdmission) Prepare(userID string, request mediaflow.TaskRequest) (mediaflow.TaskPreparation, error) {
	if h == nil || h.svc == nil || h.svc.TaskApplication == nil {
		return mediaflow.TaskPreparation{}, mediaflow.ErrUnavailable
	}
	intent := taskapp.TaskIntent{ProjectID: request.ProjectID, Type: request.Type, Operation: request.Operation, Prompt: request.Prompt, LogicalModelID: request.LogicalModelID, Model: request.Model, Input: request.Input}
	authority := taskapp.SubmissionAuthority{Preparation: &taskapp.Preparation{PinnedRoute: request.PinnedRoute}, CallerHoldsStorageMu: h.holdsStorage}
	if a := request.Admission; a != nil {
		authority.Admission = &taskapp.Admission{ID: a.ID, MaxCharge: a.MaxCharge, AgentRunID: a.AgentRunID, GenerationID: a.GenerationID, ApprovalID: a.ApprovalID}
	}
	// Always prepare only. Media domain commits task+billing with the checkpoint.
	prepared, err := h.svc.TaskApplication.PrepareTask(userID, intent, authority)
	return mediaflow.TaskPreparation{Task: prepared.Task, Order: prepared.Preparation.Order}, err
}
func (h *step17MediaAdmission) ProtectInput(raw json.RawMessage) (json.RawMessage, error) {
	if h == nil || h.svc == nil {
		return nil, mediaflow.ErrUnavailable
	}
	return h.svc.ProtectTaskSecretsRaw(raw)
}

var _ mediaflow.TaskAdmission = (*step17MediaAdmission)(nil)
