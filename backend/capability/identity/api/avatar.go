// axis: identity.api.avatar | root: AvatarPreset

package api

// AvatarMode identifies how the account avatar is rendered on the Profile
// projection. "preset" renders one of the closed AvatarPreset set; "upload"
// renders the user's own uploaded image stored under the versioned avatar
// object key.
const (
	// AvatarModePreset renders a built-in preset avatar.
	AvatarModePreset = "preset"
	// AvatarModeUpload renders an uploaded image.
	AvatarModeUpload = "upload"
)

// AvatarPreset identifies one built-in avatar preset. The set is closed: a
// caller-supplied id outside the declared constants is refused.
//
// tsdeclgen:enum
type AvatarPreset string

// The closed preset set. The first entry is the default restored by a
// ResetAvatar call.
const (
	AvatarPresetPerson   AvatarPreset = "person"
	AvatarPresetDirector AvatarPreset = "director"
	AvatarPresetCamera   AvatarPreset = "camera"
	AvatarPresetCat      AvatarPreset = "cat"
	AvatarPresetRabbit   AvatarPreset = "rabbit"
	AvatarPresetRobot    AvatarPreset = "robot"
	AvatarPresetRocket   AvatarPreset = "rocket"
	AvatarPresetSparkles AvatarPreset = "sparkles"
)

// DefaultAvatarPreset is the preset restored when an account resets its avatar
// to the default.
const DefaultAvatarPreset = AvatarPresetPerson

// IsKnown reports whether p names one of the declared presets.
func (p AvatarPreset) IsKnown() bool {
	switch p {
	case AvatarPresetPerson, AvatarPresetDirector, AvatarPresetCamera, AvatarPresetCat,
		AvatarPresetRabbit, AvatarPresetRobot, AvatarPresetRocket, AvatarPresetSparkles:
		return true
	}
	return false
}
