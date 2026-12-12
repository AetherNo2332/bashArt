package application

import (
	"time"
	"yingce/backend/internal/model"
)

// AssetStore limits persistence to the operations consumed by project orchestration.
type AssetStore interface {
	ProjectAssetImageReferences(userID string, assetIDs []string) ([]AssetImageReference, error)
	CommitProjectAssetImage(projectID string, expectedVersionID string, asset *model.Asset, version *model.AssetVersion, representation *model.AssetRepresentation) (bool, error)
	AssetForUser(userID string, id string) (*model.Asset, error)
	UpsertAsset(asset *model.Asset) error
	CanvasProjectForUser(userID string, id string) (*model.CanvasProject, error)
	AssignCanvasToProject(userID string, canvasID string, projectID string) error
	UnassignCanvasFromProject(userID string, projectID string, canvasID string, updatedAt time.Time, revision int64) error
}
