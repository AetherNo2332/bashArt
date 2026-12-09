package assets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"time"
)

// SealSettingValue preserves the server-only enc:v1 settings wire format.
func SealSettingValue(key []byte, prefix, value string) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	rand.Read(nonce)
	return prefix + base64.RawStdEncoding.EncodeToString(gcm.Seal(nonce, nonce, []byte(value), nil)), nil
}

// TaskMediaDeliveryKey derives a browser key scoped to one owner and one
// output. The settings key used for the derivation stays on the server.
func TaskMediaDeliveryKey(master []byte, ownerID, taskID, outputID string) ([]byte, error) {
	if len(master) != 32 || ownerID == "" || taskID == "" || outputID == "" {
		return nil, errors.New("media delivery requires a task owner and output identity")
	}
	mac := hmac.New(sha256.New, master)
	mac.Write([]byte("bashart:task-media-key:v1"))
	for _, value := range []string{ownerID, taskID, outputID} {
		mac.Write(binary.BigEndian.AppendUint64(nil, uint64(len(value))))
		mac.Write([]byte(value))
	}
	return mac.Sum(nil), nil
}

func SealTaskMedia(master []byte, ownerID, taskID string, descriptor MediaDescriptor, plan DirectPlan) (MediaDescriptor, error) {
	key, err := TaskMediaDeliveryKey(master, ownerID, taskID, descriptor.ResourceID)
	if err != nil {
		return MediaDescriptor{}, err
	}
	sealed, err := SealMediaDelivery(key, plan.URL, plan.ExpiresAt)
	if err != nil {
		return MediaDescriptor{}, err
	}
	descriptor.Origin = MediaOriginDirect
	descriptor.Sealed = &sealed
	return descriptor, nil
}

func TaskMediaPayload(master []byte, ownerID, taskID string, descriptor MediaDescriptor, now time.Time) (MediaDeliveryPayload, error) {
	if descriptor.Origin != MediaOriginDirect || descriptor.Sealed == nil {
		return MediaDeliveryPayload{}, errors.New("media delivery is unavailable")
	}
	key, err := TaskMediaDeliveryKey(master, ownerID, taskID, descriptor.ResourceID)
	if err != nil {
		return MediaDeliveryPayload{}, err
	}
	return OpenMediaDelivery(key, *descriptor.Sealed, now)
}
