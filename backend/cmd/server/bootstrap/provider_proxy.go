package bootstrap

import (
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider"
)

func newProxyRuntime(registry func() *protocol.Registry) *provider.ProxyPolicy {
	return &provider.ProxyPolicy{Registry: registry}
}
