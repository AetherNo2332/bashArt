package bootstrap

import (
	"encoding/json"

	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func cloudAgentMediaDocument(repo *repository.Repository, userID, canvasID string, args cloudAgentMediaArgs, transient map[string]cloudAgentTransientReference, services ...*Host) (*model.CanvasProject, map[string]any, map[string]any, error) {
	svc := firstService(services...)
	if svc == nil || svc.AgentMediaForStore == nil {
		return nil, nil, nil, mediaflow.ErrUnavailable
	}
	runtime, err := svc.AgentMediaForStore(repo)
	if err != nil {
		return nil, nil, nil, err
	}
	if runtime == nil {
		return nil, nil, nil, mediaflow.ErrUnavailable
	}
	next, err := cloudAgentMediaDomainArgs(args)
	if err != nil {
		return nil, nil, nil, err
	}
	raw, err := json.Marshal(transient)
	if err != nil {
		return nil, nil, nil, err
	}
	document, references, err := runtime.AdmitDocument(userID, canvasID, next, raw)
	if err != nil {
		return nil, nil, nil, err
	}
	var doc, refs map[string]any
	if err := json.Unmarshal(document.Raw, &doc); err != nil {
		return nil, nil, nil, err
	}
	if err := json.Unmarshal(references, &refs); err != nil {
		return nil, nil, nil, err
	}
	canvas, err := repo.CanvasProjectForUser(userID, canvasID)
	return canvas, doc, refs, err
}

func cloudAgentReference(repo *repository.Repository, userID string, node map[string]any) (map[string]any, string, error) {
	raw, field, err := canvasruntime.MediaPlainReference(repo, userID, mediaJSON(node))
	if err != nil {
		return nil, "", err
	}
	var result map[string]any
	err = json.Unmarshal(raw, &result)
	return result, field, err
}
