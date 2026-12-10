package drama

import (
	"encoding/json"
	"yingce/backend/internal/model"
)

type StorePart0 interface {
	ActiveTaskCountForUser(userID string) (int64, error)
	AddDramaEpisodeSource(projectID string, chapter *model.ProjectUnit, episode *model.DramaEpisode, placement *DramaEpisodePlacement) error
	AdoptDramaSegmentVideo(segment model.DramaSegment, fields json.RawMessage, cascade bool) (bool, int64, error)
	AppendDramaEpisodes(production *model.DramaProduction, episodes []model.DramaEpisode, expectedCursor int) error
	ApplyDramaScript(episodeID string, revision *int64, fields json.RawMessage, shots []model.DramaShot) (bool, error)
	AssetsForUserIDs(userID string, ids []string) ([]model.Asset, error)
	BillingOrder(id string) (*model.BillingOrder, error)
	CancelQueuedDramaJobs(projectID string, filter JobFilter) error
	CreateDramaCasts(casts []model.DramaCast) error
	CreateDramaJobs(jobs []model.DramaJob) error
	CreateDramaProject(project *model.Project, chapters []model.ProjectUnit, production *model.DramaProduction, episodes ...model.DramaEpisode) error
	CreateDramaTake(take *model.DramaTake) error
	DeleteDramaCastLook(projectID, lookID string) error
	DeleteDramaEpisode(projectID, episodeID string, releaseChapterIDs []string, confirmed bool) error
	DeleteDramaProductionData(projectID string) error
	DeleteDramaShot(shot model.DramaShot) error
	DramaBillingTotals(userID string, projectIDs []string) (map[string]DramaBillingTotals, error)
	DramaCast(projectID string, id string) (*model.DramaCast, error)
	DramaCasts(projectID string) ([]model.DramaCast, error)
	DramaChapterOutline(projectID string) ([]model.ProjectUnit, error)
	DramaChapterSummaries(projectID string) ([]model.ProjectUnit, error)
	DramaChapters(projectID string) ([]model.ProjectUnit, error)
	DramaChaptersByIDs(projectID string, ids []string) ([]model.ProjectUnit, error)
	DramaCoverResources(projectIDs []string, limit int) (map[string][]string, error)
}
