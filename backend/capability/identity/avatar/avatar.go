// axis: identity.avatar | root: Info

// Package avatar enforces the profile-image invariant: a bounded, decodable image
// that is re-encoded to a PNG no larger than 512px on its longest side. It never
// touches storage: the caller persists the returned bytes.
package avatar

import (
	"fmt"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/avatar/internal"
)

// Hard limits. The byte cap is checked before any decoder runs, the pixel cap
// before the full decode, so a decompression bomb costs nothing.
const (
	MaxProfileAvatarBytes     = internal.MaxBytes
	MaxProfileAvatarPixels    = internal.MaxPixels
	MaxProfileAvatarDimension = internal.MaxDimension
)

// Info is the inspected shape of an accepted image.
type Info struct {
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Bytes  int    `json:"bytes"`
	Format string `json:"format"`
}

// Deps has no ports: decoding and re-encoding are pure standard-library work.
type Deps struct{}

// T is the avatar policy. It is stateless and safe for concurrent use.
type T struct{}

// New builds the policy.
func New(deps Deps) (*T, error) { return &T{}, nil }

// Validate checks size, format and pixel count without decoding the pixels.
func (t *T) Validate(data []byte) (Info, error) {
	info, err := internal.Inspect(data)
	if err != nil {
		return Info{}, fmt.Errorf("%w: %v", api.ErrInvalid, err)
	}
	return Info{Width: info.Width, Height: info.Height, Bytes: info.Bytes, Format: info.Format}, nil
}

// Normalize decodes, box-downscales to at most 512px and re-encodes as PNG.
func (t *T) Normalize(data []byte) ([]byte, error) {
	out, err := internal.Normalize(data)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", api.ErrInvalid, err)
	}
	return out, nil
}
