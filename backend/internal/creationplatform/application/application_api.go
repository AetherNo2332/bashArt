package application

import (
	"encoding/json"
	"yingce/backend/internal/model"
)

func (s *Application) CreateCreationRun(userID string, req CreationRequest) (*CreationDetail, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	internal, err := decodeCreationRequest(req)
	if err != nil {
		return nil, err
	}
	return s.createCreationRun(userID, internal)
}

func (s *Application) ChangeCreationRun(userID, id, action string, req CreationRequest) (json.RawMessage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	internal, err := decodeCreationRequest(req)
	if err != nil {
		return nil, err
	}
	value, err := s.changeCreationRun(userID, id, action, internal)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (s *Application) PrepareCreationSubmission(userID, id string, req CreationRequest) (*CreationSubmissionOutput, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	internal, err := decodeCreationRequest(req)
	if err != nil {
		return nil, err
	}
	return s.prepareCreationSubmission(userID, id, internal)
}

func (s *Application) RefreshCreationSubmission(userID, id string, req CreationRequest) (*CreationSubmissionOutput, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	internal, err := decodeCreationRequest(req)
	if err != nil {
		return nil, err
	}
	return s.refreshCreationSubmission(userID, id, internal)
}

func (s *Application) ApproveCreationSubmissions(userID, id string, req CreationRequest) (json.RawMessage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	internal, err := decodeCreationRequest(req)
	if err != nil {
		return nil, err
	}
	value, err := s.approveCreationSubmissions(userID, id, internal)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (s *Application) ExecuteCreationSubmission(userID, id string, req CreationRequest) (*model.Task, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	internal, err := decodeCreationRequest(req)
	if err != nil {
		return nil, err
	}
	return s.executeCreationSubmission(userID, id, internal)
}

func (s *Application) CreateRunCanvas(userID, id string, req CreationRequest) (json.RawMessage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	internal, err := decodeCreationRequest(req)
	if err != nil {
		return nil, err
	}
	value, err := s.createRunCanvas(userID, id, internal)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (s *Application) CommitCreationCanvas(userID, id string, req CreationRequest) (json.RawMessage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	internal, err := decodeCreationRequest(req)
	if err != nil {
		return nil, err
	}
	value, err := s.commitCreationCanvas(userID, id, internal)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (s *Application) GetCreationRun(userID, id string) (*CreationDetail, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	return s.getCreationRun(userID, id)
}
func (s *Application) ListCreationRuns(userID string) (json.RawMessage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	value, err := s.listCreationRuns(userID)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
func (s *Application) CreationCanvasSnapshot(userID, id string) (json.RawMessage, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	value, err := s.creationCanvasSnapshot(userID, id)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
