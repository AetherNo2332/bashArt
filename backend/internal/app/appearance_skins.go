package app

import "yingce/backend/internal/appearance"

type AppearanceSkinModeTokens = appearance.AppearanceSkinModeTokens
type AppearanceSkinComponentTokens = appearance.AppearanceSkinComponentTokens
type AppearanceSkinTokens = appearance.AppearanceSkinTokens
type AppearanceSkinButtons = appearance.AppearanceSkinButtons
type AppearanceSkinButtonFill = appearance.AppearanceSkinButtonFill
type AppearanceSkinTheme = appearance.AppearanceSkinTheme

func defaultAppearanceSkinButtons() AppearanceSkinButtons {
	return appearance.DefaultAppearanceSkinButtons()
}

func defaultAppearanceSkinThemes() []AppearanceSkinTheme {
	return appearance.DefaultAppearanceSkinThemes()
}

func defaultClassicAppearanceSkin() AppearanceSkinTheme {
	return appearance.DefaultClassicAppearanceSkin()
}

func cloneAppearanceSkin(source AppearanceSkinTheme, id, name, description string) AppearanceSkinTheme {
	return appearance.CloneAppearanceSkin(source, id, name, description)
}

func normalizeAppearanceSkinThemes(themes []AppearanceSkinTheme) []AppearanceSkinTheme {
	return appearance.NormalizeAppearanceSkinThemes(themes)
}

func validateAppearanceSkinThemes(themes []AppearanceSkinTheme, selectedID string) error {
	return appearance.ValidateAppearanceSkinThemes(themes, selectedID)
}

func activeAppearanceSkin(themes []AppearanceSkinTheme, id string) AppearanceSkinTheme {
	return appearance.ActiveAppearanceSkin(themes, id)
}
