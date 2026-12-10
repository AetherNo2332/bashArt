package secret

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/storage"
)

const EncryptedSettingPrefix = "enc:v1:"

var ErrUnavailable = kernel.NewAppError(503, "配置加密服务不可用")

type Service struct{ dataDir string }

func New(dataDir string) (*Service, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, ErrUnavailable
	}
	return &Service{dataDir: dataDir}, nil
}
func (s *Service) Key() ([]byte, error) {
	if s == nil || strings.TrimSpace(s.dataDir) == "" {
		return nil, ErrUnavailable
	}
	path := filepath.Join(s.dataDir, ".settings-key")
	if data, err := os.ReadFile(path); err == nil && len(data) == 32 {
		return data, nil
	}
	if err := os.MkdirAll(s.dataDir, 0o750); err != nil {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, err
	}
	if err := storage.PublishSettingsKey(path, key, os.Link); errors.Is(err, os.ErrExist) {
		return readExistingSettingsKey(path)
	} else if err != nil {
		return nil, err
	}
	return key, nil
}

func readExistingSettingsKey(path string) ([]byte, error) {
	// An older process or the exclusive-create fallback may still be writing.
	for attempt := 0; attempt < 11; attempt++ {
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil, fmt.Errorf("读取存储加密密钥失败：%w", readErr)
		}
		if len(data) == 32 {
			return data, nil
		}
		if attempt < 10 {
			time.Sleep(5 * time.Millisecond)
		}
	}
	return nil, errors.New("存储加密密钥长度无效")
}
