package ecommerceagent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"yingce/backend/internal/ecommercecatalog"
)

// RecommendationSignature is the persisted signature of the original request.
func RecommendationSignature(req DirectionsRequest) string {
	raw, _ := json.Marshal(req)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// DirectionSelectionFromStored projects the already authorized persisted choice.
func DirectionSelectionFromStored(recommendationID string, stored StoredDirection) *DirectionSelection {
	direction := &Direction{ID: stored.ID, Name: stored.Name, Summary: stored.Summary, Tags: stored.Tags, CategoryFit: stored.CategoryFit, Visual: stored.Visual}
	return &DirectionSelection{RecommendationID: recommendationID, DirectionID: stored.ID, Status: "selected", PlanningContext: stored.Strategy, Direction: direction}
}

func WorkbenchPlatform(draft ecommercecatalog.Draft) Platform {
	return ecommerceWorkbenchPlatform(draft)
}
func WorkbenchFastDirectionsRequest(draft ecommercecatalog.Draft) string {
	return ecommerceFastDirectionsRequest(draft)
}
func WorkbenchDirectionsPrompt(draft ecommercecatalog.Draft) (string, string) {
	return ecommerceWorkbenchDirectionsPrompt(draft)
}
func CompactStrategy(strategy map[string]any) map[string]any {
	return ecommerceCompactStrategy(strategy)
}
func PrepareDirections(recs []Recommendation, draft ecommercecatalog.Draft, ratio string) error {
	return prepareEcommerceDirections(recs, draft, ratio)
}

func WorkbenchDirectionsRequest(projectID string, draft ecommercecatalog.Draft) DirectionsRequest {
	return ecommerceWorkbenchDirectionsRequest(projectID, draft)
}

func ValidateOrchestrationCatalogModel(catalog []CreativeCatalogModel, choice OrchestrationModel, vision bool) error {
	return validateOrchestrationCatalogModel(catalog, choice, vision)
}
