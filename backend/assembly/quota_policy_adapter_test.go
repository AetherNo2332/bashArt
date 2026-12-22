package assembly

import (
	"context"
	"testing"

	policysettingsapi "bashart/backend/capability/policysettings/api"
	storagequotaapi "bashart/backend/capability/storagequota/api"
)

type fakeQuotaPolicyModule struct {
	stored     policysettingsapi.StorageQuotaPolicy
	revision   int64
	lastActor  string
	lastExpect int64
	lastSave   policysettingsapi.StorageQuotaPolicy
	saveErr    error
}

func (f *fakeQuotaPolicyModule) GetStorageQuotaPolicy(context.Context) (policysettingsapi.StorageQuotaPolicy, int64, error) {
	return f.stored, f.revision, nil
}

func (f *fakeQuotaPolicyModule) SaveStorageQuotaPolicy(_ context.Context, actorID string, in policysettingsapi.StorageQuotaPolicy, expectedRevision int64) (policysettingsapi.StorageQuotaPolicy, int64, error) {
	f.lastActor, f.lastExpect, f.lastSave = actorID, expectedRevision, in
	if f.saveErr != nil {
		return policysettingsapi.StorageQuotaPolicy{}, 0, f.saveErr
	}
	f.stored, f.revision = in, f.revision+1
	return f.stored, f.revision, nil
}

func (f *fakeQuotaPolicyModule) ResetStorageQuotaPolicy(_ context.Context, actorID string, expectedRevision int64) (policysettingsapi.StorageQuotaPolicy, int64, error) {
	f.lastActor, f.lastExpect = actorID, expectedRevision
	f.revision++
	return policysettingsapi.StorageQuotaPolicy{}, f.revision, nil
}

// quotaPolicyStore maps one policy document between policysettings and the
// storagequota contract field for field and forwards the persisted revision.
func TestQuotaPolicyStore_MapsPolicyFieldsAndRevision(t *testing.T) {
	base, max := int64(100), int64(1000)
	module := &fakeQuotaPolicyModule{
		revision: 7,
		stored: policysettingsapi.StorageQuotaPolicy{
			DefaultBaseBytes: 10,
			GracePeriodDays:  7,
			DailyUploadBytes: 20,
			MaxUploadBytes:   30,
			MaxUserBytes:     40,
			Plans:            []policysettingsapi.QuotaPlanCapacity{{PlanCode: "pro", BaseBytes: 50}},
			Overrides:        []policysettingsapi.QuotaUserOverride{{UserID: "u1", BaseBytes: &base, MaxBytes: &max}},
		},
	}
	adapter := &quotaPolicyStore{policy: module}

	loaded, rev, err := adapter.Load(context.Background())
	if err != nil || rev != 7 {
		t.Fatalf("load = rev %d err %v", rev, err)
	}
	if loaded.DefaultBaseBytes != 10 || loaded.GracePeriodDays != 7 || loaded.DailyUploadBytes != 20 ||
		loaded.MaxUploadBytes != 30 || loaded.MaxUserBytes != 40 {
		t.Fatalf("loaded policy = %+v", loaded)
	}
	if len(loaded.Plans) != 1 || loaded.Plans[0] != (storagequotaapi.PlanCapacity{PlanCode: "pro", BaseBytes: 50}) {
		t.Fatalf("loaded plans = %+v", loaded.Plans)
	}
	if len(loaded.Overrides) != 1 || loaded.Overrides[0].UserID != "u1" ||
		loaded.Overrides[0].BaseBytes == nil || *loaded.Overrides[0].BaseBytes != 100 ||
		loaded.Overrides[0].MaxBytes == nil || *loaded.Overrides[0].MaxBytes != 1000 {
		t.Fatalf("loaded overrides = %+v", loaded.Overrides)
	}

	savedRev, err := adapter.Save(context.Background(), "admin-1", loaded, 7)
	if err != nil || savedRev != 8 {
		t.Fatalf("save = rev %d err %v", savedRev, err)
	}
	if module.lastActor != "admin-1" || module.lastExpect != 7 {
		t.Fatalf("save call = actor %q expected %d", module.lastActor, module.lastExpect)
	}
	if len(module.lastSave.Plans) != 1 || len(module.lastSave.Overrides) != 1 ||
		module.lastSave.Overrides[0].BaseBytes == nil || *module.lastSave.Overrides[0].BaseBytes != 100 {
		t.Fatalf("saved policy = %+v", module.lastSave)
	}

	resetRev, err := adapter.Reset(context.Background(), "admin-2", 8)
	if err != nil || resetRev != 9 {
		t.Fatalf("reset = rev %d err %v", resetRev, err)
	}
	if module.lastActor != "admin-2" || module.lastExpect != 8 {
		t.Fatalf("reset call = actor %q expected %d", module.lastActor, module.lastExpect)
	}
}
