package bootstrap

import dramadomain "yingce/backend/internal/drama"

// Existing media probe assertions consume the actual owner rules.
var dramaCanvasAssetID = dramadomain.CanvasAssetID
var dramaCanvasAsset = dramadomain.BuildCanvasAsset
var errDramaTaskControlUnavailable = dramadomain.ErrTaskControlUnavailable
var errDramaApplierLease = dramadomain.ErrResultLease
