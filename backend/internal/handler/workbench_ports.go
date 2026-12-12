package handler

import (
	"yingce/backend/internal/model"
	"yingce/backend/internal/task"
	"yingce/backend/internal/workbench"
)

type WorkbenchCatalogPort interface {
	PublicTools(string) ([]workbench.ToolView, error)
	AdminTools(*model.User, string) ([]workbench.ToolView, error)
	CreateTool(*model.User, workbench.ToolInput) (*workbench.ToolView, error)
	UpdateTool(*model.User, string, workbench.ToolInput) (*workbench.ToolView, error)
	SetToolEnabled(*model.User, string, bool) error
	CreatePreset(*model.User, workbench.PresetInput) (*workbench.PresetView, error)
	UpdatePreset(*model.User, string, workbench.PresetInput) (*workbench.PresetView, error)
	SetPresetEnabled(*model.User, string, bool) error
}

type WorkbenchTaskPort interface {
	CreateWorkbenchTask(string, workbench.TaskInput, string, string) (*model.Task, error)
	WorkbenchTasks(string, string, bool, int) ([]task.Summary, error)
}

type WorkbenchPorts struct {
	Catalog WorkbenchCatalogPort
	Tasks   WorkbenchTaskPort
	Runtime RuntimePolicyReader
}
