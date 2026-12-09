package handler

import (
	"context"
	"time"

	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
)

type FeatureReader interface {
	FeatureAvailability() (*platform.PublicFeatureAvailability, error)
	RequireFeature(string) error
}

type FeatureAdminPort interface {
	FeatureReader
	AdminFeatureAvailability(*model.User) (*platform.PublicFeatureAvailability, error)
	UpdateFeatureAvailability(*model.User, platform.FeatureAvailability) (*platform.PublicFeatureAvailability, error)
}

type RuntimePolicyAdminPort interface {
	AdminRuntimePolicySetting(*model.User) (*platform.PublicRuntimePolicySetting, error)
	AdminSelfUseRuntimePolicy(*model.User) (*platform.PublicRuntimePolicySetting, error)
	UpdateRuntimePolicySetting(*model.User, platform.RuntimePolicySetting) (*platform.PublicRuntimePolicySetting, error)
	ResetRuntimePolicySetting(*model.User) (*platform.PublicRuntimePolicySetting, error)
}

type RequestCoordinator interface {
	AllowRequest(context.Context, string, int, time.Duration) (bool, error)
	RequestRetryAfter(context.Context, string, time.Duration) time.Duration
}

type PlatformPorts struct {
	Features    FeatureAdminPort
	Policy      RuntimePolicyAdminPort
	Runtime     RuntimePolicyReader
	Creation    cp.Platform
	CustomRelay CustomRelayRuntimePort
	SystemProxy SystemProxyRuntimePort
}
