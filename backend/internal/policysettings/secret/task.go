package secret

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

func (s *Service) ProtectTaskSecrets(value interface{}) error {
	if s == nil {
		return ErrUnavailable
	}
	switch item := value.(type) {
	case map[string]interface{}:
		for key, child := range item {
			if isTaskSecretField(key) {
				secret, _ := child.(string)
				if secret != "" && secret != "system" && !strings.HasPrefix(secret, EncryptedSettingPrefix) {
					encrypted, err := s.EncryptSettingSecret(secret)
					if err != nil {
						return err
					}
					item[key] = encrypted
				}
				continue
			}
			if err := s.ProtectTaskSecrets(child); err != nil {
				return err
			}
		}
	case []interface{}:
		for _, child := range item {
			if err := s.ProtectTaskSecrets(child); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) DecryptTaskInputJSON(raw string) (string, error) {
	if s == nil {
		return "", ErrUnavailable
	}
	if strings.TrimSpace(raw) == "" || !strings.Contains(raw, EncryptedSettingPrefix) {
		return raw, nil
	}
	var input interface{}
	if err := decodeJSON([]byte(raw), &input); err != nil {
		return "", err
	}
	if err := s.DecryptTaskSecrets(input); err != nil {
		return "", err
	}
	encoded, err := json.Marshal(input)
	return string(encoded), err
}

func (s *Service) DecryptTaskSecrets(value interface{}) error {
	if s == nil {
		return ErrUnavailable
	}
	switch item := value.(type) {
	case map[string]interface{}:
		for key, child := range item {
			if isTaskSecretField(key) {
				secret, _ := child.(string)
				if strings.HasPrefix(secret, EncryptedSettingPrefix) {
					plain, err := s.DecryptSettingSecret(secret)
					if err != nil {
						return err
					}
					item[key] = plain
				}
				continue
			}
			if err := s.DecryptTaskSecrets(child); err != nil {
				return err
			}
		}
	case []interface{}:
		for _, child := range item {
			if err := s.DecryptTaskSecrets(child); err != nil {
				return err
			}
		}
	}
	return nil
}

func isTaskSecretField(key string) bool {
	switch key {
	case "apiKey", "secretKey", "runningHubWalletApiKey", "runningHubUploadApiKey":
		return true
	default:
		return false
	}
}

func decodeJSON(raw []byte, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	var extra json.RawMessage
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("JSON contains trailing data")
		}
		return err
	}
	return nil
}
func (s *Service) ProtectTaskSecretsRaw(raw json.RawMessage) (json.RawMessage, error) {
	if s == nil {
		return nil, ErrUnavailable
	}
	var value any
	if err := decodeJSON(raw, &value); err != nil {
		return nil, err
	}
	if err := s.ProtectTaskSecrets(value); err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
