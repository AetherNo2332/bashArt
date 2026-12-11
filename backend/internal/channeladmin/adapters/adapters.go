// Package adapters holds composition-side implementations of channeladmin
// ports that need capability packages which import channeladmin themselves
// (billing tests and sms); keeping them in this subpackage avoids cycles.
package adapters

import (
	"encoding/json"
	"path/filepath"

	"yingce/backend/internal/billing"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/plugincenter"
	"yingce/backend/internal/protocol"
)

// PricingValidator implements channeladmin.PricingValidationPort from billing
// rules and the image selector contract.
type PricingValidator struct{}

var _ channeladmin.PricingValidationPort = PricingValidator{}

func (PricingValidator) ValidateCreditCostPricing(capability, mode string, cost model.CreditCostPricing) error {
	return billing.ValidateCreditCostPricing(capability, mode, cost)
}

func (PricingValidator) ValidateTokenPrices(capability string, input, output, cached, write int64) error {
	return billing.ValidateTokenPrices(capability, input, output, cached, write)
}

func (PricingValidator) ValidateImagePriceSelector(schema json.RawMessage, raw json.RawMessage) (json.RawMessage, error) {
	var parameters []protocol.ImageParameter
	if err := channeladmin.DecodeSnapshot(schema, &parameters); err != nil {
		return nil, err
	}
	var selector map[string]string
	if err := channeladmin.DecodeSnapshot(raw, &selector); err != nil {
		return nil, err
	}
	if err := logicalmodel.ValidateImageParameterPriceSelector(parameters, selector); err != nil {
		return nil, err
	}
	return json.Marshal(selector)
}

// ScreenSpecNormalizer implements channeladmin.ScreenSpecPort with the AutoDL
// workflow package owned by the plugin capability.
type ScreenSpecNormalizer struct{}

var _ channeladmin.ScreenSpecPort = ScreenSpecNormalizer{}

func (ScreenSpecNormalizer) NormalizeVideoScreenSpec(raw json.RawMessage, modelKey string) (json.RawMessage, error) {
	return NormalizeVideoScreenSpec(raw, modelKey)
}

// NormalizeVideoScreenSpec validates and rewrites AutoDL screen specs through
// the official plugin workflow package.
func NormalizeVideoScreenSpec(raw json.RawMessage, modelKey string) (json.RawMessage, error) {
	var profile *generation.VideoCapabilityConfig
	if err := channeladmin.DecodeSnapshot(raw, &profile); err != nil {
		return nil, err
	}
	dir, err := plugincenter.OfficialPluginPackageDir()
	if err != nil {
		return nil, kernel.BadAuthRequest("无法读取 AutoDL 工作流规格")
	}
	pkg, err := plugincenter.InspectOfficialPluginPackage(filepath.Join(dir, "autodl-comfyui.yingce-plugin"))
	if err != nil {
		return nil, kernel.BadAuthRequest("无法读取 AutoDL 工作流规格")
	}
	result, err := generation.NormalizeAutoDLVideoScreenSpec(profile, modelKey, pkg.Info.Manifest.Contributes.Workflows)
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}
