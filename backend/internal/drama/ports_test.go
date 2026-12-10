package drama

import (
	"encoding/json"
	"yingce/backend/internal/model"
	"yingce/backend/internal/task"
)

// The control-plane ports are satisfied by the real service; a change to either
// signature breaks this compile-time check.
var (
	_ TaskTrigger = (*task.ControlService)(nil)
	_ Grantor     = (*task.ControlService)(nil)
)

// fakeTx proves the narrow Tx surface is implementable without the repository.
type fakeTx struct{}

func (fakeTx) DramaProduction(string) (*model.DramaProduction, error) { return nil, nil }
func (fakeTx) DramaEpisode(string, string) (*model.DramaEpisode, error) {
	return nil, nil
}
func (fakeTx) DramaEpisodes(string) ([]model.DramaEpisode, error) { return nil, nil }
func (fakeTx) DramaShots(string) ([]model.DramaShot, error)       { return nil, nil }
func (fakeTx) DramaSegments(string) ([]model.DramaSegment, error) { return nil, nil }
func (fakeTx) DramaCasts(string) ([]model.DramaCast, error)       { return nil, nil }
func (fakeTx) UpdateDramaEpisodeIfRevision(string, int64, json.RawMessage) (bool, error) {
	return false, nil
}
func (fakeTx) UpdateDramaSegmentRevision(string, int64, json.RawMessage) (bool, error) {
	return false, nil
}
func (fakeTx) SaveDramaSegmentOverride(model.DramaSegment) error { return nil }
func (fakeTx) SaveDramaSegmentReferenceFields(string, int, json.RawMessage) error {
	return nil
}
func (fakeTx) AppendDramaEpisodes(*model.DramaProduction, []model.DramaEpisode, int) error {
	return nil
}

var _ Tx = fakeTx{}
var _ Store = fakeTx{}
