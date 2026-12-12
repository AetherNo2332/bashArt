package main

import (
	"encoding/json"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

func (h *contentHTTP) CreateProjectUnitRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.CreateProjectUnitRequest
	if err := decodeContentHTTPJSON(raw, &req, ""); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.ProjectRuntime.CreateProjectUnit(userID, projectID, req))
}

func (h *contentHTTP) ProjectUnitSummariesRaw(userID, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.ProjectRuntime.ProjectUnitSummaries(userID, projectID))
}

func (h *contentHTTP) GetProjectUnitRaw(userID, projectID, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.ProjectRuntime.GetProjectUnit(userID, projectID, id))
}

func (h *contentHTTP) ProjectUnitWorkspaceRaw(userID, projectID, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.ProjectRuntime.ProjectUnitWorkspace(userID, projectID, id))
}

func (h *contentHTTP) ImportProjectUnitsRaw(userID, projectID string, raw json.RawMessage) ([]model.ProjectUnit, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.ImportProjectUnitsRequest
	if err := decodeContentHTTPJSON(raw, &req, ""); err != nil {
		return nil, err
	}
	return h.Host.ProjectRuntime.ImportProjectUnits(userID, projectID, req)
}

func (h *contentHTTP) ReorderProjectUnitsRaw(userID, projectID string, raw json.RawMessage) ([]string, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.ReorderProjectUnitsRequest
	if err := decodeContentHTTPJSON(raw, &req, ""); err != nil {
		return nil, err
	}
	if err := h.Host.ProjectRuntime.ReorderProjectUnits(userID, projectID, req); err != nil {
		return nil, err
	}
	return req.UnitIDs, nil
}

func (h *contentHTTP) UpdateProjectUnitRaw(userID, projectID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.UpdateProjectUnitRequest
	if err := decodeContentHTTPJSON(raw, &req, ""); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.ProjectRuntime.UpdateProjectUnit(userID, projectID, id, req))
}

func (h *contentHTTP) LinkCanvasUnitRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.LinkCanvasUnitRequest
	if err := decodeContentHTTPJSON(raw, &req, ""); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.ProjectRuntime.LinkCanvasUnit(userID, projectID, req))
}

func (h *contentHTTP) ProjectCanvasesPageRaw(userID, projectID string, page, pageSize int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.ProjectRuntime.ProjectCanvasesPage(userID, projectID, page, pageSize))
}

func (h *contentHTTP) CreateUnitWorkflowRaw(userID, projectID, unitID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.ProjectRuntime.CreateUnitWorkflow(userID, projectID, unitID))
}

func (h *contentHTTP) UpdateWorkflowStepRaw(userID, projectID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.UpdateWorkflowStepRequest
	if err := decodeContentHTTPJSON(raw, &req, ""); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.ProjectRuntime.UpdateWorkflowStep(userID, projectID, id, req))
}

func (h *contentHTTP) RegisterTaskOutputRaw(userID, projectID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.RegisterTaskOutputRequest
	if err := decodeContentHTTPJSON(raw, &req, ""); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.ProjectRuntime.RegisterTaskOutput(userID, projectID, id, req))
}

func (h *contentHTTP) CreateProjectShotRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.CreateProjectShotRequest
	if err := decodeContentHTTPJSON(raw, &req, ""); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.ProjectLegacy.CreateProjectShot(userID, projectID, req))
}

func (h *contentHTTP) ReplaceProjectUnitShotsRaw(userID, projectID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.ReplaceProjectUnitShotsRequest
	if err := decodeContentHTTPJSON(raw, &req, ""); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.ProjectLegacy.ReplaceProjectUnitShots(userID, projectID, id, req))
}

func (h *contentHTTP) CreateShotRevisionRaw(userID, projectID, id string, raw json.RawMessage) (json.RawMessage, json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, nil, err
	}
	var req service.ShotRevisionInput
	if err := decodeContentHTTPJSON(raw, &req, ""); err != nil {
		return nil, nil, err
	}
	shot, revision, err := h.Host.ProjectLegacy.CreateShotRevision(userID, projectID, id, req)
	if err != nil {
		return nil, nil, err
	}
	a, err := json.Marshal(shot)
	if err != nil {
		return nil, nil, err
	}
	b, err := json.Marshal(revision)
	return a, b, err
}

func (h *contentHTTP) LinkShotAssetRaw(userID, projectID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.LinkShotAssetRequest
	if err := decodeContentHTTPJSON(raw, &req, ""); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.ProjectLegacy.LinkShotAsset(userID, projectID, id, req))
}

func (h *contentHTTP) CreateProjectAssetCandidatesRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.CreateAssetCandidatesRequest
	if err := decodeContentHTTPJSON(raw, &req, ""); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.ProjectLegacy.CreateProjectAssetCandidates(userID, projectID, req))
}

func (h *contentHTTP) ProjectAssetCandidatesPageRaw(userID, projectID string, page, pageSize int, unitID, status, category, query string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.ProjectRuntime.ProjectAssetCandidatesPage(userID, projectID, page, pageSize, unitID, status, category, query))
}

func (h *contentHTTP) ConfirmProjectAssetCandidateRaw(userID, projectID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.ConfirmProjectAssetCandidateRequest
	if err := decodeContentHTTPJSON(raw, &req, ""); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.ProjectRuntime.ConfirmProjectAssetCandidate(userID, projectID, id, req))
}

func (h *contentHTTP) DeleteProjectShot(userID, projectID, id string) error {
	if err := h.Ready(); err != nil {
		return err
	}
	return h.Host.ProjectLegacy.DeleteProjectShot(userID, projectID, id)
}

func (h *contentHTTP) UnlinkShotAsset(userID, projectID, id, referenceID string) error {
	if err := h.Ready(); err != nil {
		return err
	}
	return h.Host.ProjectLegacy.UnlinkShotAsset(userID, projectID, id, referenceID)
}
