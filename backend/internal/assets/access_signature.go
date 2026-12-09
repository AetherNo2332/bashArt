package assets

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

func ProviderResourceSignatureInput(id string, variant ResourceVariant) string {
	return strings.Join([]string{"provider", id, string(variant)}, "\n")
}

func SessionResourceSignatureInput(id string, variant ResourceVariant, purpose AccessPurpose, session string) string {
	digest := sha256.Sum256([]byte(session))
	return strings.Join([]string{"session", id, string(variant), string(purpose), hex.EncodeToString(digest[:])}, "\n")
}
