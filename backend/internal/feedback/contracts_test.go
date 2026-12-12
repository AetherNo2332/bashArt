package feedback

import "testing"

type typedNilStore struct{ Store }

func TestMissingStoreFailsClosed(t *testing.T) {
	var store *typedNilStore
	constructed := New(store, nil)
	if constructed.store != nil {
		t.Fatal("constructor retained typed nil store")
	}
	for _, svc := range []*Service{nil, constructed, {store: store}} {
		if _, err := svc.MyFeedbacks(nil); err == nil {
			t.Fatal("missing store accepted")
		}
	}
}

type typedNilUploader struct{ Uploader }

func TestTypedNilUploaderFailsClosed(t *testing.T) {
	var uploader *typedNilUploader
	svc := New(nil, uploader)
	if svc.uploader != nil {
		t.Fatal("constructor retained typed nil uploader")
	}
	svc.uploader = uploader
	if _, err := svc.upload("u", nil, "image"); err == nil {
		t.Fatal("typed nil uploader accepted")
	}
}
