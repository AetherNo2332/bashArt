package drama

import "encoding/json"

func (s *Runtime) DramaCanvas(userID, projectID string) (json.RawMessage, error) {
	value, err := s.dramaCanvas(userID, projectID)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (s *Runtime) DramaCanvasAssets(userID, projectID string, req DramaCanvasAssetsRequest) (json.RawMessage, error) {
	value, err := s.dramaCanvasAssets(userID, projectID, req)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (s *Runtime) DramaTakes(userID, projectID, ownerID, kind string) (json.RawMessage, error) {
	value, err := s.dramaTakes(userID, projectID, ownerID, kind)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (s *Runtime) AdoptDramaSegmentVideo(userID, projectID, episodeID string, index int, req AdoptDramaSegmentVideoRequest) (json.RawMessage, error) {
	value, err := s.adoptDramaSegmentVideo(userID, projectID, episodeID, index, req)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (s *Runtime) AddDramaCastLook(userID, projectID, castID string, req DramaCastLookRequest) (json.RawMessage, error) {
	value, err := s.addDramaCastLook(userID, projectID, castID, req)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (s *Runtime) UpdateDramaCastLook(userID, projectID, lookID string, req DramaCastLookRequest) (json.RawMessage, error) {
	value, err := s.updateDramaCastLook(userID, projectID, lookID, req)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (s *Runtime) DeleteDramaCastLook(userID, projectID, lookID string, restyleSegments bool) (json.RawMessage, error) {
	value, err := s.deleteDramaCastLook(userID, projectID, lookID, restyleSegments)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (s *Runtime) SetDramaCastVoice(userID, projectID, castID string, req SetDramaCastVoiceRequest, clear bool) (json.RawMessage, error) {
	value, err := s.setDramaCastVoice(userID, projectID, castID, req, clear)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (s *Runtime) RegenerateDramaCast(userID, projectID, castID string, restyleSegments bool) (json.RawMessage, error) {
	value, err := s.regenerateDramaCast(userID, projectID, castID, restyleSegments)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (s *Runtime) RegenerateDramaCasts(userID, projectID string, req RegenerateDramaCastsRequest) (json.RawMessage, error) {
	value, err := s.regenerateDramaCasts(userID, projectID, req)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (s *Runtime) DramaCastImpact(userID, projectID, castID string) (json.RawMessage, error) {
	value, err := s.dramaCastImpact(userID, projectID, castID)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (s *Runtime) RetryFailedDrama(userID, projectID string) (json.RawMessage, error) {
	value, err := s.retryFailedDrama(userID, projectID)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (s *Runtime) ReprocessDramaSegmentVideo(userID, projectID, episodeID string, index int) (json.RawMessage, error) {
	value, err := s.reprocessDramaSegmentVideo(userID, projectID, episodeID, index)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
