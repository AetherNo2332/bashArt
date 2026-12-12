package main

import (
	"encoding/json"
	cpapp "yingce/backend/internal/creationplatform/application"
)

func (h *contentHTTP) ListCreationRunsRaw(userID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.CreationApplication.ListCreationRuns(userID))
}

func (h *contentHTTP) GetCreationRunRaw(userID, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.CreationApplication.GetCreationRun(userID, id))
}

func (h *contentHTTP) CreationCanvasSnapshotRaw(userID, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.CreationApplication.CreationCanvasSnapshot(userID, id))
}

func (h *contentHTTP) CreateCreationRunRaw(userID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req cpapp.CreationRequest
	if err := decodeContentHTTPJSON(raw, &req, ""); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.CreationApplication.CreateCreationRun(userID, req))
}

func (h *contentHTTP) PrepareCreationSubmissionRaw(userID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req cpapp.CreationRequest
	if err := decodeContentHTTPJSON(raw, &req, ""); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.CreationApplication.PrepareCreationSubmission(userID, id, req))
}

func (h *contentHTTP) ApproveCreationSubmissionsRaw(userID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req cpapp.CreationRequest
	if err := decodeContentHTTPJSON(raw, &req, ""); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.CreationApplication.ApproveCreationSubmissions(userID, id, req))
}

func (h *contentHTTP) RefreshCreationSubmissionRaw(userID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req cpapp.CreationRequest
	if err := decodeContentHTTPJSON(raw, &req, ""); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.CreationApplication.RefreshCreationSubmission(userID, id, req))
}

func (h *contentHTTP) ExecuteCreationSubmissionRaw(userID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req cpapp.CreationRequest
	if err := decodeContentHTTPJSON(raw, &req, ""); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.CreationApplication.ExecuteCreationSubmission(userID, id, req))
}

func (h *contentHTTP) CreateRunCanvasRaw(userID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req cpapp.CreationRequest
	if err := decodeContentHTTPJSON(raw, &req, ""); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.CreationApplication.CreateRunCanvas(userID, id, req))
}

func (h *contentHTTP) CommitCreationCanvasRaw(userID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req cpapp.CreationRequest
	if err := decodeContentHTTPJSON(raw, &req, ""); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.CreationApplication.CommitCreationCanvas(userID, id, req))
}

func (h *contentHTTP) ChangeCreationRunRaw(userID, id, action string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req cpapp.CreationRequest
	if err := decodeContentHTTPJSON(raw, &req, ""); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.CreationApplication.ChangeCreationRun(userID, id, action, req))
}
