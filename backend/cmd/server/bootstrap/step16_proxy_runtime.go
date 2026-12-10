package bootstrap

import (
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider"
)

func newStep16ProxyRuntime(registry func() *protocol.Registry) *provider.ProxyPolicy {
	return &provider.ProxyPolicy{Registry: registry}
}
