package assembly

import (
	assetsapi "bashart/backend/capability/assets/api"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	"bashart/backend/foundation/credential"
)

// Credential association conventions. The association authenticates the sealed
// ciphertext to its field/domain: a token sealed for one association cannot be
// opened under another, so a credential copy cannot be moved between a
// platform row and a placement snapshot, or between two snapshots.
const (
	// associationLocationPrefix binds a per-location sealed credential copy to
	// its storage_locations row. The full association is "storage-location:"
	// + locationID; the locationID is the row minted by UpsertLocation.
	associationLocationPrefix = "storage-location:"
)

// storageCodec adapts foundation/credential onto the narrow CredentialCodec
// ports of policysettings and assets. The AES-256 key is injected once by the
// process shell; the codec carries no KMS, no rotation and no second cipher.
// A nil codec (missing key in wiring tests) fails closed on the capability
// side: a secret write or open returns an error instead of persisting
// plaintext.
type storageCodec struct {
	key []byte
}

var (
	_ policysettingsapi.CredentialCodec = (*storageCodec)(nil)
	_ assetsapi.CredentialCodec         = (*storageCodec)(nil)
)

// newStorageCodec builds the codec over the injected 32-byte key. A key of the
// wrong length yields nil: the consumer then fails closed rather than sealing
// under a degraded key.
func newStorageCodec(key []byte) *storageCodec {
	if len(key) != credential.KeySize {
		return nil
	}
	return &storageCodec{key: key}
}

func (c *storageCodec) Seal(association, plaintext string) (string, error) {
	return credential.Seal(c.key, association, plaintext)
}

func (c *storageCodec) Open(association, sealed string) (string, error) {
	return credential.Open(c.key, association, sealed)
}

// associationLocation builds the per-location credential association for one
// storage_locations row.
func associationLocation(locationID string) string {
	return associationLocationPrefix + locationID
}
