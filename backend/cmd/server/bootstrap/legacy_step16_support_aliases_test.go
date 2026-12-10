package bootstrap

import (
	"yingce/backend/internal/assets"
	"yingce/backend/internal/assets/eagle"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/plugincenter"
	pluginapp "yingce/backend/internal/plugincenter/application"
	"yingce/backend/internal/providercatalog"
)

type PluginManagementView = plugincenter.PluginManagementView

const (
	PluginEagleAssetConnector = plugincenter.PluginEagleAssetConnector
	PluginPromptOptimizer     = plugincenter.PluginPromptOptimizer
	PluginPortraitClearance   = plugincenter.PluginPortraitClearance
	PluginAIArtCritique       = plugincenter.PluginAIArtCritique
	PluginMediaConversion     = plugincenter.PluginMediaConversion
	PluginEditorShell         = plugincenter.PluginEditorShell
	PluginUserFeedback        = plugincenter.PluginUserFeedback
	PluginOriginOfficial      = plugincenter.PluginOriginOfficial
	PluginOriginSystem        = plugincenter.PluginOriginSystem
	PluginOriginUploaded      = plugincenter.PluginOriginUploaded
	PluginKindProtocol        = plugincenter.PluginKindProtocol
	PluginKindApplication     = plugincenter.PluginKindApplication
	PluginKindPayment         = plugincenter.PluginKindPayment
	PluginKindSMS             = plugincenter.PluginKindSMS
	PluginScopeSystem         = plugincenter.PluginScopeSystem
	PluginScopeUser           = plugincenter.PluginScopeUser
	PluginConfigurationNone   = plugincenter.PluginConfigurationNone
	PluginConfigurationSystem = plugincenter.PluginConfigurationSystem
	PluginConfigurationUser   = plugincenter.PluginConfigurationUser
)

var (
	officialApplicationPolicies = plugincenter.OfficialApplicationPolicies
	systemPaymentPolicies       = plugincenter.SystemPaymentPolicies
	systemSMSPolicies           = plugincenter.SystemSMSPolicies
	pluginManagementFromView    = plugincenter.PluginManagementFromView
	pluginManagement            = plugincenter.PluginManagement
	knownPluginIDs              = plugincenter.KnownPluginIDs
	runtimePluginByID           = plugincenter.RuntimePluginByID
	isSystemSMSPluginID         = plugincenter.IsSystemSMSPluginID
)

type PluginView = plugincenter.PluginView
type PluginManifestView = plugincenter.PluginManifestView
type pluginRecord = plugincenter.Record
type pluginRegistryRecord = plugincenter.RegistryRecord

const paymentRuntimeReadyFile = ".ready"

var (
	newPluginRuntime                     = plugincenter.New
	officialPluginPackageDir             = plugincenter.OfficialPluginPackageDir
	materializePaymentBackend            = plugincenter.MaterializePaymentBackend
	materializePaymentBackendFromPackage = plugincenter.MaterializePaymentBackendFromPackage
	pluginHash                           = plugincenter.PackageHash
	isPaymentPluginManifest              = plugincenter.IsPaymentPluginManifest
)

type (
	ProviderCatalogView           = providercatalog.CatalogView
	ProviderCatalogItem           = providercatalog.CatalogItem
	ProviderCatalogModel          = providercatalog.CatalogModel
	ProviderCatalogPriceTier      = providercatalog.CatalogPriceTier
	ProviderCatalogVerifyRequest  = providercatalog.VerifyRequest
	ProviderCatalogVerifyResult   = providercatalog.VerifyResult
	ProviderCatalogInstallModel   = providercatalog.InstallModel
	ProviderCatalogInstallRequest = providercatalog.InstallRequest
)

type UserAssetPage = assets.UserAssetPage

type UserAssetPageFilter = assets.UserAssetPageFilter

type CreateAssetFolderRequest = assets.CreateAssetFolderRequest

type UpdateAssetFolderRequest = assets.UpdateAssetFolderRequest

type MoveUserAssetsRequest = assets.MoveUserAssetsRequest

const SessionCookieName = auth.SessionCookieName

// Shared account administration and portrait providers still use these helpers.
var (
	hashPassword         = auth.HashPassword
	normalizeUsername    = auth.NormalizeUsername
	normalizeEmail       = auth.NormalizeEmail
	normalizeDisplayName = auth.NormalizeDisplayName
	validateUsername     = auth.ValidateUsername
	validatePassword     = auth.ValidatePassword
	validateEmail        = auth.ValidateEmail
	hashToken            = auth.HashToken
	randomToken          = auth.RandomToken
)

const eagleDefaultBaseURL = eagle.DefaultBaseURL

type EagleFolder = eagle.Folder
type EagleLibrary = eagle.Library
type EagleItem = eagle.Item
type EagleItemQuery = eagle.ItemQuery
type EagleAddItemRequest = eagle.AddItemRequest
type EagleCreatedItem = eagle.CreatedItem
type EagleFile = eagle.File

var validateEagleBaseURL = eagle.ValidateBaseURL
var isEagleMediaDataURL = eagle.IsMediaDataURL
var normalizeEagleItemCollections = eagle.NormalizeItemCollections
var normalizeAssetFolderName = assets.NormalizeAssetFolderName
var uniqueNonemptyStrings = assets.UniqueNonemptyStrings
var clientAssetPayload = canvas.ClientAssetPayload
var clientAssetListPayload = canvas.ClientAssetListPayload
var validateSyncedPayload = canvas.ValidateSyncedPayload
var containsInlineMediaDataURL = canvas.ContainsInlineMediaDataURL
var assetFromJSON = canvas.AssetFromJSON

type PluginStateView = pluginapp.PluginStateView
type AdminPluginStateView = pluginapp.AdminPluginStateView
