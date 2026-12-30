package identity

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"testing"

	"bashart/backend/capability/identity/api"
	auditmodel "bashart/backend/foundation/audit"
)

// sampleAvatarPNG encodes a small valid PNG for the upload path; the avatar
// facade normalizes it to its bounded dimension.
func sampleAvatarPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 10, G: 200, B: 90, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode sample png: %v", err)
	}
	return buf.Bytes()
}

func registerSeedAccount(t *testing.T, module *Module) api.Session {
	t.Helper()
	account, err := module.Register(context.Background(), "alice", "alice@example.com", "alice-password-1", "Alice")
	if err != nil {
		t.Fatalf("register seed account: %v", err)
	}
	return account
}

func lastAvatarPresetAudit(backend *memoryBackend) *auditmodel.Entry {
	for i := len(backend.auditEntries) - 1; i >= 0; i-- {
		if backend.auditEntries[i].Action == api.ActionAvatarPreset {
			return &backend.auditEntries[i]
		}
	}
	return nil
}

// TestAvatarPreset_EveryKnownPresetAccepted pins that each closed-set id switches
// the projection to preset mode, bumps the version and writes an audit event
// carrying the selected preset in the method metadata.
func TestAvatarPreset_EveryKnownPresetAccepted(t *testing.T) {
	ctx := context.Background()
	known := []api.AvatarPreset{
		api.AvatarPresetPerson, api.AvatarPresetDirector, api.AvatarPresetCamera, api.AvatarPresetCat,
		api.AvatarPresetRabbit, api.AvatarPresetRobot, api.AvatarPresetRocket, api.AvatarPresetSparkles,
	}
	for _, preset := range known {
		module, backend := newModuleForTest(t)
		seed := registerSeedAccount(t, module)
		before := backend.users[seed.UserID]

		projection, err := module.SelectAvatarPreset(ctx, seed.UserID, string(preset))
		if err != nil {
			t.Fatalf("select preset %q: %v", preset, err)
		}
		if projection.AvatarMode != api.AvatarModePreset {
			t.Fatalf("mode = %q, want %q", projection.AvatarMode, api.AvatarModePreset)
		}
		if projection.AvatarPreset != string(preset) {
			t.Fatalf("preset = %q, want %q", projection.AvatarPreset, preset)
		}
		if projection.AvatarVersion != before.AvatarVersion+1 {
			t.Fatalf("version = %d, want %d", projection.AvatarVersion, before.AvatarVersion+1)
		}

		row := backend.users[seed.UserID]
		if row.AvatarMode != api.AvatarModePreset || row.AvatarPreset != string(preset) ||
			row.AvatarVersion != before.AvatarVersion+1 {
			t.Fatalf("row = mode %q preset %q version %d", row.AvatarMode, row.AvatarPreset, row.AvatarVersion)
		}

		entry := lastAvatarPresetAudit(backend)
		if entry == nil {
			t.Fatalf("no audit entry for preset %q", preset)
		}
		if entry.TargetID != seed.UserID || entry.ActorUserID != seed.UserID {
			t.Fatalf("audit target/actor = %q/%q", entry.TargetID, entry.ActorUserID)
		}
		if entry.Metadata[auditmodel.MetadataMethod] != string(preset) {
			t.Fatalf("audit method = %q, want %q", entry.Metadata[auditmodel.MetadataMethod], preset)
		}
		if entry.Metadata[auditmodel.MetadataResult] != auditmodel.ResultSuccess {
			t.Fatalf("audit result = %q", entry.Metadata[auditmodel.MetadataResult])
		}
	}
}

// TestAvatarPreset_UnknownRejected pins that an outside the closed set is
// ErrInvalid, leaves the row untouched and writes no audit event.
func TestAvatarPreset_UnknownRejected(t *testing.T) {
	ctx := context.Background()
	module, backend := newModuleForTest(t)
	seed := registerSeedAccount(t, module)
	before := backend.users[seed.UserID]

	for _, bad := range []string{"", "  ", "rocket2", "ROCKET", "person2", "default"} {
		if _, err := module.SelectAvatarPreset(ctx, seed.UserID, bad); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("preset %q = %v, want ErrInvalid", bad, err)
		}
	}
	row := backend.users[seed.UserID]
	if row != before {
		t.Fatalf("refused preset changed the row: %+v", row)
	}
	if lastAvatarPresetAudit(backend) != nil {
		t.Fatal("a refused preset selection recorded an audit event")
	}
}

// TestAvatarReset_RestoresDefaultPerson pins that ResetAvatar is the default
// preset selection: person, preset mode, version bumped, and its own audit
// event.
func TestAvatarReset_RestoresDefaultPerson(t *testing.T) {
	ctx := context.Background()
	module, backend := newModuleForTest(t)
	seed := registerSeedAccount(t, module)

	if _, err := module.SelectAvatarPreset(ctx, seed.UserID, string(api.AvatarPresetRocket)); err != nil {
		t.Fatalf("select rocket: %v", err)
	}
	before := backend.users[seed.UserID]

	projection, err := module.ResetAvatar(ctx, seed.UserID)
	if err != nil {
		t.Fatalf("reset avatar: %v", err)
	}
	if projection.AvatarMode != api.AvatarModePreset ||
		projection.AvatarPreset != string(api.DefaultAvatarPreset) {
		t.Fatalf("reset projection = %+v", projection)
	}
	if projection.AvatarVersion != before.AvatarVersion+1 {
		t.Fatalf("reset version = %d, want %d", projection.AvatarVersion, before.AvatarVersion+1)
	}
	row := backend.users[seed.UserID]
	if row.AvatarPreset != "person" || row.AvatarVersion != before.AvatarVersion+1 {
		t.Fatalf("reset row = preset %q version %d", row.AvatarPreset, row.AvatarVersion)
	}
	if entry := lastAvatarPresetAudit(backend); entry == nil ||
		entry.Metadata[auditmodel.MetadataMethod] != string(api.DefaultAvatarPreset) {
		t.Fatalf("reset audit entry = %+v", entry)
	}
}

// TestAvatar_UploadAndPresetRoundTrip pins the mutual switch: an upload keeps
// mode upload and clears the preset; a preset selection clears the uploaded
// projection; a second upload returns to upload and clears the preset again.
func TestAvatar_UploadAndPresetRoundTrip(t *testing.T) {
	ctx := context.Background()
	module, backend := newModuleForTest(t)
	seed := registerSeedAccount(t, module)

	upload, err := module.UpdateAvatar(ctx, seed.UserID, sampleAvatarPNG(t))
	if err != nil {
		t.Fatalf("upload avatar: %v", err)
	}
	if upload.AvatarMode != api.AvatarModeUpload || upload.AvatarPreset != "" {
		t.Fatalf("upload projection = mode %q preset %q", upload.AvatarMode, upload.AvatarPreset)
	}
	if len(upload.Avatar) == 0 {
		t.Fatal("upload projection carried no normalized bytes")
	}
	row := backend.users[seed.UserID]
	if row.AvatarMode != api.AvatarModeUpload || row.AvatarPreset != "" || row.AvatarVersion != 1 {
		t.Fatalf("upload row = %+v", row)
	}

	preset, err := module.SelectAvatarPreset(ctx, seed.UserID, string(api.AvatarPresetCat))
	if err != nil {
		t.Fatalf("switch to preset: %v", err)
	}
	if preset.AvatarMode != api.AvatarModePreset || preset.AvatarPreset != "cat" {
		t.Fatalf("preset projection = %+v", preset)
	}
	row = backend.users[seed.UserID]
	if row.AvatarMode != api.AvatarModePreset || row.AvatarPreset != "cat" || row.AvatarVersion != 2 {
		t.Fatalf("preset row = %+v", row)
	}

	again, err := module.UpdateAvatar(ctx, seed.UserID, sampleAvatarPNG(t))
	if err != nil {
		t.Fatalf("second upload: %v", err)
	}
	if again.AvatarMode != api.AvatarModeUpload || again.AvatarPreset != "" || again.AvatarVersion != 3 {
		t.Fatalf("second upload projection = %+v", again)
	}
}

// TestAvatarPreset_MissingAccountIsUnauthenticated pins that a missing account
// keeps the uniform unauthenticated answer, not a not-found or invalid reply.
func TestAvatarPreset_MissingAccountIsUnauthenticated(t *testing.T) {
	ctx := context.Background()
	module, _ := newModuleForTest(t)
	if _, err := module.SelectAvatarPreset(ctx, "ghost-user", "cat"); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("select preset missing account = %v, want ErrUnauthenticated", err)
	}
	if _, err := module.ResetAvatar(ctx, "ghost-user"); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("reset missing account = %v, want ErrUnauthenticated", err)
	}
}
