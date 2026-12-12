package announcement

import "testing"

type typedNilStore struct{ Store }

func TestMissingStoreFailsClosed(t *testing.T) {
	var store *typedNilStore
	constructed := New(store, Deps{})
	if constructed.store != nil {
		t.Fatal("constructor retained typed nil store")
	}
	for _, svc := range []*Service{nil, constructed, {store: store}} {
		if _, err := svc.ActiveBannerAnnouncements(); err == nil {
			t.Fatal("missing store accepted")
		}
	}
}
