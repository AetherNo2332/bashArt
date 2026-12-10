package bootstrap

import (
	"archive/zip"
	"io"
	"mime/multipart"
	"yingce/backend/internal/appearance"
)

const appearanceSettingKey = "appearance"

const (
	AppearanceAssetLogo        = appearance.AssetLogo
	AppearanceAssetDarkLogo    = appearance.AssetDarkLogo
	AppearanceAssetVideo       = appearance.AssetVideo
	AppearanceAssetPoster      = appearance.AssetPoster
	AppearanceAssetUpdateImage = appearance.AssetUpdateImage
	AppearanceAssetUpdateVideo = appearance.AssetUpdateVideo
)

const (
	appearanceSchemaVersion    = appearance.SchemaVersion
	defaultAppearanceBrandName = appearance.DefaultBrandName
	defaultAppearanceBrandSlug = appearance.DefaultBrandSlug
	defaultAppearanceSkinID    = appearance.DefaultSkinID
	defaultAppearanceLogoURL   = appearance.DefaultLogoURL
	defaultAppearanceVideoURL  = appearance.DefaultVideoURL
	defaultAppearancePosterURL = appearance.DefaultPosterURL
	defaultAppearanceHeroTitle = appearance.DefaultHeroTitle
	defaultRedeemPurchaseURL   = appearance.DefaultRedeemPurchaseURL
)

type AppearanceSetting = appearance.AppearanceSetting

type PublicAppearanceSetting = appearance.PublicAppearanceSetting

type AdminAppearanceSetting = appearance.AdminAppearanceSetting

type CanvasAppearance = appearance.CanvasAppearance

type AppearanceSkinModeTokens = appearance.AppearanceSkinModeTokens

type AppearanceSkinComponentTokens = appearance.AppearanceSkinComponentTokens

type AppearanceSkinTokens = appearance.AppearanceSkinTokens

type AppearanceSkinButtons = appearance.AppearanceSkinButtons

type AppearanceSkinButtonFill = appearance.AppearanceSkinButtonFill

type AppearanceSkinTheme = appearance.AppearanceSkinTheme

func defaultAppearanceSetting() AppearanceSetting {
	return appearance.DefaultSetting()
}

func AppearanceAssetMaxBytes(slot string) (int64, error) {
	return appearance.AssetMaxBytes(slot)
}

func validateAppearanceUpload(slot string, header *multipart.FileHeader) (string, error) {
	return appearance.ValidateUpload(slot, header)
}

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

const Live2DMaxBytes = appearance.Live2DMaxBytes

type Live2DImport = appearance.Live2DImport

func live2DFileName(name string) bool {
	return appearance.ValidLive2DFileName(name)
}

func validateLive2DArchive(reader io.ReaderAt, size int64) (string, error) {
	return appearance.ValidateLive2DArchive(reader, size)
}

const AgentAvatarBundleMaxBytes = appearance.AgentAvatarBundleMaxBytes

const agentAvatarBundleResourceKind = appearance.AgentAvatarBundleResourceKind

type AgentAvatarBundleManifest = appearance.AgentAvatarBundleManifest

type AgentAvatarBundleImport = appearance.AgentAvatarBundleImport

func validAgentAvatarBundlePath(name string) bool {
	return appearance.ValidAgentAvatarBundlePath(name)
}

func ignoredAgentAvatarMetadata(name string) bool {
	return appearance.IgnoredAgentAvatarMetadata(name)
}

func readAgentAvatarZipFile(file *zip.File, maxBytes int64) ([]byte, error) {
	return appearance.ReadAgentAvatarZipFile(file, maxBytes)
}

func parseAgentAvatarManifest(data []byte) (AgentAvatarBundleManifest, error) {
	return appearance.ParseAgentAvatarManifest(data)
}

func validAgentAvatarMP4(data []byte) bool {
	return appearance.ValidAgentAvatarMP4(data)
}

func validateAgentAvatarBundleArchive(reader io.ReaderAt, size int64) (AgentAvatarBundleManifest, error) {
	return appearance.ValidateAgentAvatarBundleArchive(reader, size)
}

type UpdateAnnouncement = appearance.UpdateAnnouncement

type UpdateRelease = appearance.UpdateRelease

type UpdateBlock = appearance.UpdateBlock

func normalizeUpdateAnnouncement(value UpdateAnnouncement) (UpdateAnnouncement, error) {
	return appearance.NormalizeUpdateAnnouncement(value)
}

func updateResourceSlot(kind string) string {
	return appearance.UpdateResourceSlot(kind)
}

func updateReferenced(value UpdateAnnouncement, id string) bool {
	return appearance.UpdateReferenced(value, id)
}

func publicUpdateAnnouncement(value UpdateAnnouncement, revision string) UpdateAnnouncement {
	return appearance.PublicUpdateAnnouncement(value, revision)
}

const drawingEngineSettingKey = "drawing_engine"
const tldrawLicenseKeySettingKey = "tldraw_license_key"
const DrawingEngineTldraw = appearance.DrawingEngineTldraw
const DrawingEngineExcalidraw = appearance.DrawingEngineExcalidraw

type DrawingEngineSetting = appearance.DrawingEngineSetting
type PublicDrawingEngineSetting = appearance.PublicDrawingEngineSetting

var defaultDrawingEngineSetting = appearance.DefaultDrawingEngineSetting
var validateDrawingEngineSetting = appearance.ValidateDrawingEngineSetting
