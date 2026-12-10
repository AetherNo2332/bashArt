package drama

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills"
	"yingce/backend/internal/timeline"
)

// runtimeFixture retains only fixture handles. All business state and rules
// belong to the actual Runtime; upstream execution is a narrow test port.
type runtimeFixture struct {
	*Runtime
	repo *repository.Repository
	jobs *fixtureJobs
}

type CreateTaskRequest struct {
	ProjectID, Type, Operation, Prompt, LogicalModelID, Model string
	Input                                                     map[string]any
}
type renderProject = timeline.RenderProject
type timelineRenderResult struct {
	ResourceID  string `json:"resourceId"`
	DurationMs  int64  `json:"durationMs"`
	SubtitleSRT string `json:"subtitleSrt"`
}

var buildRenderSubtitleSRT = timeline.BuildRenderSubtitleSRT

func newFixtureRuntime(t *testing.T, fake *fakeDramaBackend) *runtimeFixture {
	t.Helper()
	repo := repository.New(fake.db)
	jobs := &fixtureJobs{repo: repo, fake: fake, failures: make(map[string]error)}
	worker := &fixtureWorker{wake: make(chan struct{}, 1)}
	runtime, err := NewRuntime(Dependencies{
		Store: &runtimeFixtureStore{repo: repo}, Coordinator: fixtureCoordinator{}, Worker: worker,
		Models: fixtureModels{repo: repo, skills: skills.New(repo, t.TempDir(), nil)}, DeleteProject: func(user, id string) error { return fmt.Errorf("fixture deletion is not configured") },
		Jobs: JobPorts{Tasks: jobs, Media: jobs, Canvas: jobs, Tails: jobs}, PlatformTasks: jobs,
	})
	if err != nil {
		t.Fatal(err)
	}
	jobs.runtime = runtime
	return &runtimeFixture{Runtime: runtime, repo: repo, jobs: jobs}
}

func newFixtureDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "drama.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

type fixtureWorker struct{ wake chan struct{} }

func (*fixtureWorker) RunLoop(func(context.Context)) bool { return false }
func (*fixtureWorker) RunTask(fn func()) bool             { fn(); return true }
func (*fixtureWorker) IsDraining() bool                   { return false }
func (w *fixtureWorker) WakeScheduler() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}
func (w *fixtureWorker) SchedulerWake() <-chan struct{} { return w.wake }
func (*fixtureWorker) WakeDispatcher()                  {}

type fixtureCoordinator struct{}

func (fixtureCoordinator) Acquire(context.Context, string, int, time.Duration) (func(), bool, error) {
	return func() {}, true, nil
}
func (fixtureCoordinator) AcquireWithWait(context.Context, string, int, time.Duration) (func(), error) {
	return func() {}, nil
}

// Old assertions inspect typed values; call the private owner directly rather
// than converting Raw JSON through float64 or maintaining app business shims.
func (s *runtimeFixture) ListDramas(user string, req DramaListRequest) (map[string]any, error) {
	return s.listDramas(user, req)
}
func (s *runtimeFixture) SetDramaCastVoice(user, project, cast string, req SetDramaCastVoiceRequest, clear bool) (map[string]any, error) {
	return s.setDramaCastVoice(user, project, cast, req, clear)
}
func (s *runtimeFixture) AddDramaCastLook(user, project, cast string, req DramaCastLookRequest) (map[string]any, error) {
	return s.addDramaCastLook(user, project, cast, req)
}
func (s *runtimeFixture) DramaTakes(user, project, owner, kind string) (map[string]any, error) {
	return s.dramaTakes(user, project, owner, kind)
}
func (s *runtimeFixture) ListVoiceProfiles(user string) ([]model.VoiceProfile, error) {
	profiles, err := s.jobs.projectRuntime().ListVoiceProfiles(user)
	if err != nil {
		return nil, err
	}
	rows := make([]model.VoiceProfile, 0, len(profiles))
	for _, profile := range profiles {
		row, err := s.repo.VoiceProfileForUser(user, profile.ID)
		if err != nil {
			return nil, err
		}
		rows = append(rows, *row)
	}
	return rows, nil
}
func seedAppCanvasDoc(t *testing.T, db *gorm.DB, row *model.CanvasProject, document string) {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal([]byte(document), &value); err != nil {
		t.Fatal(err)
	}
	wantRevision := row.Revision
	seed := *row
	seed.Revision = 0
	repo := repository.New(db)
	if err := repo.UpsertCanvasDocument(&seed, value); err != nil {
		t.Fatal(err)
	}
	for seed.Revision < wantRevision {
		if err := repo.UpsertCanvasDocument(&seed, value); err != nil {
			t.Fatal(err)
		}
	}
	reloaded, err := repo.CanvasProjectForUser(seed.UserID, seed.ID)
	if err != nil {
		t.Fatal(err)
	}
	*row = *reloaded
}
func intPtr(value int) *int { return &value }
