package handler

import (
	"context"
	"encoding/json"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

type UserCanvasPort interface {
	UserCanvasProjectSummaries(string) ([]canvas.UserDataSummary, error)
	UserCanvasProjectsPage(string, int, int, string, string, string) (canvas.CanvasLibraryPage, error)
	UserCanvasProjectMetadata(string, string) (*model.CanvasProject, error)
	UserCanvasProject(string, string) (json.RawMessage, error)
	UserCanvasSyncStatus(string, string) (canvas.CanvasSyncStatus, error)
	ChangeUserCanvasEditLease(string, string, canvas.CanvasEditLeaseRequest) (map[string]any, error)
	ApplyUserCanvasOperations(string, string, canvas.CanvasOperationsRequest) (canvas.UserDataSummary, error)
	PreviewCanvasReferenceMigration(string, string) (canvas.CanvasReferenceMigrationPreview, error)
	MigrateCanvasReferences(string, string, canvas.CanvasReferenceMigrationRequest) (canvas.UserDataSummary, error)
	DeleteUserCanvasProject(string, string) error
}

type UserAssetPort interface {
	UserAssetsByIDs(string, []string) ([]json.RawMessage, error)
	UserAssetSummaries(string) ([]canvas.UserDataSummary, error)
	UserDataSnapshot(string) (canvas.UserDataSnapshot, error)
	UserAsset(string, string) (json.RawMessage, error)
	UpsertUserAsset(string, json.RawMessage) (canvas.UserDataSummary, error)
	PurgeUserAsset(string, string) error
	PurgeUserAssets(string, []string) error
}

// UserAssetLibraryPort supplies the asset catalogue and character-card enrichment.
type UserAssetLibraryPort interface {
	UserAssetsPage(string, int, int, assets.UserAssetPageFilter) (assets.UserAssetPage, error)
	AssetFolders(string) ([]model.AssetFolder, error)
	CreateAssetFolder(string, assets.CreateAssetFolderRequest) (model.AssetFolder, error)
	UpdateAssetFolder(string, string, assets.UpdateAssetFolderRequest) (model.AssetFolder, error)
	DeleteAssetFolder(string, string) error
	MoveUserAssetsToFolder(string, assets.MoveUserAssetsRequest) error
}

type CanvasHistoryPort interface {
	CanvasHistory(string, string) (canvas.CanvasHistoryList, error)
	CanvasHistorySnapshot(string, string, string) (*model.CanvasSnapshot, error)
	RestoreCanvasHistory(string, string, string, *int64) (canvas.UserDataSummary, error)
	UserCanvasProject(string, string) (json.RawMessage, error)
}

type CanvasShotMigrationPort interface {
	PreviewCanvasShotMigration(string, string) (canvas.CanvasShotMigrationPreview, error)
	MigrateCanvasShots(string, string, canvas.CanvasShotMigrationRequest) (canvas.CanvasShotMigrationResult, error)
	RollbackCanvasShots(string, string, canvas.CanvasShotMigrationRollbackRequest) (canvas.CanvasShotMigrationRollbackResult, error)
}

type CanvasSharePort interface {
	CanvasShareStatus(string, string) (canvas.CanvasShareStatus, error)
	CreateCanvasShare(string, string, canvas.CanvasShareRequest) (canvas.CanvasShareStatus, error)
	DeleteCanvasShare(string, string) error
	PublicCanvasShare(string) (canvas.PublicCanvasShare, error)
	PrepareSharedCanvasResourceDelivery(string, string, assets.AccessOptions, string) (*assets.ResourceDelivery, error)
}

type CanvasRealtimePort interface {
	OpenCanvasRealtime(context.Context, string, string) (*canvas.RealtimeSession, []canvas.CanvasPresence, error)
	UserCanvasProjectMetadata(string, string) (*model.CanvasProject, error)
}

type CanvasStoryboardPort interface {
	SplitCanvasStoryboard(context.Context, string, string, service.CanvasStoryboardSplitRequest) (*service.CanvasStoryboardSplitResult, error)
}

type CanvasCLIPort interface {
	ExecuteCanvasCommand(string, string, string, string) (canvas.CLIResult, error)
}

// UserDataPorts groups independent consumers in the remaining resource routes.
type UserDataPorts struct {
	Canvas       UserCanvasPort
	Assets       UserAssetPort
	AssetLibrary UserAssetLibraryPort
	Storyboard   CanvasStoryboardPort
	Prompts      UserPromptPort
}
