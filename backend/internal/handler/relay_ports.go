package handler

import (
	"context"
	"time"
)

type CustomRelayRuntimePort interface {
	RuntimePolicyReader
	RequireFeature(string) error
	AcquireCustomRelaySlot(context.Context, string, int, time.Duration) (func(), bool, error)
}

type SystemProxyRuntimePort interface {
	RuntimePolicyReader
	AcquireChannelSlot(context.Context, string, string, time.Duration) (func(), int, error)
}

type FeatureGate interface {
	RequireFeature(string) error
}
