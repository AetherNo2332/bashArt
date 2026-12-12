package drama

import (
	"errors"
	"gorm.io/gorm"
	"sync"
	"yingce/backend/internal/model"
	projectapp "yingce/backend/internal/project/application"
	"yingce/backend/internal/repository"
)

// Only the voice-library path is exposed to this fixture. The embedded ports
// are not substitutes for project operations; unsupported calls fail in tests.
type fixtureProjectStore struct {
	projectapp.Store
	repo *repository.Repository
}

func fixtureProjectError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return projectapp.ErrNotFound
	}
	return err
}
func (s fixtureProjectStore) ResourceForUser(user, id string) (*model.Resource, error) {
	return s.repo.ResourceForUser(user, id)
}
func (s fixtureProjectStore) VoiceProfileForUser(user, id string) (*model.VoiceProfile, error) {
	row, err := s.repo.VoiceProfileForUser(user, id)
	return row, fixtureProjectError(err)
}
func (s fixtureProjectStore) VoiceProfileBySampleResource(user, id string) (*model.VoiceProfile, error) {
	row, err := s.repo.VoiceProfileBySampleResource(user, id)
	return row, fixtureProjectError(err)
}
func (s fixtureProjectStore) VoiceProfiles(user string) ([]model.VoiceProfile, error) {
	return s.repo.VoiceProfiles(user)
}
func (s fixtureProjectStore) EnsureVoiceProfiles(rows []model.VoiceProfile) error {
	return s.repo.EnsureVoiceProfiles(rows)
}
func (s fixtureProjectStore) CreateVoiceProfile(row *model.VoiceProfile) error {
	return s.repo.CreateVoiceProfile(row)
}
func (s fixtureProjectStore) RenameVoiceProfile(user, id, name string) error {
	return s.repo.RenameVoiceProfile(user, id, name)
}

type fixtureProjectHost struct {
	projectapp.Host
	locker sync.Mutex
}

func (h *fixtureProjectHost) CharacterTaskLocker() sync.Locker { return &h.locker }
func (s *fixtureJobs) projectRuntime() *projectapp.Runtime {
	if s.project == nil {
		runtime, err := projectapp.NewRuntime(fixtureProjectStore{repo: s.repo}, &fixtureProjectHost{})
		if err != nil {
			s.fake.t.Fatal(err)
		}
		s.project = runtime
	}
	return s.project
}
