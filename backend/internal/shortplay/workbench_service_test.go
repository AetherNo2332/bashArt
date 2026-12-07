package shortplay

import (
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

type fakeWorkbenchStore struct {
	createErr       error
	createdProject  *model.Project
	createdRow      *model.Shortplay
	createdEpisodes []model.ShortplayEpisode
	items           []ShortplayListItem
	projects        map[string]*model.Project
	shortplays      map[string]*model.Shortplay
	episodes        []model.ShortplayEpisode
	jobs            []model.ShortplayJob
}

func (f *fakeWorkbenchStore) CreateProject(project *model.Project, row *model.Shortplay, episodes []model.ShortplayEpisode) error {
	if f.createErr != nil {
		return f.createErr
	}
	f.createdProject, f.createdRow, f.createdEpisodes = project, row, episodes
	return nil
}

func (f *fakeWorkbenchStore) ListItems(string) ([]ShortplayListItem, error) { return f.items, nil }

func (f *fakeWorkbenchStore) ProjectForUser(userID, projectID string) (*model.Project, error) {
	project := f.projects[projectID]
	if project == nil || project.UserID != userID {
		return nil, ErrNotFound
	}
	return project, nil
}

func (f *fakeWorkbenchStore) ShortplayByID(id string) (*model.Shortplay, error) {
	row := f.shortplays[id]
	if row == nil {
		return nil, ErrNotFound
	}
	return row, nil
}

func (f *fakeWorkbenchStore) ShortplayByProject(projectID string) (*model.Shortplay, error) {
	for _, row := range f.shortplays {
		if row.ProjectID == projectID {
			return row, nil
		}
	}
	return nil, ErrNotFound
}

func (f *fakeWorkbenchStore) Episodes(string) ([]model.ShortplayEpisode, error) {
	return f.episodes, nil
}

func (f *fakeWorkbenchStore) Jobs(string, int) ([]model.ShortplayJob, error) { return f.jobs, nil }

func newFakeWorkbench(t *testing.T, store WorkbenchStore) *Workbench {
	t.Helper()
	ids := []string{"id-1", "id-2", "id-3", "id-4", "id-5", "id-6", "id-7", "id-8"}
	index := 0
	workbench, err := NewWorkbench(WorkbenchOptions{
		Store: store,
		NewID: func() string {
			value := ids[index]
			index++
			return value
		},
		Now: func() time.Time { return time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("workbench: %v", err)
	}
	return workbench
}

func TestWorkbenchCreateBuildsProjectDomainAndEpisodes(t *testing.T) {
	store := &fakeWorkbenchStore{}
	workbench := newFakeWorkbench(t, store)
	result, err := workbench.Create("user-a", CreateShortplayRequest{
		Name:         "  逆光而来  ",
		AspectRatio:  "9:16",
		SettingsJSON: `{"models":{"image":{"logicalModelId":"model-1","label":"图片模型"}}}`,
		Chapters: []EpisodeInput{
			{Text: "第一集原文"},
			{Title: "第二集标题", Text: "第二集原文"},
		},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if result.ProjectID != "id-1" || result.ShortplayID != "id-2" || len(result.Episodes) != 2 {
		t.Fatalf("result = %+v", result)
	}
	if result.Episodes[0].Title != "第 1 集" || result.Episodes[1].Title != "第二集标题" {
		t.Fatalf("titles = %q, %q", result.Episodes[0].Title, result.Episodes[1].Title)
	}
	if store.createdProject == nil || store.createdProject.Type != ProjectType || store.createdProject.DefaultImageModel != "图片模型" {
		t.Fatalf("project = %+v", store.createdProject)
	}
	if len(store.createdEpisodes) != 2 || store.createdEpisodes[0].CanvasID != "id-4" || store.createdEpisodes[1].CanvasID != "id-6" {
		t.Fatalf("episodes = %+v", store.createdEpisodes)
	}
}

func TestWorkbenchCreateValidationAndNameConflict(t *testing.T) {
	workbench := newFakeWorkbench(t, &fakeWorkbenchStore{})
	if _, err := workbench.Create("user-a", CreateShortplayRequest{}); err == nil {
		t.Fatal("empty name must fail")
	}
	store := &fakeWorkbenchStore{createErr: ErrNameTaken}
	workbench = newFakeWorkbench(t, store)
	_, err := workbench.Create("user-a", CreateShortplayRequest{Name: "同名", Chapters: []EpisodeInput{{Text: "正文"}}})
	if !errors.Is(err, ErrNameTaken) {
		t.Fatalf("want ErrNameTaken, got %v", err)
	}
}

func TestWorkbenchRowForUserFailsClosedAcrossAccounts(t *testing.T) {
	store := &fakeWorkbenchStore{shortplays: map[string]*model.Shortplay{
		"sp-a": {ID: "sp-a", ProjectID: "project-a", UserID: "user-b"},
	}}
	workbench := newFakeWorkbench(t, store)
	if _, err := workbench.RowForUser("user-a", "sp-a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if _, err := workbench.RowForUser("user-a", "project-a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound for project id, got %v", err)
	}
}

func TestWorkbenchDetailRejectsNonShortplayProject(t *testing.T) {
	store := &fakeWorkbenchStore{projects: map[string]*model.Project{
		"project-a": {ID: "project-a", UserID: "user-a", Type: "drama"},
	}}
	workbench := newFakeWorkbench(t, store)
	if _, err := workbench.Detail("user-a", "project-a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}
