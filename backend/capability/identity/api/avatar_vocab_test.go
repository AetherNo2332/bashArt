// axis: identity.api.avatar | root: AvatarPreset

package api

import "testing"

// TestAvatarPreset_ClosedVocabulary pins the eight preset ids, the two render
// modes and the default preset. The closed set is the single source: the
// generated TypeScript contract derives from the same constants, so a drift
// here or a second hard-coded list on the wire side fails the contract build.
func TestAvatarPreset_ClosedVocabulary(t *testing.T) {
	known := []AvatarPreset{
		AvatarPresetPerson, AvatarPresetDirector, AvatarPresetCamera, AvatarPresetCat,
		AvatarPresetRabbit, AvatarPresetRobot, AvatarPresetRocket, AvatarPresetSparkles,
	}
	if len(known) != 8 {
		t.Fatalf("preset count = %d, want 8", len(known))
	}
	for _, preset := range known {
		if !preset.IsKnown() {
			t.Fatalf("%q is declared but not known", preset)
		}
	}
	for _, bad := range []string{"", "  ", "rocket2", "ROCKET", "person2", "default", "upload"} {
		if AvatarPreset(bad).IsKnown() {
			t.Fatalf("unknown preset %q was accepted", bad)
		}
	}
	if DefaultAvatarPreset != AvatarPresetPerson {
		t.Fatalf("default preset = %q, want %q", DefaultAvatarPreset, AvatarPresetPerson)
	}
	if AvatarModePreset != "preset" || AvatarModeUpload != "upload" {
		t.Fatalf("avatar modes = %q/%q", AvatarModePreset, AvatarModeUpload)
	}
}

// TestRegistrationPolicy_KeyVocabulary pins the byte-exact KV row keys the
// registration policy projection reads. The strings must stay byte-identical to
// the policysettings catalogue until the cleanup slot migrates the rows; this
// test pins the identity owner's spelling.
func TestRegistrationPolicy_KeyVocabulary(t *testing.T) {
	want := map[string]string{
		KeyRequireEmailOnRegister:  "require_email_on_register",
		KeyVerificationCodeEnabled: "verification_code_enabled",
		KeyLoginMode:               "login_mode",
		KeyAgreementTitle:          "agreement_title",
		KeyAgreementContent:        "agreement_content",
		KeyLinuxDOEnabled:          "linuxdo_enabled",
	}
	for key, literal := range want {
		if key != literal {
			t.Fatalf("key constant %q literal = %q", key, literal)
		}
	}
}
