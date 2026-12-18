// Package access owns one invariant: a read URL is signed once per window and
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
	"time"

	"bashart/backend/capability/assets/access/internal"
	"bashart/backend/capability/assets/api"
)

// resources is the narrow resource read port (satisfied by api.Store).
type resources interface {
	Resource(ctx context.Context, userID, resourceID string) (api.Resource, error)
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
	StorageSetting func(ctx context.Context, id string) (bucket, endpoint, cdn string, ok bool, err error)
	System         func(ctx context.Context) (bucket, endpoint, cdn string, ok bool, err error)
	Now            func() time.Time
	SealKey        []byte
	TTL            time.Duration
	Divisor        int
}

// T is the access facade. Its fields are frozen at construction.
type T struct {
	resources      resources
	storageSetting func(ctx context.Context, id string) (bucket, endpoint, cdn string, ok bool, err error)
	system         func(ctx context.Context) (bucket, endpoint, cdn string, ok bool, err error)
	now            func() time.Time
	sealKey        []byte
	ttl            time.Duration
	divisor        int
}

// New validates the ports and the sealing key.
func New(deps Deps) (*T, error) {
	if deps.Resources == nil {
		return nil, fmt.Errorf("%w: access needs Resources", api.ErrInvalidInput)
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
	ttl := deps.TTL
	if ttl <= 0 {
		ttl = time.Hour
	}
	divisor := deps.Divisor
	if divisor <= 0 {
		divisor = 4
	}
	return &T{
		resources:      deps.Resources,
		storageSetting: deps.StorageSetting,
		system:         deps.System,
		now:            deps.Now,
		sealKey:        append([]byte{}, deps.SealKey...),
		ttl:            ttl,
		divisor:        divisor,
	}, nil
}

// Sign issues the read URL of one resource and mode. Every call inside the same
// signing window returns a byte-identical URL, so a CDN or client cache never
// sees two URLs for one object.
func (t *T) Sign(ctx context.Context, userID, resourceID, mode string) (api.ResolvedURL, error) {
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
	setting, err := t.resolve(ctx)
	if err != nil {
		return api.ResolvedURL{}, err
	}
	_, expiresAt := internal.Window(t.now(), t.ttl, t.divisor)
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
	return api.ResolvedURL{URL: url, ExpiresAt: expiresAt}, nil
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
