package app

import (
	"path/filepath"

	"yingce/backend/internal/generation"
)

// AutoDL's complete resolution label also controls orientation. The bundled
// workflow contract supplies preset choices (exact workflow first, then the
// generic "*" entry); administrators may add labels the upstream accepts.
// Client-supplied fixedScreenSpec values are ignored.
func normalizeAutoDLVideoScreenSpec(profile *VideoCapabilityConfig, modelName string) (*VideoCapabilityConfig, error) {
	dir, err := officialPluginPackageDir()
	if err != nil {
		return nil, BadAuthRequest("无法读取 AutoDL 工作流规格")
	}
	pkg, err := inspectOfficialPluginPackage(filepath.Join(dir, "autodl-comfyui.yingce-plugin"))
	if err != nil {
		return nil, BadAuthRequest("无法读取 AutoDL 工作流规格")
	}
	return generation.NormalizeAutoDLVideoScreenSpec(profile, modelName, pkg.info.Manifest.Contributes.Workflows)
}

func applyAutoDLVideoScreenSpec(input *canvasGenerationInput, profile *VideoCapabilityConfig) {
	if input == nil || profile == nil || profile.FixedScreenSpec == nil {
		return
	}
	input.Config.Size = ""
	resolution := videoResolutionNameRequest(profile, input.Config.VQuality)
	if resolution != "" {
		input.Config.VQuality = resolution
	} else if isAutomaticVideoResolution(input.Config.VQuality) {
		input.Config.VQuality = profile.DefaultResolution
	}
}
