// axis: assets.oss | root: Module

// Package oss holds the user-brought OSS settings rules: the append-only revision
// rows, the sealed user-scope placement snapshot, the allow_user_s3 gate and the
// user OSS → platform → local write routing decision. The seal/open codec and
// the backend resolver are injected seams; this subpackage never writes a
// plaintext secret or builds a driver itself.
package oss

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/oss/internal"
)

// settingsStore reads and appends the user OSS revision rows. It is the narrow
// slice of the aggregate store this axis consumes.
type settingsStore interface {
	LatestUserOSSSetting(ctx context.Context, userID string) (api.UserOSSSetting, error)
	ListUserOSSSettings(ctx context.Context, userID string) ([]api.UserOSSSetting, error)
	InsertUserOSSSetting(ctx context.Context, setting api.UserOSSSetting) (api.UserOSSSetting, error)
}

// locationStore reads and persists the user-scope placement snapshots.
type locationStore interface {
	ActivePlatformSnapshot(ctx context.Context) (api.LocationSnapshot, bool, error)
	UpsertLocation(ctx context.Context, req api.UpsertLocationRequest) (api.StorageLocation, error)
	ResolveSnapshotByID(ctx context.Context, locationID string) (api.LocationSnapshot, error)
	ResolveLocationByID(ctx context.Context, locationID string) (api.StorageLocation, error)
	RecordLocationTest(ctx context.Context, req api.RecordLocationTestRequest) error
}

// backendResolver maps a resolved snapshot to its live object driver for the
// connectivity self-check.
type backendResolver interface {
	Backend(ctx context.Context, snapshot api.LocationSnapshot) (api.LocationBackend, error)
}

// codec seals and opens the user OSS credentials at rest. A nil codec fails
// closed when a new credential has to be sealed.
type codec interface {
	Seal(association, plaintext string) (string, error)
	Open(association, token string) (string, error)
}

// Deps is the oss subpackage's complete dependency statement.
type Deps struct {
	Settings   settingsStore
	Locations  locationStore
	Resolver   backendResolver
	Codec      codec
	AllowUserS3 func(ctx context.Context) (bool, error)
	Now        func() time.Time
	NewID      func() (string, error)
}

// Module is the facade over the user OSS axis.
type Module struct {
	deps Deps
}

// New validates the required seams and returns the module. Settings, Locations
// and Now are required and fail closed; the resolver, codec and gate may be
// absent and degrade per the axis fail-closed rules.
func New(deps Deps) (*Module, error) {
	if deps.Settings == nil {
		return nil, errors.New("assets/oss: Deps.Settings is required")
	}
	if deps.Locations == nil {
		return nil, errors.New("assets/oss: Deps.Locations is required")
	}
	if deps.Now == nil {
		return nil, errors.New("assets/oss: Deps.Now is required")
	}
	return &Module{deps: deps}, nil
}

// Current returns the active (newest) revision as a masked read model plus the
// non-secret revision history. A user who never saved a setting gets an empty
// view with a nil Config.
func (m *Module) Current(ctx context.Context, userID string) (api.UserOSSSettingsView, error) {
	view := api.UserOSSSettingsView{AllowUserS3: m.allowUserS3(ctx)}
	history, err := m.deps.Settings.ListUserOSSSettings(ctx, userID)
	if err != nil {
		return api.UserOSSSettingsView{}, err
	}
	view.History = make([]api.UserOSSVersionMeta, 0, len(history))
	for _, row := range history {
		view.History = append(view.History, internal.ToMeta(row))
	}
	if len(history) == 0 {
		return view, nil
	}
	latest := history[0]
	snap, snapErr := m.deps.Locations.ResolveSnapshotByID(ctx, latest.LocationID)
	if snapErr != nil && !errors.Is(snapErr, api.ErrNotFound) {
		return api.UserOSSSettingsView{}, snapErr
	}
	var loc api.StorageLocation
	if latest.LocationID != "" {
		resolved, locErr := m.deps.Locations.ResolveLocationByID(ctx, latest.LocationID)
		if locErr != nil && !errors.Is(locErr, api.ErrNotFound) {
			return api.UserOSSSettingsView{}, locErr
		}
		loc = resolved
	}
	cfg := internal.ToConfig(latest, snap, loc)
	view.Config = &cfg
	return view, nil
}

// allowUserS3 reports whether the platform permits a user-owned S3 placement on
// the read axis. A nil lookup, a lookup error and a closed gate all project
// closed (false): the read projection never releases the S3 option on an
// uncertain read. The write route keeps its own error-surfacing semantics.
func (m *Module) allowUserS3(ctx context.Context) bool {
	if m.deps.AllowUserS3 == nil {
		return false
	}
	allowed, err := m.deps.AllowUserS3(ctx)
	if err != nil {
		return false
	}
	return allowed
}

// Save appends one revision. A blank credential pair preserves the sealed
// credential carried by the previous revision; a new pair replaces it. An
// enabled placement that misses a required fact fails closed with
// ErrUserOSSIncomplete instead of falling back to the platform placement.
func (m *Module) Save(ctx context.Context, userID string, req api.SaveUserOSSRequest) (api.UserOSSConfig, error) {
	if !internal.ValidProvider(req.Provider) {
		return api.UserOSSConfig{}, fmt.Errorf("%w: provider %q is not a valid user OSS provider", api.ErrInvalidInput, req.Provider)
	}

	var previous api.UserOSSSetting
	if prev, err := m.deps.Settings.LatestUserOSSSetting(ctx, userID); err == nil {
		previous = prev
	} else if !errors.Is(err, api.ErrNotFound) {
		return api.UserOSSConfig{}, err
	}

	sealedCred := previous.CredentialsEnc
	switch {
	case req.AccessKeyID != "" || req.SecretAccessKey != "":
		if req.AccessKeyID == "" || req.SecretAccessKey == "" {
			return api.UserOSSConfig{}, fmt.Errorf("%w: access key id and secret must be provided together", api.ErrInvalidInput)
		}
		if m.deps.Codec == nil {
			return api.UserOSSConfig{}, api.ErrCredentialsUnavailable
		}
		plain := req.AccessKeyID + "\n" + req.SecretAccessKey + "\n" + req.SessionToken
		sealed, err := m.deps.Codec.Seal(internal.Association(userID), plain)
		if err != nil {
			return api.UserOSSConfig{}, fmt.Errorf("%w: %v", api.ErrCredentialsUnavailable, err)
		}
		sealedCred = sealed
	case previous.CredentialsEnc == "":
		// No previous credential and no new pair: an enabled placement cannot be
		// complete, caught by the completeness check below.
	}

	if req.Enabled && !internal.Complete(req.Provider, req.Bucket, req.Endpoint, sealedCred) {
		return api.UserOSSConfig{}, api.ErrUserOSSIncomplete
	}

	digest := internal.PlacementDigest(req)
	valueDoc, err := json.Marshal(map[string]any{
		"region":      req.Region,
		"pathPrefix":  req.PathPrefix,
		"cdnBaseURL":  req.CDNBaseURL,
		"s3Preset":    req.S3Preset,
		"pathStyle":   req.PathStyle,
		"credentials": sealedCred,
	})
	if err != nil {
		return api.UserOSSConfig{}, err
	}
	loc, err := m.deps.Locations.UpsertLocation(ctx, api.UpsertLocationRequest{
		Scope:          api.LocationScopeUser,
		OwnerID:        userID,
		Provider:       req.Provider,
		LocationDigest: digest,
		ValueJSON:      json.RawMessage(valueDoc),
		Bucket:         req.Bucket,
		Endpoint:       req.Endpoint,
		PublicBaseURL:  req.PublicBaseURL,
	})
	if err != nil {
		return api.UserOSSConfig{}, err
	}

	setting := api.UserOSSSetting{
		UserID:         userID,
		Provider:       req.Provider,
		Enabled:        req.Enabled,
		LocationID:     loc.ID,
		CredentialsEnc: sealedCred,
	}
	persisted, err := m.deps.Settings.InsertUserOSSSetting(ctx, setting)
	if err != nil {
		return api.UserOSSConfig{}, err
	}
	setting = persisted
	snap := api.LocationSnapshot{
		LocationID:    loc.ID,
		Provider:      req.Provider,
		Active:        true,
		Bucket:        req.Bucket,
		Endpoint:      req.Endpoint,
		PublicBaseURL: req.PublicBaseURL,
	}
	return internal.ToConfig(setting, snap, api.StorageLocation{}), nil
}

// TestConnection exercises the saved configuration over a write → read-back →
// delete probe cycle. A backing-store failure surfaces as a classified error,
// not a false OK.
func (m *Module) TestConnection(ctx context.Context, userID string) (api.UserOSSTestResult, error) {
	setting, err := m.deps.Settings.LatestUserOSSSetting(ctx, userID)
	if err != nil {
		return api.UserOSSTestResult{}, err
	}
	snap, err := m.deps.Locations.ResolveSnapshotByID(ctx, setting.LocationID)
	if err != nil {
		return api.UserOSSTestResult{}, err
	}
	if m.deps.Resolver == nil {
		return api.UserOSSTestResult{}, api.ErrCredentialsUnavailable
	}
	backend, err := m.deps.Resolver.Backend(ctx, snap)
	if err != nil {
		return api.UserOSSTestResult{}, err
	}
	if backend.Objects == nil {
		return api.UserOSSTestResult{}, api.ErrLocationUnavailable
	}
	const probeSample = "bashart-oss-probe"
	probeKey := "probe/user-oss/" + setting.ID
	ok, digest, _, err := backend.Objects.Verify(ctx, probeKey, []byte(probeSample))
	if err != nil {
		return api.UserOSSTestResult{}, err
	}
	result := api.UserOSSTestResult{TestedAt: m.deps.Now(), Digest: digest}
	if !ok {
		result.OK = false
		result.Reason = api.StorageProbeReadBackMismatch
		return result, nil
	}
	result.OK = true
	result.Reason = api.StorageProbeOK
	// Record the verdict only on a successful round-trip; a failed or skipped
	// probe leaves any previously stored digest/instant on the row untouched.
	if err := m.deps.Locations.RecordLocationTest(ctx, api.RecordLocationTestRequest{
		LocationID:   setting.LocationID,
		TestedDigest: digest,
		TestedAt:     result.TestedAt,
	}); err != nil {
		return api.UserOSSTestResult{}, err
	}
	return result, nil
}

// Route decides where a new resource's bytes are written: user OSS → platform →
// local. A gated-off user S3 setting falls through to the platform route; an
// enabled-but-incomplete user placement fails closed without fallback.
func (m *Module) Route(ctx context.Context, userID string) (api.RouteDecision, error) {
	setting, settingErr := m.deps.Settings.LatestUserOSSSetting(ctx, userID)
	hasSetting := !errors.Is(settingErr, api.ErrNotFound)
	if settingErr != nil && hasSetting {
		return api.RouteDecision{}, settingErr
	}

	var userSnap api.LocationSnapshot
	userOK := false
	if hasSetting && setting.LocationID != "" {
		if snap, err := m.deps.Locations.ResolveSnapshotByID(ctx, setting.LocationID); err == nil {
			userSnap, userOK = snap, true
		} else if !errors.Is(err, api.ErrNotFound) {
			return api.RouteDecision{}, err
		}
	}

	platform, hasPlatform, err := m.deps.Locations.ActivePlatformSnapshot(ctx)
	if err != nil {
		return api.RouteDecision{}, err
	}

	allowUserS3 := false
	if m.deps.AllowUserS3 != nil {
		allowed, err := m.deps.AllowUserS3(ctx)
		if err != nil {
			return api.RouteDecision{}, err
		}
		allowUserS3 = allowed
	}

	return internal.Decide(internal.RouteInput{
		Setting:      setting,
		HasSetting:   hasSetting,
		UserSnapshot: userSnap,
		UserOK:       userOK,
		Platform:     platform,
		HasPlatform:  hasPlatform,
		AllowUserS3:  allowUserS3,
	})
}
