package assembly

import (
	"database/sql"
	"net/http"
	"time"

	"bashart/backend/capability/announcements"
	announcementsapi "bashart/backend/capability/announcements/api"
	announcementsstore "bashart/backend/capability/announcements/store"
	announcementssurface "bashart/backend/capability/announcements/surface/http"
	"bashart/backend/capability/audit"
	"bashart/backend/capability/identity"
	"bashart/backend/foundation/errclass"
)

// Compile-time contract bindings between capability/announcements and the
// composition root's adapters.
var (
	_ announcementsapi.AnnouncementAdmin  = (*announcements.Module)(nil)
	_ announcementsapi.AnnouncementReader = (*announcements.Module)(nil)
	_ announcementsapi.BannerAdmin        = (*announcements.Module)(nil)
	_ announcementsapi.BannerReader      = (*announcements.Module)(nil)
)

// wireAnnouncements builds the announcements store, module and HTTP surface.
// The store owns announcements, user_announcement_reads and
// banner_announcements; image references reuse the assets capability, this
// capability opens no upload storage.
func wireAnnouncements(
	db *sql.DB,
	dialect string,
	now func() time.Time,
	newID func() (string, error),
	auth *identity.Module,
	auditModule *audit.Module,
) (*announcements.Module, http.Handler, error) {
	store, err := announcementsstore.New(announcementsstore.Deps{
		DB:      announcementsstore.WrapSQL(db),
		Dialect: announcementsstore.Dialect(dialect),
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.announcements.store", "announcements store wiring failed", err)
	}
	module, err := announcements.New(announcements.Deps{
		Announcements: store,
		Banners:       store,
		Audit:         auditModule,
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
