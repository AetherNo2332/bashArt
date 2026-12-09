package generation

import (
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/protocol"
)

func ResolveImageCapabilityParameters(image *ImageCapabilityConfig, definitions []protocol.ImageParameter, model string) error {
	configured := importImageCapabilityParameters(image, definitions, model)
	parameters, err := protocol.ResolveImageParameters(definitions, configured, model)
	if err != nil {
		return kernel.BadAuthRequest("图片参数配置无效：" + err.Error())
	}
	image.Parameters = parameters
	return ProjectImageParameters(image)
}

func importImageCapabilityParameters(image *ImageCapabilityConfig, definitions []protocol.ImageParameter, model string) []protocol.ImageParameter {
	configured := image.Parameters
	if configured == nil {
		// Import existing declarations once. A resolution-only plugin may import
		// old quality tiers only when every value is explicitly in its contract.
		hasQuality := false
		for _, p := range definitions {
			if p.Name == "quality" && p.AppliesTo(model) {
				hasQuality = true
			}
		}
		for _, definition := range definitions {
			if !definition.AppliesTo(model) {
				continue
			}
			p := definition
			p, enabled, values, initial := importImageParameterFields(image, p, hasQuality)
			p = restrictImportedImageParameter(p, definition, enabled, values, initial)
			configured = append(configured, p)
		}
	}
	return configured
}

func importImageParameterFields(image *ImageCapabilityConfig, p protocol.ImageParameter, hasQuality bool) (protocol.ImageParameter, bool, []string, string) {
	enabled := p.IsEnabled()
	var values []string
	var initial string
	switch p.Name {
	case "size":
		enabled = image.Size.Parameter != "none"
		values, initial = image.Size.Values, image.Size.Default
	case "imageResolution":
		enabled = image.Resolution.Supported
		values, initial = image.Resolution.Values, image.Resolution.Default
		if !enabled && !hasQuality && image.Quality.Supported {
			valid := len(image.Quality.Values) > 0
			for _, value := range image.Quality.Values {
				valid = valid && p.Accepts(value)
			}
			if valid {
				enabled, values, initial = true, image.Quality.Values, image.Quality.Default
			}
		}
	case "quality":
		enabled, values, initial = image.Quality.Supported, image.Quality.Values, image.Quality.Default
	case "transparentBackground":
		enabled, p.Default = image.TransparentBackground.Supported, image.TransparentBackground.Default
	case "count":
		maximum := float64(image.MaxOutputs)
		if p.Max == nil || maximum < *p.Max {
			p.Max = &maximum
		}
	}
	return p, enabled, values, initial
}
func restrictImportedImageParameter(p, definition protocol.ImageParameter, enabled bool, values []string, initial string) protocol.ImageParameter {
	if len(values) > 0 {
		p.Values = nil
		for _, value := range values {
			if definition.Accepts(value) {
				p.Values = append(p.Values, value)
			}
		}
		if len(p.Values) == 0 {
			enabled = false
		}
		if p.Accepts(initial) {
			p.Default = initial
		} else if len(p.Values) > 0 {
			p.Default = p.Values[0]
		}
	}
	p.Enabled = &enabled
	return p
}
