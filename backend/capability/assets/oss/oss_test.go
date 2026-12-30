package oss

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

// fakeSettings holds the in-memory append-only OSS revision rows.
type fakeSettings struct {
	rows      map[string][]api.UserOSSSetting
	insertErr error
}

func (f *fakeSettings) LatestUserOSSSetting(_ context.Context, userID string) (api.UserOSSSetting, error) {
	rows := f.rows[userID]
	if len(rows) == 0 {
		return api.UserOSSSetting{}, api.ErrNotFound
	}
	latest := rows[0]
	for _, row := range rows[1:] {
		if row.Version > latest.Version {
			latest = row
		}
	}
	return latest, nil
}

func (f *fakeSettings) ListUserOSSSettings(_ context.Context, userID string) ([]api.UserOSSSetting, error) {
	return f.rows[userID], nil
}

func (f *fakeSettings) InsertUserOSSSetting(_ context.Context, setting api.UserOSSSetting) (api.UserOSSSetting, error) {
	if f.insertErr != nil {
		return api.UserOSSSetting{}, f.insertErr
	}
	if f.rows == nil {
		f.rows = map[string][]api.UserOSSSetting{}
	}
	setting.Version = int32(len(f.rows[setting.UserID]) + 1)
	f.rows[setting.UserID] = append(f.rows[setting.UserID], setting)
	return setting, nil
}

// fakeLocations holds the in-memory placement snapshots.
type fakeLocations struct {
	platform      api.LocationSnapshot
	platformOK    bool
	userByID      map[string]api.LocationSnapshot
	locationByID  map[string]api.StorageLocation
	upserts       []api.UpsertLocationRequest
	recordedTests  []api.RecordLocationTestRequest
	recordErr     error
}

func (f *fakeLocations) ActivePlatformSnapshot(_ context.Context) (api.LocationSnapshot, bool, error) {
	return f.platform, f.platformOK, nil
}

func (f *fakeLocations) UpsertLocation(_ context.Context, req api.UpsertLocationRequest) (api.StorageLocation, error) {
	f.upserts = append(f.upserts, req)
	return api.StorageLocation{
		ID:       "loc-" + req.Provider,
		Scope:    req.Scope,
		OwnerID:  req.OwnerID,
		Provider: req.Provider,
		Active:   true,
	}, nil
}

func (f *fakeLocations) ResolveSnapshotByID(_ context.Context, locationID string) (api.LocationSnapshot, error) {
	if snap, ok := f.userByID[locationID]; ok {
		return snap, nil
	}
	return api.LocationSnapshot{}, api.ErrNotFound
}

func (f *fakeLocations) ResolveLocationByID(_ context.Context, locationID string) (api.StorageLocation, error) {
	if loc, ok := f.locationByID[locationID]; ok {
		return loc, nil
	}
	return api.StorageLocation{}, api.ErrNotFound
}

func (f *fakeLocations) RecordLocationTest(_ context.Context, req api.RecordLocationTestRequest) error {
	if f.recordErr != nil {
		return f.recordErr
	}
	f.recordedTests = append(f.recordedTests, req)
	return nil
}

type fakeObjects struct {
	verifyOK  bool
	verifyErr error
}

func (o *fakeObjects) Put(context.Context, string, []byte) error         { return nil }
func (o *fakeObjects) Read(context.Context, string) ([]byte, error)      { return nil, nil }
func (o *fakeObjects) Delete(context.Context, string) error              { return nil }
func (o *fakeObjects) Join(context.Context, string, []string) error      { return nil }
func (o *fakeObjects) ReadHead(context.Context, string, int64) ([]byte, error) { return nil, nil }
func (o *fakeObjects) Verify(_ context.Context, _ string, _ []byte) (bool, string, int64, error) {
	if o.verifyErr != nil {
		return false, "", 0, o.verifyErr
	}
	return o.verifyOK, "digest", 16, nil
}

type fakeResolver struct {
	objects *fakeObjects
}

func (r *fakeResolver) Backend(_ context.Context, _ api.LocationSnapshot) (api.LocationBackend, error) {
	return api.LocationBackend{Objects: r.objects}, nil
}

type fakeCodec struct {
	sealed  []string
	plain   []string
	sealErr error
}

func (c *fakeCodec) Seal(_, plaintext string) (string, error) {
	if c.sealErr != nil {
		return "", c.sealErr
	}
	c.plain = append(c.plain, plaintext)
	token := "enc:v1:sealed-" + plaintext
	c.sealed = append(c.sealed, token)
	return token, nil
}

func (c *fakeCodec) Open(_, token string) (string, error) { return token, nil }

func newTestModule(t *testing.T, settings *fakeSettings, locations *fakeLocations, resolver *fakeResolver, codec codec, gate bool) *Module {
	return newTestModuleAllow(t, settings, locations, resolver, codec, func(context.Context) (bool, error) { return gate, nil })
}

// newTestModuleAllow builds the module with an explicit gate lookup seam so read
// projections can exercise an open/closed gate, a lookup failure and a nil seam.
func newTestModuleAllow(t *testing.T, settings *fakeSettings, locations *fakeLocations, resolver *fakeResolver, codec codec, allow func(context.Context) (bool, error)) *Module {
	t.Helper()
	m, err := New(Deps{
		Settings:    settings,
		Locations:   locations,
		Resolver:    resolver,
		Codec:       codec,
		AllowUserS3: allow,
		Now:         testClock,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return m
}

// testClock is the fixed instant injected into every oss test construction.
func testClock() time.Time { return time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC) }

// TestNew_RejectsMissingSeams proves Settings, Locations and the clock fail
// closed: a nil required seam is rejected at construction instead of degrading.
func TestNew_RejectsMissingSeams(t *testing.T) {
	settings := &fakeSettings{}
	locations := &fakeLocations{}

	if _, err := New(Deps{Locations: locations, Now: testClock}); err == nil {
		t.Fatal("nil Settings accepted")
	}
	if _, err := New(Deps{Settings: settings, Now: testClock}); err == nil {
		t.Fatal("nil Locations accepted")
	}
	if _, err := New(Deps{Settings: settings, Locations: locations}); err == nil {
		t.Fatal("nil Now accepted")
	}
	if _, err := New(Deps{Settings: settings, Locations: locations, Now: testClock}); err != nil {
		t.Fatalf("complete deps rejected: %v", err)
	}
}

func completeUserRequest() api.SaveUserOSSRequest {
	return api.SaveUserOSSRequest{
		Provider:  api.UserOSSProviderAliyun,
		Enabled:   true,
		Bucket:    "media",
		Endpoint:  "https://oss.example.com",
		Region:    "cn-east-1",
		AccessKeyID:     "ak-123",
		SecretAccessKey: "sk-456",
	}
}

// TestSave_AppendsRevisionAndPreservesSealedCredentialOnBlank proves append-only
// history: a second save adds a new row without touching the old one, and a
// blank credential pair preserves the previously sealed token.
func TestSave_AppendsRevisionAndPreservesSealedCredentialOnBlank(t *testing.T) {
	ctx := context.Background()
	settings := &fakeSettings{rows: map[string][]api.UserOSSSetting{}}
	locations := &fakeLocations{userByID: map[string]api.LocationSnapshot{}}
	codec := &fakeCodec{}
	m := newTestModule(t, settings, locations, &fakeResolver{objects: &fakeObjects{}}, codec, true)

	first, err := m.Save(ctx, "usr-1", completeUserRequest())
	if err != nil {
		t.Fatalf("first save: %v", err)
	}
	if !first.CredentialConfigured {
		t.Fatal("first config should report a configured credential")
	}

	secondReq := completeUserRequest()
	secondReq.Bucket = "media-v2"
	secondReq.AccessKeyID = ""
	secondReq.SecretAccessKey = ""
	second, err := m.Save(ctx, "usr-1", secondReq)
	if err != nil {
		t.Fatalf("second save: %v", err)
	}

	history, err := settings.ListUserOSSSettings(ctx, "usr-1")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("history rows = %d, want 2", len(history))
	}
	if history[0].Version != 1 || history[1].Version != 2 {
		t.Fatalf("versions = %d, %d", history[0].Version, history[1].Version)
	}
	// The old row keeps its sealed credential and snapshot binding; only the new
	// row records the rotated bucket (held in the location snapshot, not the row).
	if history[0].LocationID == "" || history[0].CredentialsEnc == "" {
		t.Fatalf("old row lost its facts: %+v", history[0])
	}
	if history[1].CredentialsEnc != history[0].CredentialsEnc {
		t.Fatal("blank credential pair did not preserve the previous sealed token")
	}
	if second.Version != 2 || second.Bucket != "media-v2" {
		t.Fatalf("second config = %+v", second)
	}
	if len(codec.sealed) != 1 {
		t.Fatalf("seal calls = %d, want 1 (blank pair preserves)", len(codec.sealed))
	}
}

// TestSave_NoCodecFailsClosed proves a missing codec refuses to seal a new
// credential instead of writing a plaintext secret.
func TestSave_NoCodecFailsClosed(t *testing.T) {
	ctx := context.Background()
	settings := &fakeSettings{rows: map[string][]api.UserOSSSetting{}}
	locations := &fakeLocations{}
	m := newTestModule(t, settings, locations, &fakeResolver{objects: &fakeObjects{}}, nil, true)

	if _, err := m.Save(ctx, "usr-1", completeUserRequest()); !errors.Is(err, api.ErrCredentialsUnavailable) {
		t.Fatalf("save = %v, want ErrCredentialsUnavailable", err)
	}
	if rows, _ := settings.ListUserOSSSettings(ctx, "usr-1"); len(rows) != 0 {
		t.Fatalf("no row should be appended on fail-closed: %+v", rows)
	}
}

// TestRoute_UserOSSCompleteRoutesUser routes a complete, enabled non-S3 setting
// to the user OSS placement.
func TestRoute_UserOSSCompleteRoutesUser(t *testing.T) {
	ctx := context.Background()
	userSnap := api.LocationSnapshot{
		LocationID: "loc-user", Provider: api.UserOSSProviderAliyun, Active: true,
		Bucket: "media", Endpoint: "https://oss.example.com", Credentials: "enc:v1:token",
	}
	settings := &fakeSettings{rows: map[string][]api.UserOSSSetting{
		"usr-1": {{ID: "s1", UserID: "usr-1", Version: 1, Provider: api.UserOSSProviderAliyun, Enabled: true, LocationID: "loc-user", CredentialsEnc: "enc:v1:token"}},
	}}
	locations := &fakeLocations{userByID: map[string]api.LocationSnapshot{"loc-user": userSnap}}
	m := newTestModule(t, settings, locations, &fakeResolver{objects: &fakeObjects{}}, &fakeCodec{}, true)

	decision, err := m.Route(ctx, "usr-1")
	if err != nil {
		t.Fatalf("route: %v", err)
	}
	if decision.Target != api.RouteTargetUserOSS {
		t.Fatalf("target = %q, want %q", decision.Target, api.RouteTargetUserOSS)
	}
	if decision.Snapshot.LocationID != "loc-user" {
		t.Fatalf("snapshot = %+v", decision.Snapshot)
	}
}

// TestRoute_UserS3GateFalseFallsBackPlatform proves a gated-off user S3 setting
// is treated as unavailable and falls through to the platform route (no error).
func TestRoute_UserS3GateFalseFallsBackPlatform(t *testing.T) {
	ctx := context.Background()
	platformSnap := api.LocationSnapshot{
		LocationID: "loc-platform", Provider: api.UserOSSProviderS3, Active: true,
		Bucket: "plat", Endpoint: "https://plat.example.com", Credentials: "enc:v1:ptoken",
	}
	settings := &fakeSettings{rows: map[string][]api.UserOSSSetting{
		"usr-1": {{ID: "s1", UserID: "usr-1", Version: 1, Provider: api.UserOSSProviderS3, Enabled: true, LocationID: "loc-user", CredentialsEnc: "enc:v1:token"}},
	}}
	locations := &fakeLocations{
		platform:   platformSnap,
		platformOK: true,
		userByID:   map[string]api.LocationSnapshot{"loc-user": {LocationID: "loc-user", Provider: api.UserOSSProviderS3, Bucket: "media", Endpoint: "https://oss.example.com", Credentials: "enc:v1:token"}},
	}
	m := newTestModule(t, settings, locations, &fakeResolver{objects: &fakeObjects{}}, &fakeCodec{}, false)

	decision, err := m.Route(ctx, "usr-1")
	if err != nil {
		t.Fatalf("route: %v", err)
	}
	if decision.Target != api.RouteTargetPlatform {
		t.Fatalf("target = %q, want %q", decision.Target, api.RouteTargetPlatform)
	}
}

// TestRoute_EnabledIncompleteFailsClosed proves an enabled-but-incomplete user
// placement fails closed with ErrUserOSSIncomplete and does not fall back to the
// platform.
func TestRoute_EnabledIncompleteFailsClosed(t *testing.T) {
	ctx := context.Background()
	settings := &fakeSettings{rows: map[string][]api.UserOSSSetting{
		"usr-1": {{ID: "s1", UserID: "usr-1", Version: 1, Provider: api.UserOSSProviderAliyun, Enabled: true, LocationID: "loc-user", CredentialsEnc: "enc:v1:token"}},
	}}
	locations := &fakeLocations{
		platform:   api.LocationSnapshot{LocationID: "loc-platform", Provider: "local", Bucket: "local", Credentials: "enc:v1:ptoken"},
		platformOK: true,
		userByID:   map[string]api.LocationSnapshot{"loc-user": {LocationID: "loc-user", Provider: api.UserOSSProviderAliyun, Bucket: "", Endpoint: "", Credentials: "enc:v1:token"}},
	}
	m := newTestModule(t, settings, locations, &fakeResolver{objects: &fakeObjects{}}, &fakeCodec{}, true)

	if _, err := m.Route(ctx, "usr-1"); !errors.Is(err, api.ErrUserOSSIncomplete) {
		t.Fatalf("route = %v, want ErrUserOSSIncomplete", err)
	}
}

// TestRoute_NoPlatformRoutesLocal proves the local fallback route when neither a
// usable user setting nor an active platform location exists.
func TestRoute_NoPlatformRoutesLocal(t *testing.T) {
	ctx := context.Background()
	settings := &fakeSettings{rows: map[string][]api.UserOSSSetting{}}
	locations := &fakeLocations{}
	m := newTestModule(t, settings, locations, &fakeResolver{objects: &fakeObjects{}}, &fakeCodec{}, true)

	decision, err := m.Route(ctx, "usr-1")
	if err != nil {
		t.Fatalf("route: %v", err)
	}
	if decision.Target != api.RouteTargetLocal {
		t.Fatalf("target = %q, want %q", decision.Target, api.RouteTargetLocal)
	}
}

// TestTestConnection_VerifyRoundTrip proves the saved-config probe forwards the
// driver verify verdict.
func TestTestConnection_VerifyRoundTrip(t *testing.T) {
	ctx := context.Background()
	settings := &fakeSettings{rows: map[string][]api.UserOSSSetting{
		"usr-1": {{ID: "s1", UserID: "usr-1", Version: 1, Provider: api.UserOSSProviderAliyun, Enabled: true, LocationID: "loc-user", CredentialsEnc: "enc:v1:token"}},
	}}
	locations := &fakeLocations{userByID: map[string]api.LocationSnapshot{"loc-user": {LocationID: "loc-user", Provider: api.UserOSSProviderAliyun, Bucket: "media", Endpoint: "https://oss.example.com", Credentials: "enc:v1:token"}}}
	m := newTestModule(t, settings, locations, &fakeResolver{objects: &fakeObjects{verifyOK: true}}, &fakeCodec{}, true)

	result, err := m.TestConnection(ctx, "usr-1")
	if err != nil {
		t.Fatalf("test: %v", err)
	}
	if !result.OK || result.Reason != api.StorageProbeOK {
		t.Fatalf("result = %+v", result)
	}
}

// TestCurrent_ProjectsLastTestedFacts proves the masked read model surfaces the
// bound snapshot's last successful-test digest and instant.
func TestCurrent_ProjectsLastTestedFacts(t *testing.T) {
	ctx := context.Background()
	testedAt := time.Date(2026, 12, 26, 8, 30, 0, 0, time.UTC)
	settings := &fakeSettings{rows: map[string][]api.UserOSSSetting{
		"usr-1": {{ID: "s1", UserID: "usr-1", Version: 1, Provider: api.UserOSSProviderAliyun, Enabled: true, LocationID: "loc-user", CredentialsEnc: "enc:v1:token"}},
	}}
	locations := &fakeLocations{
		userByID: map[string]api.LocationSnapshot{"loc-user": {LocationID: "loc-user", Provider: api.UserOSSProviderAliyun, Bucket: "media", Endpoint: "https://oss.example.com", Credentials: "enc:v1:token"}},
		locationByID: map[string]api.StorageLocation{"loc-user": {ID: "loc-user", TestedDigest: "abc123", TestedAt: testedAt}},
	}
	m := newTestModule(t, settings, locations, &fakeResolver{objects: &fakeObjects{}}, &fakeCodec{}, true)

	view, err := m.Current(ctx, "usr-1")
	if err != nil {
		t.Fatalf("current: %v", err)
	}
	if view.Config == nil {
		t.Fatal("config is nil")
	}
	if view.Config.TestedDigest != "abc123" || !view.Config.TestedAt.Equal(testedAt) {
		t.Fatalf("tested facts = %+v", view.Config)
	}
}

// TestCurrent_ProjectsAllowUserS3GateTrue proves the read view carries an open
// platform gate so the user side can offer the S3 placement option.
func TestCurrent_ProjectsAllowUserS3GateTrue(t *testing.T) {
	ctx := context.Background()
	settings := &fakeSettings{rows: map[string][]api.UserOSSSetting{
		"usr-1": {{ID: "s1", UserID: "usr-1", Version: 1, Provider: api.UserOSSProviderAliyun, Enabled: true, LocationID: "loc-user", CredentialsEnc: "enc:v1:token"}},
	}}
	locations := &fakeLocations{userByID: map[string]api.LocationSnapshot{"loc-user": {LocationID: "loc-user", Provider: api.UserOSSProviderAliyun, Bucket: "media", Endpoint: "https://oss.example.com", Credentials: "enc:v1:token"}}}
	m := newTestModuleAllow(t, settings, locations, &fakeResolver{objects: &fakeObjects{}}, &fakeCodec{}, func(context.Context) (bool, error) { return true, nil })

	view, err := m.Current(ctx, "usr-1")
	if err != nil {
		t.Fatalf("current: %v", err)
	}
	if !view.AllowUserS3 {
		t.Fatalf("AllowUserS3 = false, want true: %+v", view)
	}
}

// TestCurrent_ProjectsAllowUserS3GateFalse proves a closed gate projects false on
// the read axis.
func TestCurrent_ProjectsAllowUserS3GateFalse(t *testing.T) {
	ctx := context.Background()
	settings := &fakeSettings{rows: map[string][]api.UserOSSSetting{
		"usr-1": {{ID: "s1", UserID: "usr-1", Version: 1, Provider: api.UserOSSProviderAliyun, Enabled: true, LocationID: "loc-user", CredentialsEnc: "enc:v1:token"}},
	}}
	locations := &fakeLocations{userByID: map[string]api.LocationSnapshot{"loc-user": {LocationID: "loc-user", Provider: api.UserOSSProviderAliyun, Bucket: "media", Endpoint: "https://oss.example.com", Credentials: "enc:v1:token"}}}
	m := newTestModuleAllow(t, settings, locations, &fakeResolver{objects: &fakeObjects{}}, &fakeCodec{}, func(context.Context) (bool, error) { return false, nil })

	view, err := m.Current(ctx, "usr-1")
	if err != nil {
		t.Fatalf("current: %v", err)
	}
	if view.AllowUserS3 {
		t.Fatalf("AllowUserS3 = true, want false: %+v", view)
	}
}

// TestCurrent_GateLookupErrorFailsClosed proves a gate lookup error projects
// closed (false): the read still serves the masked config, but the S3 option is
// never released on an uncertain read.
func TestCurrent_GateLookupErrorFailsClosed(t *testing.T) {
	ctx := context.Background()
	settings := &fakeSettings{rows: map[string][]api.UserOSSSetting{}}
	locations := &fakeLocations{}
	gateErr := errors.New("policy lookup unavailable")
	m := newTestModuleAllow(t, settings, locations, &fakeResolver{objects: &fakeObjects{}}, &fakeCodec{}, func(context.Context) (bool, error) { return false, gateErr })

	view, err := m.Current(ctx, "usr-1")
	if err != nil {
		t.Fatalf("read must degrade to a closed gate instead of failing: %v", err)
	}
	if view.AllowUserS3 {
		t.Fatal("gate lookup error must fail closed (AllowUserS3 = false)")
	}
}

// TestCurrent_NilGateFailsClosed proves an unwired gate seam projects closed.
func TestCurrent_NilGateFailsClosed(t *testing.T) {
	ctx := context.Background()
	settings := &fakeSettings{rows: map[string][]api.UserOSSSetting{}}
	locations := &fakeLocations{}
	m := newTestModuleAllow(t, settings, locations, &fakeResolver{objects: &fakeObjects{}}, &fakeCodec{}, nil)

	view, err := m.Current(ctx, "usr-1")
	if err != nil {
		t.Fatalf("current: %v", err)
	}
	if view.AllowUserS3 {
		t.Fatal("nil gate must fail closed (AllowUserS3 = false)")
	}
}

// TestCurrent_GateProjectedWithoutSetting proves the gate reaches the empty view
// (Config nil) as well, not only a saved config.
func TestCurrent_GateProjectedWithoutSetting(t *testing.T) {
	ctx := context.Background()
	settings := &fakeSettings{rows: map[string][]api.UserOSSSetting{}}
	locations := &fakeLocations{}
	m := newTestModuleAllow(t, settings, locations, &fakeResolver{objects: &fakeObjects{}}, &fakeCodec{}, func(context.Context) (bool, error) { return true, nil })

	view, err := m.Current(ctx, "usr-1")
	if err != nil {
		t.Fatalf("current: %v", err)
	}
	if view.Config != nil {
		t.Fatalf("config = %+v, want nil", view.Config)
	}
	if !view.AllowUserS3 {
		t.Fatal("open gate must project onto the no-setting view")
	}
}

// TestCurrent_MissingLocationRowDegradesToZero proves a location row that has
// disappeared degrades to zero tested facts instead of fabricating a verdict.
func TestCurrent_MissingLocationRowDegradesToZero(t *testing.T) {
	ctx := context.Background()
	settings := &fakeSettings{rows: map[string][]api.UserOSSSetting{
		"usr-1": {{ID: "s1", UserID: "usr-1", Version: 1, Provider: api.UserOSSProviderAliyun, Enabled: true, LocationID: "loc-user", CredentialsEnc: "enc:v1:token"}},
	}}
	locations := &fakeLocations{userByID: map[string]api.LocationSnapshot{}}
	m := newTestModule(t, settings, locations, &fakeResolver{objects: &fakeObjects{}}, &fakeCodec{}, true)

	view, err := m.Current(ctx, "usr-1")
	if err != nil {
		t.Fatalf("current: %v", err)
	}
	if view.Config == nil {
		t.Fatal("config is nil")
	}
	if view.Config.TestedDigest != "" || !view.Config.TestedAt.IsZero() {
		t.Fatalf("missing row must degrade to zero facts: %+v", view.Config)
	}
}

// TestTestConnection_RecordsVerdictOnOK proves a successful round-trip stamps
// the location row with the probe digest and instant through the record port.
func TestTestConnection_RecordsVerdictOnOK(t *testing.T) {
	ctx := context.Background()
	settings := &fakeSettings{rows: map[string][]api.UserOSSSetting{
		"usr-1": {{ID: "s1", UserID: "usr-1", Version: 1, Provider: api.UserOSSProviderAliyun, Enabled: true, LocationID: "loc-user", CredentialsEnc: "enc:v1:token"}},
	}}
	locations := &fakeLocations{userByID: map[string]api.LocationSnapshot{"loc-user": {LocationID: "loc-user", Provider: api.UserOSSProviderAliyun, Bucket: "media", Endpoint: "https://oss.example.com", Credentials: "enc:v1:token"}}}
	m := newTestModule(t, settings, locations, &fakeResolver{objects: &fakeObjects{verifyOK: true}}, &fakeCodec{}, true)

	result, err := m.TestConnection(ctx, "usr-1")
	if err != nil {
		t.Fatalf("test: %v", err)
	}
	if !result.OK || result.Reason != api.StorageProbeOK || result.Digest != "digest" {
		t.Fatalf("result = %+v", result)
	}
	if len(locations.recordedTests) != 1 {
		t.Fatalf("record calls = %d, want 1", len(locations.recordedTests))
	}
	rec := locations.recordedTests[0]
	if rec.LocationID != "loc-user" || rec.TestedDigest != "digest" || rec.TestedAt.IsZero() {
		t.Fatalf("record request = %+v", rec)
	}
}

// TestTestConnection_MismatchDoesNotRecord proves a read-back mismatch leaves
// any previously stored digest/instant on the row untouched.
func TestTestConnection_MismatchDoesNotRecord(t *testing.T) {
	ctx := context.Background()
	settings := &fakeSettings{rows: map[string][]api.UserOSSSetting{
		"usr-1": {{ID: "s1", UserID: "usr-1", Version: 1, Provider: api.UserOSSProviderAliyun, Enabled: true, LocationID: "loc-user", CredentialsEnc: "enc:v1:token"}},
	}}
	locations := &fakeLocations{userByID: map[string]api.LocationSnapshot{"loc-user": {LocationID: "loc-user", Provider: api.UserOSSProviderAliyun, Bucket: "media", Endpoint: "https://oss.example.com", Credentials: "enc:v1:token"}}}
	m := newTestModule(t, settings, locations, &fakeResolver{objects: &fakeObjects{verifyOK: false}}, &fakeCodec{}, true)

	result, err := m.TestConnection(ctx, "usr-1")
	if err != nil {
		t.Fatalf("test: %v", err)
	}
	if result.OK || result.Reason != api.StorageProbeReadBackMismatch {
		t.Fatalf("result = %+v", result)
	}
	if len(locations.recordedTests) != 0 {
		t.Fatalf("mismatch must not record a verdict: %+v", locations.recordedTests)
	}
}

// TestTestConnection_VerifyErrorDoesNotRecord proves a backing-store probe
// failure surfaces as an error and never writes a test verdict.
func TestTestConnection_VerifyErrorDoesNotRecord(t *testing.T) {
	ctx := context.Background()
	probeErr := api.ErrStorageConnectionFailed
	settings := &fakeSettings{rows: map[string][]api.UserOSSSetting{
		"usr-1": {{ID: "s1", UserID: "usr-1", Version: 1, Provider: api.UserOSSProviderAliyun, Enabled: true, LocationID: "loc-user", CredentialsEnc: "enc:v1:token"}},
	}}
	locations := &fakeLocations{userByID: map[string]api.LocationSnapshot{"loc-user": {LocationID: "loc-user", Provider: api.UserOSSProviderAliyun, Bucket: "media", Endpoint: "https://oss.example.com", Credentials: "enc:v1:token"}}}
	m := newTestModule(t, settings, locations, &fakeResolver{objects: &fakeObjects{verifyErr: probeErr}}, &fakeCodec{}, true)

	if _, err := m.TestConnection(ctx, "usr-1"); !errors.Is(err, probeErr) {
		t.Fatalf("test = %v, want %v", err, probeErr)
	}
	if len(locations.recordedTests) != 0 {
		t.Fatalf("probe failure must not record a verdict: %+v", locations.recordedTests)
	}
}
