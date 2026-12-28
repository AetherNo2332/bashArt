// Package project is the Project business domain: it owns the project head and
// its lifecycle, the project folder tree, pinned asset-version links, the
// append-only project history and the minimal project write gate.
package project

import "bashart/backend/modules/project/api"

// Public aliases only; no logic or state at the domain root.
type (
	Service              = api.Service
	WriteGate            = api.WriteGate
	ProjectFacts         = api.ProjectFacts
	Store                = api.Store
	Principal            = api.Principal
	Project              = api.Project
	Folder               = api.Folder
	AssetLink            = api.AssetLink
	CanvasLink           = api.CanvasLink
	LinkCanvasRequest    = api.LinkCanvasRequest
	CanvasSummary        = api.CanvasSummary
	CanvasCatalog        = api.CanvasCatalog
	HistoryEntry         = api.HistoryEntry
	HistoryNote          = api.HistoryNote
	CreateProjectRequest = api.CreateProjectRequest
	CreateProjectResult  = api.CreateProjectResult
	ListQuery            = api.ListQuery
	ProjectPage          = api.ProjectPage
	ProjectDetail        = api.ProjectDetail
	CreateFolderRequest  = api.CreateFolderRequest
	LinkAssetRequest     = api.LinkAssetRequest
	WriteIntent          = api.WriteIntent
	WriteLease           = api.WriteLease
	WriteReceipt         = api.WriteReceipt
	AssetReference       = api.AssetReference
	SourceOccupancy      = api.SourceOccupancy
	OccupancyReport      = api.OccupancyReport
	AdminSummary         = api.AdminSummary
	Occupancy            = api.Occupancy
	AssetCatalog         = api.AssetCatalog
	AssetReferences      = api.AssetReferences
	AccessGate           = api.AccessGate
	AuditSink            = api.AuditSink
)
