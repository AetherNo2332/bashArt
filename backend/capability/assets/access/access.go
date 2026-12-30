// axis: assets.access | root: Descriptor

// Package access enforces one invariant: a read URL is signed once per window and
// the storage coordinates it carries are sealed, never readable or forgeable by
// the client. It also owns the object-storage setting fallback.
//
// D12 (Slice 1): there is no user storage-history source, so the fallback is
// StorageSetting -> System. The old middle (user history) level is deleted from
// this package rather than left as a lookup that could only answer "not
// configured".
package access

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"bashart/backend/capability/assets/access/internal"
	"bashart/backend/capability/assets/api"
)

// resources is the narrow resource read port (satisfied by api.Store).
type resources interface {
	Resource(ctx context.Context, userID, resourceID string) (api.Resource, error)
}

// resolver resolves the object-storage backend bound to a resource (location
// invariant). It returns a legacy backend with no object handle when the
// resource keeps the existing current-default path.
type resolver interface {
	Resolve(ctx context.Context, resource api.Resource) (api.LocationBackend, error)
}

// objectStream is the local narrow streaming port. A bound backend satisfies it
// when it implements the optional streaming read extension; the assertion
// stays on this declared seam rather than naming the api port from a subpackage.
type objectStream interface {
	ReadStream(ctx context.Context, key string, start, length int64) (io.ReadCloser, int64, error)
}

// Descriptor is the sealed payload of a signed URL: the storage coordinates and
// the expiry, encrypted so the client cannot read or forge them.
type Descriptor struct {
	ResourceID string
	UserID     string
	ObjectKey  string
	Mode       string
	ExpiresAt  time.Time
}

// Deps is the subpackage's complete dependency statement. The two setting
// lookups are injected functions because the levels live in other capabilities.
type Deps struct {
	Resources      resources
	Resolver       resolver
	StorageSetting func(ctx context.Context, id string) (bucket, endpoint, cdn string, ok bool, err error)
	System         func(ctx context.Context) (bucket, endpoint, cdn string, ok bool, err error)
	Now            func() time.Time
	SealKey        []byte
	// TTL resolves the lifetime of a browser-facing signed read URL. It is a
	// resolver, not a value: the assets policy may change between two sign
	// calls and a URL must honour the policy in force when it is issued. A nil
	// resolver, or a non-positive result, keeps the built-in policy default.
	TTL func(ctx context.Context) time.Duration
	// ProviderTTL resolves the lifetime of a read URL handed to an external
	// provider (generation/model input). It never borrows the browser lifetime:
	// a provider reads the object on its own schedule. A nil resolver, or a
	// non-positive result, keeps the built-in provider default.
	ProviderTTL func(ctx context.Context) time.Duration
	Divisor     int
}

// Signed-URL lifetimes without an injected policy resolver. They mirror the
// assets policy document defaults (api.DefaultAccessURLTTLSeconds /
// api.DefaultProviderAccessURLTTLSeconds) so the unwired fallback and the
// unpinned policy agree on one caliber.
const (
	defaultAccessURLTTL   = time.Duration(api.DefaultAccessURLTTLSeconds) * time.Second
	defaultProviderURLTTL = time.Duration(api.DefaultProviderAccessURLTTLSeconds) * time.Second
)

// T is the access facade. Its fields are frozen at construction.
type T struct {
	resources      resources
	resolver       resolver
	storageSetting func(ctx context.Context, id string) (bucket, endpoint, cdn string, ok bool, err error)
	system         func(ctx context.Context) (bucket, endpoint, cdn string, ok bool, err error)
	now            func() time.Time
	sealKey        []byte
	ttl            func(ctx context.Context) time.Duration
	providerTTL    func(ctx context.Context) time.Duration
	divisor        int
}

// New validates the ports and the sealing key.
func New(deps Deps) (*T, error) {
	if deps.Resources == nil {
		return nil, fmt.Errorf("%w: access needs Resources", api.ErrInvalidInput)
	}
	if deps.Resolver == nil {
		return nil, fmt.Errorf("%w: access needs the location Resolver", api.ErrInvalidInput)
	}
	if deps.StorageSetting == nil || deps.System == nil {
		return nil, fmt.Errorf("%w: access needs the StorageSetting and System lookups", api.ErrInvalidInput)
	}
	if deps.Now == nil {
		return nil, fmt.Errorf("%w: access needs Now", api.ErrInvalidInput)
	}
	if len(deps.SealKey) != internal.KeySize {
		return nil, fmt.Errorf("%w: access needs a %d byte seal key", api.ErrInvalidInput, internal.KeySize)
	}
	ttl := ttlResolver(deps.TTL, defaultAccessURLTTL)
	providerTTL := ttlResolver(deps.ProviderTTL, defaultProviderURLTTL)
	divisor := deps.Divisor
	if divisor <= 0 {
		divisor = 4
	}
	return &T{
		resources:      deps.Resources,
		resolver:       deps.Resolver,
		storageSetting: deps.StorageSetting,
		system:         deps.System,
		now:            deps.Now,
		sealKey:        append([]byte{}, deps.SealKey...),
		ttl:            ttl,
		providerTTL:    providerTTL,
		divisor:        divisor,
	}, nil
}

// ttlResolver returns the lifetime resolver, substituting fallback for a nil
// resolver and for a non-positive result. A policy read failure or a missing
// document therefore keeps signing at the default caliber instead of minting a
// URL with no (or a negative) lifetime.
func ttlResolver(resolver func(ctx context.Context) time.Duration, fallback time.Duration) func(ctx context.Context) time.Duration {
	if resolver == nil {
		return func(context.Context) time.Duration { return fallback }
	}
	return func(ctx context.Context) time.Duration {
		if ttl := resolver(ctx); ttl > 0 {
			return ttl
		}
		return fallback
	}
}

// Sign issues the read URL of one resource and mode for the browser. Every call
// inside the same signing window returns a byte-identical URL, so a CDN or
// client cache never sees two URLs for one object. The lifetime is the one the
// injected resolver reports at call time (the assets access_url_ttl_seconds
// policy leaf).
func (t *T) Sign(ctx context.Context, userID, resourceID, mode string) (api.ResolvedURL, error) {
	return t.sign(ctx, t.ttl(ctx), userID, resourceID, mode)
}

// SignForProvider issues the read URL handed to an external provider
// (generation input, model asset input). It shares the signing-window
// discipline with Sign but uses the provider lifetime (the assets
// provider_access_url_ttl_seconds policy leaf): a provider downloads the object
// on its own schedule, never through the browser.
func (t *T) SignForProvider(ctx context.Context, userID, resourceID, mode string) (api.ResolvedURL, error) {
	return t.sign(ctx, t.providerTTL(ctx), userID, resourceID, mode)
}

// sign seals the descriptor of one resource for the given lifetime. The signing
// window stays ttl / divisor, so a longer lifetime never widens the window
// beyond that ratio: URLs of one window remain byte-identical and cacheable.
func (t *T) sign(ctx context.Context, ttl time.Duration, userID, resourceID, mode string) (api.ResolvedURL, error) {
	if userID == "" || resourceID == "" {
		return api.ResolvedURL{}, fmt.Errorf("%w: user_id and resource_id are required", api.ErrInvalidInput)
	}
	mode, err := normaliseMode(mode)
	if err != nil {
		return api.ResolvedURL{}, err
	}
	resource, err := t.resources.Resource(ctx, userID, resourceID)
	if err != nil {
		return api.ResolvedURL{}, internal.StoreError(err)
	}
	if resource.UserID != userID {
		// Ownership mismatch is reported as not-found: never confirm that an
		// object exists to a caller who does not own it.
		return api.ResolvedURL{}, fmt.Errorf("%w: resource %s", api.ErrNotFound, resourceID)
	}
	objectKey := resource.ObjectKey
	if mode == modePlayback {
		objectKey = resource.PlaybackObjectKey
	}
	if objectKey == "" {
		return api.ResolvedURL{}, fmt.Errorf("%w: resource %s has no %s object", api.ErrNotFound, resourceID, mode)
	}
	backend, err := t.resolver.Resolve(ctx, resource)
	if err != nil {
		return api.ResolvedURL{}, err
	}
	// Legacy direct-link fallback: an unbound legacy resource keeps the permanent
	// public URL recorded on its frozen facts row when one exists, mirroring the
	// old site's `publicUrl || signed/proxied URL` order. A bound backend always
	// wins; an empty recorded URL falls through to the StorageSetting -> System
	// default below. The returned link is a stored permanent address, so it
	// carries no signing expiry (ExpiresAt stays nil, not a zero time).
	publicURL := strings.TrimSpace(resource.PublicURL)
	if backend.Objects == nil && publicURL != "" {
		return api.ResolvedURL{URL: publicURL, ExpiresAt: nil}, nil
	}
	setting, err := t.settingFor(ctx, backend)
	if err != nil {
		return api.ResolvedURL{}, err
	}
	_, expiresAt := internal.Window(t.now(), ttl, t.divisor)
	descriptor := internal.Descriptor{
		ResourceID: resource.ID,
		UserID:     userID,
		ObjectKey:  objectKey,
		Mode:       mode,
		ExpiresAt:  expiresAt,
	}
	token, err := internal.Seal(t.sealKey, internal.Encode(descriptor))
	if err != nil {
		return api.ResolvedURL{}, err
	}
	url, err := internal.URL(setting, objectKey, token)
	if err != nil {
		return api.ResolvedURL{}, err
	}
	return api.ResolvedURL{URL: url, ExpiresAt: &expiresAt}, nil
}

// StreamHandle is an open object reader handed to the admin/file read path.
// The caller owns the ReadCloser and must close it. Size is the whole object
// size when known, negative otherwise.
type StreamHandle struct {
	ReadCloser io.ReadCloser
	Size       int64
}

// ReadStream opens the bounded reader for one owner-scoped resource's whole
// object. It resolves the bound backend the same way Sign does and asserts the
// optional streaming extension; a backend that cannot stream fails closed
// instead of loading the whole object into memory.
func (t *T) ReadStream(ctx context.Context, userID, resourceID, mode string) (StreamHandle, error) {
	return t.ReadStreamRange(ctx, userID, resourceID, mode, 0, 0)
}

// ReadStreamRange opens the bounded reader for the object byte range
// [start, start+length). length <= 0 means read from start to EOF. The handler
// parses the Range header with ParseRange and forwards the resolved bounds here;
// an unsatisfiable range surfaces from the backend as a classified error.
func (t *T) ReadStreamRange(ctx context.Context, userID, resourceID, mode string, start, length int64) (StreamHandle, error) {
	if userID == "" || resourceID == "" {
		return StreamHandle{}, fmt.Errorf("%w: user_id and resource_id are required", api.ErrInvalidInput)
	}
	mode, err := normaliseMode(mode)
	if err != nil {
		return StreamHandle{}, err
	}
	resource, err := t.resources.Resource(ctx, userID, resourceID)
	if err != nil {
		return StreamHandle{}, internal.StoreError(err)
	}
	if resource.UserID != userID {
		return StreamHandle{}, fmt.Errorf("%w: resource %s", api.ErrNotFound, resourceID)
	}
	objectKey := resource.ObjectKey
	if mode == modePlayback {
		objectKey = resource.PlaybackObjectKey
	}
	if objectKey == "" {
		return StreamHandle{}, fmt.Errorf("%w: resource %s has no %s object", api.ErrNotFound, resourceID, mode)
	}
	backend, err := t.resolver.Resolve(ctx, resource)
	if err != nil {
		return StreamHandle{}, err
	}
	if backend.Objects == nil {
		return StreamHandle{}, fmt.Errorf("%w: bound backend has no object port", api.ErrLocationUnavailable)
	}
	streamer, ok := backend.Objects.(objectStream)
	if !ok {
		return StreamHandle{}, fmt.Errorf("%w: bound backend does not support streaming", api.ErrLocationUnavailable)
	}
	reader, size, err := streamer.ReadStream(ctx, objectKey, start, length)
	if err != nil {
		return StreamHandle{}, internal.StoreError(err)
	}
	return StreamHandle{ReadCloser: reader, Size: size}, nil
}

// ParseRange delegates the RFC 7231 byte-range parse to the internal pure
// helper; the handler maps ok=false to 416.
func ParseRange(header string, total int64) (start, length int64, ok bool) {
	return internal.ParseRange(header, total)
}

// SanitizeDownloadFilename derives a safe disposition filename from an object key.
func SanitizeDownloadFilename(key string) string { return internal.SanitizeDownloadFilename(key) }

// ContentDisposition builds a RFC 5987 Content-Disposition header value.
func ContentDisposition(disposition, filename string) string {
	return internal.ContentDisposition(disposition, filename)
}

// Seal encrypts a descriptor with AES-256-GCM.
func (t *T) Seal(d Descriptor) (string, error) {
	return internal.Seal(t.sealKey, internal.Encode(internal.Descriptor{
		ResourceID: d.ResourceID,
		UserID:     d.UserID,
		ObjectKey:  d.ObjectKey,
		Mode:       d.Mode,
		ExpiresAt:  d.ExpiresAt,
	}))
}

// Open authenticates and decrypts a descriptor token.
func (t *T) Open(token string) (Descriptor, error) {
	sealed, err := internal.Open(t.sealKey, token)
	if err != nil {
		return Descriptor{}, err
	}
	return Descriptor{
		ResourceID: sealed.ResourceID,
		UserID:     sealed.UserID,
		ObjectKey:  sealed.ObjectKey,
		Mode:       sealed.Mode,
		ExpiresAt:  sealed.ExpiresAt,
	}, nil
}

// settingFor picks the storage coordinates for the signed URL. A bound backend
// supplies its own bucket/endpoint/CDN; a legacy resource with no recorded facts
// keeps the existing current-default fallback (StorageSetting -> System).
func (t *T) settingFor(ctx context.Context, backend api.LocationBackend) (internal.Setting, error) {
	if backend.Objects != nil {
		return internal.Setting{
			Bucket:            backend.Bucket,
			Endpoint:          backend.Endpoint,
			CDNBaseURL:        backend.CDNBaseURL,
			Provider:          backend.Provider,
			CDNAuthMode:       backend.CDNAuthMode,
			RequireCDN:        backend.RequireCDN,
			AllowPrivateProxy: backend.AllowPrivateProxy,
		}, nil
	}
	return t.resolve(ctx)
}

// resolve runs the Slice 1 storage fallback: the named storage profile, then
// the system default. StorageSetting takes a storage profile id, never a user
// id: assembly prefixes it as "storage.setting.<id>" and the policysettings
// catalog only accepts a non-empty id there. Slice 1 has no per-user
// storage-history source (D12) and nothing selects a named profile for a user,
// so the profile level is queried with the empty id, which the wired prefix
// lookup reports as "not configured"; the effective default is the System
// setting. Do not pass a user id here: it would read the unrelated
// "storage.setting.<userID>" key. The user-history middle level is absent (D12).
func (t *T) resolve(ctx context.Context) (internal.Setting, error) {
	var levels [3]internal.Setting
	bucket, endpoint, cdn, ok, err := t.storageSetting(ctx, "")
	if err != nil {
		return internal.Setting{}, internal.StoreError(err)
	}
	if ok {
		levels[0] = internal.Setting{Bucket: bucket, Endpoint: endpoint, CDNBaseURL: cdn}
	}
	bucket, endpoint, cdn, ok, err = t.system(ctx)
	if err != nil {
		return internal.Setting{}, internal.StoreError(err)
	}
	if ok {
		levels[2] = internal.Setting{Bucket: bucket, Endpoint: endpoint, CDNBaseURL: cdn}
	}
	// levels[1] stays empty: D12 dropped the user storage-history level.
	return internal.Resolve(levels[0], levels[1], levels[2])
}

const (
	modeFile     = "file"
	modePlayback = "playback"
)

func normaliseMode(mode string) (string, error) {
	switch mode {
	case "", modeFile:
		return modeFile, nil
	case modePlayback:
		return modePlayback, nil
	}
	return "", fmt.Errorf("%w: unknown read mode %q", api.ErrInvalidInput, mode)
}
