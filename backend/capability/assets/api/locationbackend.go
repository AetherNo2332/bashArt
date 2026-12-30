// axis: assets.api.location-backend | root: LocationBackend

package api

// LocationBackend is the resolved object-storage backend that owns the bytes of
// one resource. Objects is nil only for a legacy resource that carried no
// placement facts: the caller then keeps its existing current-default path,
// never silently reassigns the row to another provider. Bucket/Endpoint/CDNBaseURL
// are the non-secret placement facts the bound snapshot recorded; CDNBaseURL is
// empty when the bound snapshot no longer matches the active platform placement
// (the read falls back to the origin).
// seam: assets/location / 解析后的对象存储后端与端口集合，内部形状
type LocationBackend struct {
	Objects    Objects
	Bucket     string
	Endpoint   string
	CDNBaseURL string
	// Provider and delivery policy are the read-exit facts decoded from the
	// bound snapshot. CDNAuthMode is "" / public / qiniu; RequireCDN forbids an
	// origin fallback; AllowPrivateProxy opens the private-origin proxy read.
	Provider          string
	CDNAuthMode       string
	RequireCDN        bool
	AllowPrivateProxy bool
	// Legacy marks an unbound resource that recorded no placement facts: its
	// bytes are served from the existing current default and the fact is
	// reported, never fabricated as a bound snapshot.
	Legacy bool
}
