package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
)

func LocationDigest(value Settings) string {
	value = NormalizeSettings(value)
	payload := strings.Join([]string{value.Provider, value.Endpoint, value.Bucket, value.Region, strconv.FormatBool(value.PathStyle), value.PathPrefix}, "\x00")
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func TestDigest(value Settings) string {
	payload := strings.Join([]string{LocationDigest(value), value.AccessKeyID, value.AccessKeySecret, value.SessionToken}, "\x00")
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}
