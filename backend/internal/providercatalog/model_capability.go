package providercatalog

import (
	"errors"
	"fmt"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/protocol"
)

// CapabilityRecord is the persisted capability portion of a channel model.
type CapabilityRecord struct {
	Capability       string
	ConfigJSON       string
	Protocol         string
	ProviderModelKey string
	ModelKey         string
}

type NormalizeCapabilityConfig func(string, string, string, *generation.ModelCapabilityConfig, ...*protocol.Registry) (*generation.ModelCapabilityConfig, error)

func NormalizedChannelModelCapability(record *CapabilityRecord, normalize NormalizeCapabilityConfig, registries ...*protocol.Registry) (*generation.ModelCapabilityConfig, error) {
	if record == nil {
		return nil, errors.New("渠道模型为空")
	}
	capability := generation.NormalizeCapability(record.Capability)
	if capability == "audio" {
		return nil, nil
	}
	if capability != "text" && capability != "image" && capability != "video" {
		return nil, fmt.Errorf("不支持的渠道模型能力：%s", record.Capability)
	}
	config, err := generation.DecodeModelCapabilityConfig(record.ConfigJSON)
	if err != nil {
		return nil, fmt.Errorf("解析渠道模型能力配置失败：%w", err)
	}
	return normalize(capability, record.Protocol, firstModelKey(record.ProviderModelKey, record.ModelKey), config, registries...)
}

func firstModelKey(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
