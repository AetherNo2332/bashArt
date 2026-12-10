package responseinterception

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type settingStore struct {
	row     *Record
	loadErr error
	saveErr error
	saved   *Record
	loads   int
}

func (s *settingStore) Load() (*Record, error) {
	s.loads++
	return s.row, s.loadErr
}

func (s *settingStore) Save(value Record) error {
	if s.saveErr != nil {
		return s.saveErr
	}
	s.saved = &value
	return nil
}

type settingHost struct {
	gateErr  error
	auditErr error
	before   Setting
	after    Setting
	audits   int
}

func (h *settingHost) RequireAdmin(*model.User) error { return h.gateErr }

func (h *settingHost) RecordUpdate(_ *model.User, before, after Setting) error {
	h.audits++
	h.before, h.after = before, after
	return h.auditErr
}

func (h *settingHost) FailureMessage(error) string { return "safe failure" }

func TestMissingDependenciesFailClosed(t *testing.T) {
	var absentStore *settingStore
	var absentHost *settingHost
	for _, svc := range []*Service{
		nil,
		New(nil, &settingHost{}),
		New(&settingStore{}, nil),
		New(absentStore, &settingHost{}),
		New(&settingStore{}, absentHost),
		&Service{store: absentStore, host: &settingHost{}},
		&Service{store: &settingStore{}, host: absentHost},
	} {
		_, err := svc.AdminResponseInterceptionSetting(&model.User{ID: "admin"})
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != 503 {
			t.Fatalf("unwired admin read error = %v", err)
		}
		if _, err := svc.UpdateResponseInterceptionSetting(&model.User{ID: "admin"}, Setting{}); !errors.As(err, &appErr) || appErr.Status != 503 {
			t.Fatalf("unwired update error = %v", err)
		}
		if got := svc.InterceptResponseText("upstream secret"); got != UnavailableMessage {
			t.Fatalf("unwired runtime exposed input: %q", got)
		}
		if got := svc.UserFacingErrorMessage(errors.New("upstream secret")); got != UnavailableMessage {
			t.Fatalf("unwired error runtime exposed input: %q", got)
		}
	}
}

func TestNewNormalizesTypedNilPorts(t *testing.T) {
	var store *settingStore
	var host *settingHost
	svc := New(store, host)
	if svc.store != nil || svc.host != nil {
		t.Fatal("typed nil ports were retained")
	}
}

func TestAuthorizationAndStoreErrorsRetainIdentity(t *testing.T) {
	denied := errors.New("denied")
	store, host := &settingStore{}, &settingHost{gateErr: denied}
	svc := New(store, host)
	if _, err := svc.UpdateResponseInterceptionSetting(&model.User{ID: "user"}, Setting{}); !errors.Is(err, denied) {
		t.Fatalf("gate error lost: %v", err)
	}
	if store.loads != 0 || store.saved != nil || host.audits != 0 {
		t.Fatal("denied update accessed settings")
	}
	host.gateErr = nil
	store.loadErr = errors.New("load failed")
	if _, err := svc.AdminResponseInterceptionSetting(&model.User{ID: "admin"}); !errors.Is(err, store.loadErr) {
		t.Fatalf("store error lost: %v", err)
	}
	if got := svc.InterceptResponseText(" raw "); got != "raw" {
		t.Fatalf("configured read-error fallback changed: %q", got)
	}
}

func TestUpdatePreservesCreationTimeAndWriteBeforeAudit(t *testing.T) {
	created := time.Unix(123, 0)
	store := &settingStore{row: &Record{ValueJSON: `{"enabled":false,"rules":[]}`, CreatedAt: created}}
	host := &settingHost{auditErr: errors.New("audit failed")}
	svc := New(store, host)
	value := Setting{Enabled: true, Rules: []Rule{{Contains: " 429 ", Replace: " retry "}}}
	if _, err := svc.UpdateResponseInterceptionSetting(&model.User{ID: "admin"}, value); !errors.Is(err, host.auditErr) {
		t.Fatalf("audit error lost: %v", err)
	}
	if store.saved == nil || store.saved.CreatedAt != created || store.saved.UpdatedBy != "admin" {
		t.Fatalf("saved metadata = %#v", store.saved)
	}
	if host.audits != 1 || host.before.Enabled || !host.after.Enabled || host.after.Rules[0].Contains != "429" {
		t.Fatalf("audit transition = %#v -> %#v", host.before, host.after)
	}
	var saved Setting
	if err := json.Unmarshal([]byte(store.saved.ValueJSON), &saved); err != nil || saved.Rules[0].Replace != "retry" {
		t.Fatalf("saved value = %#v, error = %v", saved, err)
	}
	store.saved, store.saveErr = nil, errors.New("save failed")
	if _, err := svc.UpdateResponseInterceptionSetting(&model.User{ID: "admin"}, value); !errors.Is(err, store.saveErr) {
		t.Fatalf("save error lost: %v", err)
	}
	if host.audits != 1 {
		t.Fatal("failed write was audited as successful")
	}
}

func TestLoadDefaultsMalformedJSONAndRuntimeProjection(t *testing.T) {
	store, host := &settingStore{}, &settingHost{}
	svc := New(store, host)
	setting, err := svc.AdminResponseInterceptionSetting(&model.User{ID: "admin"})
	if err != nil || setting.Rules == nil || len(setting.Rules) != 0 || setting.Enabled {
		t.Fatalf("absent setting = %#v, error = %v", setting, err)
	}
	store.row = &Record{ValueJSON: `{"enabled":`}
	_, err = svc.AdminResponseInterceptionSetting(&model.User{ID: "admin"})
	var syntaxErr *json.SyntaxError
	if !errors.As(err, &syntaxErr) {
		t.Fatalf("JSON error identity lost: %v", err)
	}
	store.row.ValueJSON = `{"enabled":true,"rules":[{"contains":"FAILURE","replace":"retry"}]}`
	if got := svc.UserFacingErrorMessage(errors.New("raw failure")); got != "retry" {
		t.Fatalf("safe message was not intercepted: %q", got)
	}
}
