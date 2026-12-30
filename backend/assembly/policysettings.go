package assembly

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"bashart/backend/capability/audit"
	"bashart/backend/capability/policysettings"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	policystore "bashart/backend/capability/policysettings/store"
	policysurface "bashart/backend/capability/policysettings/surface/http"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/sqldb"
)

// wirePolicysettings adapts the settings store.
func wirePolicysettings(handle *sqldb.DB, now func() time.Time, newID func() (string, error), audit *audit.Module,
	authorize func(context.Context, *http.Request) (string, error), codec *storageCodec) (*policysettings.Module, http.Handler, error) {
	store, err := policystore.New(policystore.Deps{
		DB: handle,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.policysettings.store", "settings store wiring failed", err)
	}
	module, err := policysettings.New(policysettingsapi.Deps{
		Values: store, Now: now, NewID: newID, Audit: audit, CredentialCodec: codec,
		Reset: store,
		Keys:  append(append(append(s2SettingSpecs(), affiliateSettingSpecs()...), creditPolicySettingSpecs()...), capabilityPolicySettingSpecs()...),
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.policysettings", "settings module wiring failed", err)
	}
	handler, err := policysurface.New(policysurface.Deps{Store: module, Authorize: authorize})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.policysettings.surface", "settings http wiring failed", err)
	}
	return module, handler, nil
}

// seedPolicysettings ensures the built-in policy keys exist before any
// capability reads them. SeedDefaults only inserts absent keys, so a restart
// never overwrites an administrator's value. A seeding failure is a startup
// failure: serving with a half-configured policy would make switches depend on
// which startup won.
func seedPolicysettings(policy *policysettings.Module) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := policy.SeedDefaults(ctx)
	return err
}

// storageSettingValue is the JSON shape stored in policysettings for a bucket.
type storageSettingValue struct {
	Bucket     string `json:"bucket"`
	Endpoint   string `json:"endpoint"`
	CDNBaseURL string `json:"cdn_base_url"`
}

func lookupFromPolicy(policy *policysettings.Module, prefix string) func(ctx context.Context, id string) (string, string, string, bool, error) {
	return func(ctx context.Context, id string) (string, string, string, bool, error) {
		if policy == nil || id == "" {
			return "", "", "", false, nil
		}
		return storageSettingByKey(ctx, policy, prefix+id)
	}
}

// storageSettingByKey reads one complete setting key and decodes the bucket
// descriptor. Keeping it separate means the system-level lookup uses a full key
// and never trips the "empty id" guard of the prefix helper.
func storageSettingByKey(ctx context.Context, policy *policysettings.Module, key string) (string, string, string, bool, error) {
	{
		setting, ok, err := policy.Get(ctx, key)
		if err != nil || !ok {
			return "", "", "", false, err
		}
		var value storageSettingValue
		if err := json.Unmarshal(setting.Value, &value); err != nil {
			return "", "", "", false, errclass.Wrap(errclass.ClassInternal, "assembly.assets.setting", "storage setting is not valid JSON", err)
		}
		return value.Bucket, value.Endpoint, value.CDNBaseURL, true, nil
	}
}

// systemLookup reads the exact storage.system key (the third level of the
// bucket fallback).
func systemLookup(policy *policysettings.Module) func(ctx context.Context) (string, string, string, bool, error) {
	return func(ctx context.Context) (string, string, string, bool, error) {
		if policy == nil {
			return "", "", "", false, nil
		}
		return storageSettingByKey(ctx, policy, "storage.system")
	}
}

// SystemStorageSetting reads the persisted system-level storage descriptor
// (storage.system) for the startup env↔policy consistency check. An absent row
// reports ok=false; assembly owns this read so capability code never imports
// policysettings.
func (s *Slice1) SystemStorageSetting(ctx context.Context) (bucket, endpoint, cdnBaseURL string, ok bool, err error) {
	if s.Policy == nil {
		return "", "", "", false, nil
	}
	return storageSettingByKey(ctx, s.Policy, "storage.system")
}
