package assembly

import (
	"context"
	"net/http"
	"time"

	"bashart/backend/capability/announcements"
	announcementsapi "bashart/backend/capability/announcements/api"
	announcementsstore "bashart/backend/capability/announcements/store"
	announcementssurface "bashart/backend/capability/announcements/surface/http"
	"bashart/backend/capability/assets"
	"bashart/backend/capability/audit"
	"bashart/backend/capability/identity"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/sqldb"
)

// Compile-time contract bindings between capability/announcements and the
// composition root's adapters.
var (
	_ announcementsapi.AnnouncementAdmin  = (*announcements.Module)(nil)
	_ announcementsapi.AnnouncementReader = (*announcements.Module)(nil)
	_ announcementsapi.BannerAdmin        = (*announcements.Module)(nil)
	_ announcementsapi.BannerReader      = (*announcements.Module)(nil)
)

// announcementReferences adapts the assets reference-ledger module onto the
// announcements AssetReferences port. The closure resolves the live assets
// module at call time: announcements is wired before assets, so there is no
// construction cycle. Assets keeps the reference facts; announcements only
// projects the narrow image gate and ledger bindings.
type announcementReferences struct {
	assets func() *assets.Module
}

func (a announcementReferences) ResourceByID(ctx context.Context, resourceID string) (announcementsapi.ImageResource, error) {
	module := a.assets()
	if module == nil {
		return announcementsapi.ImageResource{}, errclassInternal("assembly.announcements.assets", "assets reference port is not wired")
	}
	resource, err := module.ResourceByID(ctx, resourceID)
	if err != nil {
		return announcementsapi.ImageResource{}, err
	}
	return announcementsapi.ImageResource{
		ID:     resource.ID,
		Kind:   resource.Kind,
		Status: resource.Status,
	}, nil
}

func (a announcementReferences) AcquireReference(ctx context.Context, ownerUserID, refID, resourceID, kind string) error {
	module := a.assets()
	if module == nil {
		return errclassInternal("assembly.announcements.assets", "assets reference port is not wired")
	}
	// The announcement binding carries no asset version; the empty assetID and
	// versionID let the ledger record the current row reference.
	return module.AcquireAssetReference(ctx, ownerUserID, refID, resourceID, kind, "", "")
}

func (a announcementReferences) ReleaseReference(ctx context.Context, ownerUserID, refID string) error {
	module := a.assets()
	if module == nil {
		return errclassInternal("assembly.announcements.assets", "assets reference port is not wired")
	}
	return module.ReleaseAssetReference(ctx, ownerUserID, refID)
}

func (a announcementReferences) ReferenceDetails(ctx context.Context, resourceID string) ([]announcementsapi.ImageReference, error) {
	module := a.assets()
	if module == nil {
		return nil, errclassInternal("assembly.announcements.assets", "assets reference port is not wired")
	}
	refs, err := module.ReferenceDetails(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	out := make([]announcementsapi.ImageReference, 0, len(refs))
	for _, ref := range refs {
		out = append(out, announcementsapi.ImageReference{Kind: ref.Kind, ID: ref.ID})
	}
	return out, nil
}

// wireAnnouncements builds the announcements store, module and HTTP surface.
// The store owns announcements, user_announcement_reads and
// banner_announcements; image references reuse the assets capability, this
// capability opens no upload storage. references resolves the live assets
// module through a late-bound closure to avoid the wiring cycle.
func wireAnnouncements(
	handle *sqldb.DB,
	now func() time.Time,
	newID func() (string, error),
	auth *identity.Module,
	auditModule *audit.Module,
	references func() *assets.Module,
) (*announcements.Module, http.Handler, error) {
	store, err := announcementsstore.New(announcementsstore.Deps{
		DB: handle,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.announcements.store", "announcements store wiring failed", err)
	}
	module, err := announcements.New(announcements.Deps{
		Announcements: store,
		Banners:       store,
		Audit:         auditModule,
		References:    announcementReferences{assets: references},
		Now:           now,
		NewID:         newID,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.announcements", "announcements module wiring failed", err)
	}
	handler, err := announcementssurface.New(announcementssurface.Deps{
		Announcements:      module,
		AnnouncementReader: module,
		Banners:            module,
		BannerReader:       module,
		UserID:             sessionUserID(auth),
		AdminActor: func(r *http.Request) (string, error) {
			return adminActor(auth)(r.Context(), r)
		},
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.announcements.surface", "announcements http wiring failed", err)
	}
	return module, handler, nil
}
