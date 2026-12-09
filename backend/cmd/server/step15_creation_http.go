package main

import (
	"encoding/json"
	cpapp "yingce/backend/internal/creationplatform/application"
)

func (h *step15HTTP) ListCreationRunsRaw(userID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.CreationApplication.ListCreationRuns(userID))
}

func (h *step15HTTP) GetCreationRunRaw(userID, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.CreationApplication.GetCreationRun(userID, id))
}

func (h *step15HTTP) CreationCanvasSnapshotRaw(userID, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.CreationApplication.CreationCanvasSnapshot(userID, id))
}

func (h *step15HTTP) CreateCreationRunRaw(userID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req cpapp.CreationRequest
	if err := step15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.CreationApplication.CreateCreationRun(userID, req))
}

func (h *step15HTTP) PrepareCreationSubmissionRaw(userID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req cpapp.CreationRequest
	if err := step15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.CreationApplication.PrepareCreationSubmission(userID, id, req))
}

func (h *step15HTTP) ApproveCreationSubmissionsRaw(userID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req cpapp.CreationRequest
	if err := step15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.CreationApplication.ApproveCreationSubmissions(userID, id, req))
}

func (h *step15HTTP) RefreshCreationSubmissionRaw(userID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req cpapp.CreationRequest
	if err := step15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.CreationApplication.RefreshCreationSubmission(userID, id, req))
}

func (h *step15HTTP) ExecuteCreationSubmissionRaw(userID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req cpapp.CreationRequest
	if err := step15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.CreationApplication.ExecuteCreationSubmission(userID, id, req))
}

func (h *step15HTTP) CreateRunCanvasRaw(userID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req cpapp.CreationRequest
	if err := step15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.CreationApplication.CreateRunCanvas(userID, id, req))
}

func (h *step15HTTP) CommitCreationCanvasRaw(userID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req cpapp.CreationRequest
	if err := step15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.CreationApplication.CommitCreationCanvas(userID, id, req))
}

func (h *step15HTTP) ChangeCreationRunRaw(userID, id, action string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req cpapp.CreationRequest
	if err := step15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.CreationApplication.ChangeCreationRun(userID, id, action, req))
}
