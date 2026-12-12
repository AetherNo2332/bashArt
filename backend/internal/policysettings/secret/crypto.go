package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"errors"
	"strings"
	"yingce/backend/internal/assets"
)

func (s *Service) EncryptSettingSecret(value string) (string, error) {
	if s == nil {
		return "", ErrUnavailable
	}
	if value == "" {
		return "", nil
	}
	key, err := s.Key()
	if err != nil {
		return "", err
	}
	return assets.SealSettingValue(key, EncryptedSettingPrefix, value)
}

func (s *Service) DecryptSettingSecret(value string) (string, error) {
	if s == nil {
		return "", ErrUnavailable
	}
	if !strings.HasPrefix(value, EncryptedSettingPrefix) {
		return value, nil
	}
	payload, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(value, EncryptedSettingPrefix))
	if err != nil {
		return "", errors.New("OSS 密钥密文格式无效")
	}
	key, err := s.Key()
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(payload) < gcm.NonceSize() {
		return "", errors.New("OSS 密钥密文长度无效")
	}
	plaintext, err := gcm.Open(nil, payload[:gcm.NonceSize()], payload[gcm.NonceSize():], nil)
	if err != nil {
		return "", errors.New("OSS 密钥解密失败，请检查存储加密密钥")
	}
	return string(plaintext), nil
}
