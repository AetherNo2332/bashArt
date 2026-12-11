package bootstrap

import (
	"errors"
	"testing"
	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/storage"
)

func TestResourceOutputAdapterMissingOwnersFailClosed(t *testing.T) {
	host := resourceOutputAdapter{}
	if _, err := host.ResourceForUploadKey("owner", nil); !errors.Is(err, resource.ErrUnavailable) {
		t.Fatalf("upload key: %v", err)
	}
	if _, err := host.ReserveGeneratedResourceQuota("owner", 1); !errors.Is(err, resource.ErrUnavailable) {
		t.Fatalf("reserve: %v", err)
	}
	host.ReleaseUserUploadQuota("owner", "day", 1)
	host.CommitUserUploadQuota("owner", 1)
	if _, _, err := host.OpenResource("owner", "id"); !errors.Is(err, resource.ErrUnavailable) {
		t.Fatalf("open: %v", err)
	}
	if _, err := host.StoreResourceObject(nil, "", nil); !errors.Is(err, resource.ErrUnavailable) {
		t.Fatalf("store object: %v", err)
	}
	if _, _, err := host.StoreResourceWithWriter(resource.WriteRequest{}, nil, nil); !errors.Is(err, resource.ErrUnavailable) {
		t.Fatalf("store writer: %v", err)
	}
}

func TestResourceOutputAdapterChecksEachOwner(t *testing.T) {
	resources := resourceOutputAdapter{resources: &resource.Service{}}
	if _, err := resources.ReserveGeneratedResourceQuota("owner", 1); !errors.Is(err, resource.ErrUnavailable) {
		t.Fatalf("missing storage owner: %v", err)
	}
	storageOwner := resourceOutputAdapter{storage: &storage.Application{}}
	if _, err := storageOwner.ResourceForUploadKey("owner", nil); !errors.Is(err, resource.ErrUnavailable) {
		t.Fatalf("missing resource owner: %v", err)
	}
}
