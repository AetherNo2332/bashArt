package bootstrap

import (
	"yingce/backend/internal/channeladmin"
	catalogapp "yingce/backend/internal/ecommercecatalog/application"
	"yingce/backend/internal/repository"
)

// NewKnowledgeMaintenance assembles the catalog owner without starting workers
// or constructing the unrelated HTTP and generation graph.
func NewKnowledgeMaintenance(repo *repository.Repository, dataDir string) (*catalogapp.Runtime, error) {
	return newEcommerceCatalogRuntime(repo, dataDir, catalogapp.Host{RequireAdmin: channeladmin.RequireAdmin})
}
