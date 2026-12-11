package adapters

import (
	"errors"
	"reflect"
	"testing"

	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

type fakeSettingsStore struct {
	latest    *model.UserOSSSetting
	latestErr error
	history   []model.UserOSSSetting
	userID    string
}

func (s *fakeSettingsStore) LatestUserSetting(userID string) (*model.UserOSSSetting, error) {
	s.userID = userID
	return s.latest, s.latestErr
}

func (s *fakeSettingsStore) UserSettingForUser(string, string) (*model.UserOSSSetting, error) {
	return nil, nil
}

func (s *fakeSettingsStore) UserSettingHistory(string) ([]model.UserOSSSetting, error) {
	return s.history, nil
}

func TestSettingsMissingUserSettingUsesDefaults(t *testing.T) {
	store := &fakeSettingsStore{latestErr: resource.ErrNotFound}
	settings := NewSettings(SettingsDependencies{Store: store, Decrypt: func(*storage.Settings) (bool, error) { return true, nil }})
	id, value, err := settings.User("owner")
	if err != nil || id != "" {
		t.Fatalf("missing setting = (%q, %v)", id, err)
	}
	if !reflect.DeepEqual(value, storage.NormalizeSettings(storage.Settings{})) {
		t.Fatalf("default settings = %+v", value)
	}
	if store.userID != "owner" {
		t.Fatalf("store saw user %q", store.userID)
	}
}

func TestSettingsDecryptFailureKeepsCause(t *testing.T) {
	failure := errors.New("bad key")
	store := &fakeSettingsStore{latest: &model.UserOSSSetting{ID: "setting", ValueJSON: `{"provider":"aliyun"}`}}
	settings := NewSettings(SettingsDependencies{Store: store, Decrypt: func(*storage.Settings) (bool, error) { return false, failure }})
	_, _, err := settings.User("owner")
	if !errors.Is(err, failure) {
		t.Fatalf("decrypt error = %v, want the cause", err)
	}
}

func TestSettingsFailsClosedWithoutStore(t *testing.T) {
	settings := NewSettings(SettingsDependencies{})
	if _, _, err := settings.User("owner"); !errors.Is(err, resource.ErrUnavailable) {
		t.Fatalf("nil store = %v, want ErrUnavailable", err)
	}
	if _, err := settings.UserVersion("owner", "id"); !errors.Is(err, resource.ErrUnavailable) {
		t.Fatalf("nil store version = %v, want ErrUnavailable", err)
	}
	if _, err := settings.UserHistory("owner"); !errors.Is(err, resource.ErrUnavailable) {
		t.Fatalf("nil store history = %v, want ErrUnavailable", err)
	}
}

type fakeQuotaOwner struct {
	reserved string
	size     int64
	released bool
}

func (o *fakeQuotaOwner) ReserveUserUploadQuota(id string, n int64) (string, error) {
	o.reserved, o.size = id, n
	return "reservation", nil
}
func (o *fakeQuotaOwner) ReserveGeneratedResourceQuota(string, int64) (string, error) {
	return "", nil
}
func (o *fakeQuotaOwner) ReserveRetryUploadQuota(string, int64) (string, error) {
	return "", nil
}
func (o *fakeQuotaOwner) ReleaseUserUploadQuota(string, string, int64) { o.released = true }
func (o *fakeQuotaOwner) ReleaseRetryUploadQuota(string, string, int64) {
}
func (o *fakeQuotaOwner) CommitUserUploadQuota(string, int64) {}
func (o *fakeQuotaOwner) ReleaseChunkUploadSession(string, string) error {
	return nil
}

func TestQuotaForwardsReservation(t *testing.T) {
	owner := &fakeQuotaOwner{}
	quota := NewQuota(owner)
	id, err := quota.ReserveUpload("owner", 42)
	if err != nil || id != "reservation" || owner.reserved != "owner" || owner.size != 42 {
		t.Fatalf("reservation = (%q, %v), owner = %+v", id, err, owner)
	}
	quota.ReleaseUpload("owner", "day", 42)
	if !owner.released {
		t.Fatal("release did not reach the owner")
	}
}

func TestQuotaFailsClosedWithoutOwner(t *testing.T) {
	quota := NewQuota(nil)
	if _, err := quota.ReserveUpload("owner", 1); !errors.Is(err, resource.ErrUnavailable) {
		t.Fatalf("nil owner = %v, want ErrUnavailable", err)
	}
	if err := quota.ReleaseChunkUploadSession("owner", "reservation"); !errors.Is(err, resource.ErrUnavailable) {
		t.Fatalf("nil owner release = %v, want ErrUnavailable", err)
	}
}
