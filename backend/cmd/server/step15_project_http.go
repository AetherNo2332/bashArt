package main

import (
	"encoding/json"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

func (h *step15HTTP) CreateProjectUnitRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.CreateProjectUnitRequest
	if err := step15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.ProjectRuntime.CreateProjectUnit(userID, projectID, req))
}

func (h *step15HTTP) ProjectUnitSummariesRaw(userID, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.ProjectRuntime.ProjectUnitSummaries(userID, projectID))
}

func (h *step15HTTP) GetProjectUnitRaw(userID, projectID, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.ProjectRuntime.GetProjectUnit(userID, projectID, id))
}

func (h *step15HTTP) ProjectUnitWorkspaceRaw(userID, projectID, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.ProjectRuntime.ProjectUnitWorkspace(userID, projectID, id))
}

func (h *step15HTTP) ImportProjectUnitsRaw(userID, projectID string, raw json.RawMessage) ([]model.ProjectUnit, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.ImportProjectUnitsRequest
	if err := step15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return h.Service.ProjectRuntime.ImportProjectUnits(userID, projectID, req)
}

func (h *step15HTTP) ReorderProjectUnitsRaw(userID, projectID string, raw json.RawMessage) ([]string, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.ReorderProjectUnitsRequest
	if err := step15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	if err := h.Service.ProjectRuntime.ReorderProjectUnits(userID, projectID, req); err != nil {
		return nil, err
	}
	return req.UnitIDs, nil
}

func (h *step15HTTP) UpdateProjectUnitRaw(userID, projectID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.UpdateProjectUnitRequest
	if err := step15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.ProjectRuntime.UpdateProjectUnit(userID, projectID, id, req))
}

func (h *step15HTTP) LinkCanvasUnitRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.LinkCanvasUnitRequest
	if err := step15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.ProjectRuntime.LinkCanvasUnit(userID, projectID, req))
}

func (h *step15HTTP) ProjectCanvasesPageRaw(userID, projectID string, page, pageSize int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.ProjectRuntime.ProjectCanvasesPage(userID, projectID, page, pageSize))
}

func (h *step15HTTP) CreateUnitWorkflowRaw(userID, projectID, unitID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.ProjectRuntime.CreateUnitWorkflow(userID, projectID, unitID))
}

func (h *step15HTTP) UpdateWorkflowStepRaw(userID, projectID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.UpdateWorkflowStepRequest
	if err := step15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.ProjectRuntime.UpdateWorkflowStep(userID, projectID, id, req))
}

func (h *step15HTTP) RegisterTaskOutputRaw(userID, projectID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.RegisterTaskOutputRequest
	if err := step15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.ProjectRuntime.RegisterTaskOutput(userID, projectID, id, req))
}

func (h *step15HTTP) CreateProjectShotRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.CreateProjectShotRequest
	if err := step15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.ProjectLegacy.CreateProjectShot(userID, projectID, req))
}

func (h *step15HTTP) ReplaceProjectUnitShotsRaw(userID, projectID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.ReplaceProjectUnitShotsRequest
	if err := step15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.ProjectLegacy.ReplaceProjectUnitShots(userID, projectID, id, req))
}

func (h *step15HTTP) CreateShotRevisionRaw(userID, projectID, id string, raw json.RawMessage) (json.RawMessage, json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, nil, err
	}
	var req service.ShotRevisionInput
	if err := step15Decode(raw, &req, ""); err != nil {
		return nil, nil, err
	}
	shot, revision, err := h.Service.ProjectLegacy.CreateShotRevision(userID, projectID, id, req)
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

func (h *step15HTTP) LinkShotAssetRaw(userID, projectID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.LinkShotAssetRequest
	if err := step15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.ProjectLegacy.LinkShotAsset(userID, projectID, id, req))
}

func (h *step15HTTP) CreateProjectAssetCandidatesRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.CreateAssetCandidatesRequest
	if err := step15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.ProjectLegacy.CreateProjectAssetCandidates(userID, projectID, req))
}

func (h *step15HTTP) ProjectAssetCandidatesPageRaw(userID, projectID string, page, pageSize int, unitID, status, category, query string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.ProjectRuntime.ProjectAssetCandidatesPage(userID, projectID, page, pageSize, unitID, status, category, query))
}

func (h *step15HTTP) ConfirmProjectAssetCandidateRaw(userID, projectID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.ConfirmProjectAssetCandidateRequest
	if err := step15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.ProjectRuntime.ConfirmProjectAssetCandidate(userID, projectID, id, req))
}

func (h *step15HTTP) DeleteProjectShot(userID, projectID, id string) error {
	if err := h.Ready(); err != nil {
		return err
	}
	return h.Service.ProjectLegacy.DeleteProjectShot(userID, projectID, id)
}

func (h *step15HTTP) UnlinkShotAsset(userID, projectID, id, referenceID string) error {
	if err := h.Ready(); err != nil {
		return err
	}
	return h.Service.ProjectLegacy.UnlinkShotAsset(userID, projectID, id, referenceID)
}
