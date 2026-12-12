package drama

import (
	"encoding/json"
	"yingce/backend/internal/model"
)

func (s *store) activeTaskCountForUser(userID string) (int64, error) {
	return s.port.ActiveTaskCountForUser(userID)
}

func (s *store) addDramaEpisodeSource(projectID string, chapter *model.ProjectUnit, episode *model.DramaEpisode, placement *DramaEpisodePlacement) error {
	return s.port.AddDramaEpisodeSource(projectID, chapter, episode, placement)
}

func (s *store) adoptDramaSegmentVideo(segment model.DramaSegment, fields map[string]any, cascade bool) (bool, int64, error) {
	raw, err := json.Marshal(fields)
	if err != nil {
		return false, 0, err
	}
	return s.port.AdoptDramaSegmentVideo(segment, raw, cascade)
}

func (s *store) appendDramaEpisodes(production *model.DramaProduction, episodes []model.DramaEpisode, expectedCursor int) error {
	return s.port.AppendDramaEpisodes(production, episodes, expectedCursor)
}

func (s *store) applyDramaScript(episodeID string, revision *int64, fields map[string]any, shots []model.DramaShot) (bool, error) {
	raw, err := json.Marshal(fields)
	if err != nil {
		return false, err
	}
	return s.port.ApplyDramaScript(episodeID, revision, raw, shots)
}

func (s *store) assetsForUserIDs(userID string, ids []string) ([]model.Asset, error) {
	return s.port.AssetsForUserIDs(userID, ids)
}

func (s *store) billingOrder(id string) (*model.BillingOrder, error) {
	return s.port.BillingOrder(id)
}

func (s *store) cancelQueuedDramaJobs(projectID string, filter JobFilter) error {
	return s.port.CancelQueuedDramaJobs(projectID, filter)
}

func (s *store) createDramaCasts(casts []model.DramaCast) error {
	return s.port.CreateDramaCasts(casts)
}

func (s *store) createDramaJobs(jobs []model.DramaJob) error {
	return s.port.CreateDramaJobs(jobs)
}

func (s *store) createDramaProject(project *model.Project, chapters []model.ProjectUnit, production *model.DramaProduction, episodes ...model.DramaEpisode) error {
	return s.port.CreateDramaProject(project, chapters, production, episodes...)
}

func (s *store) createDramaTake(take *model.DramaTake) error {
	return s.port.CreateDramaTake(take)
}

func (s *store) deleteDramaCastLook(projectID, lookID string) error {
	return s.port.DeleteDramaCastLook(projectID, lookID)
}

func (s *store) deleteDramaEpisode(projectID, episodeID string, releaseChapterIDs []string, confirmed bool) error {
	return s.port.DeleteDramaEpisode(projectID, episodeID, releaseChapterIDs, confirmed)
}

func (s *store) deleteDramaProductionData(projectID string) error {
	return s.port.DeleteDramaProductionData(projectID)
}

func (s *store) deleteDramaShot(shot model.DramaShot) error {
	return s.port.DeleteDramaShot(shot)
}

func (s *store) dramaBillingTotals(userID string, projectIDs []string) (map[string]DramaBillingTotals, error) {
	return s.port.DramaBillingTotals(userID, projectIDs)
}

func (s *store) dramaCast(projectID string, id string) (*model.DramaCast, error) {
	return s.port.DramaCast(projectID, id)
}

func (s *store) dramaCasts(projectID string) ([]model.DramaCast, error) {
	return s.port.DramaCasts(projectID)
}

func (s *store) dramaChapterOutline(projectID string) ([]model.ProjectUnit, error) {
	return s.port.DramaChapterOutline(projectID)
}

func (s *store) dramaChapterSummaries(projectID string) ([]model.ProjectUnit, error) {
	return s.port.DramaChapterSummaries(projectID)
}

func (s *store) dramaChapters(projectID string) ([]model.ProjectUnit, error) {
	return s.port.DramaChapters(projectID)
}

func (s *store) dramaChaptersByIDs(projectID string, ids []string) ([]model.ProjectUnit, error) {
	return s.port.DramaChaptersByIDs(projectID, ids)
}

func (s *store) dramaCoverResources(projectIDs []string, limit int) (map[string][]string, error) {
	return s.port.DramaCoverResources(projectIDs, limit)
}
