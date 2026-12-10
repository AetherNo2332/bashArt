package drama

import "encoding/json"

func (s *Runtime) ListDramas(userID string, req DramaListRequest) (json.RawMessage, error) {
	value, err := s.listDramas(userID, req)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (s *Runtime) SetDramaCastImage(userID, projectID, castID string, req SetDramaCastImageRequest) (json.RawMessage, error) {
	value, err := s.setDramaCastImage(userID, projectID, castID, req)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (s *Runtime) GenerateDramaSegments(userID, projectID, episodeID string, req GenerateDramaSegmentsRequest) (json.RawMessage, error) {
	value, err := s.generateDramaSegments(userID, projectID, episodeID, req)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (s *Runtime) RequestDramaSegmentPrompts(userID string, projectID string, episodeID string, req GenerateDramaSegmentsRequest) (json.RawMessage, error) {
	value, err := s.requestDramaSegmentPrompts(userID, projectID, episodeID, req)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
