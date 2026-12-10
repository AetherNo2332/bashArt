package referral

import "testing"

type typedNilStore struct{ Store }

func TestMissingStoreFailsClosed(t *testing.T) {
	var store *typedNilStore
	constructed := New(store, nil)
	if constructed.store != nil {
		t.Fatal("constructor retained typed nil store")
	}
	for _, svc := range []*Service{nil, constructed, {store: store}} {
		if _, err := svc.ReferralAvailable(nil); err == nil {
			t.Fatal("missing store accepted")
		}
	}
}

type typedNilAuditor struct{ SettingAuditor }

func TestTypedNilAuditorFailsClosed(t *testing.T) {
	var auditor *typedNilAuditor
	svc := New(nil, auditor)
	if svc.audit != nil {
		t.Fatal("constructor retained typed nil auditor")
	}
	if !missingDependency(auditor) {
		t.Fatal("typed nil auditor accepted")
	}
}
