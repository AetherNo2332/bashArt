package app

import "yingce/backend/internal/appearance"

// CanvasAppearance 见 internal/appearance；app 只保留别名与透传。
type CanvasAppearance = appearance.CanvasAppearance

func defaultCanvasAppearance() CanvasAppearance {
	return appearance.DefaultCanvasAppearance()
}

func normalizeCanvasAppearance(value CanvasAppearance) (CanvasAppearance, error) {
	return appearance.NormalizeCanvasAppearance(value)
}

func validAvatarState(state string) bool {
	return appearance.ValidAvatarState(state)
}

func validAvatarClipID(value string) bool {
	return appearance.ValidAvatarClipID(value)
}
