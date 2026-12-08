package assets

import (
	"encoding/json"
	"errors"
)

type MediaOrigin string

const (
	MediaOriginDirect  MediaOrigin = "direct"
	MediaOriginStore   MediaOrigin = "store"
	MediaOriginCleaned MediaOrigin = "cleaned"
)

// MediaDescriptor is the browser wire representation. Sealed is populated
// for URL delivery only. The persisted descriptor carries media metadata.
type MediaDescriptor struct {
	Origin     MediaOrigin          `json:"origin"`
	ResourceID string               `json:"resourceId,omitempty"`
	MimeType   string               `json:"mimeType,omitempty"`
	SizeBytes  *int64               `json:"sizeBytes,omitempty"`
	SHA256     string               `json:"sha256,omitempty"`
	Sealed     *SealedMediaDelivery `json:"sealed,omitempty"`
}

func (d MediaDescriptor) MarshalJSON() ([]byte, error) {
	switch d.Origin {
	case MediaOriginDirect, MediaOriginStore:
	case MediaOriginCleaned:
		if d.Sealed != nil {
			return nil, errors.New("cleaned media cannot carry delivery")
		}
	default:
		return nil, errors.New("invalid media origin")
	}
	type descriptor MediaDescriptor
	return json.Marshal(descriptor(d))
}
