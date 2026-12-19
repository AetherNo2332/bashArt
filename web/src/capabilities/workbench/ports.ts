import type {
  WorkbenchPresetDTO,
  WorkbenchTaskListResponse,
  WorkbenchTaskReceipt,
  WorkbenchTaskRequest,
  WorkbenchToolDTO,
} from './contracts'

export interface WorkbenchCatalogApiPort {
  listTools(signal?: AbortSignal): Promise<WorkbenchToolDTO[]>
  listPresets(toolId: string, signal?: AbortSignal): Promise<WorkbenchPresetDTO[]>
}

export interface WorkbenchTaskApiPort {
  submitTask(req: WorkbenchTaskRequest, signal?: AbortSignal): Promise<WorkbenchTaskReceipt>
  listTasks(
    params?: { limit?: number; offset?: number },
    signal?: AbortSignal,
  ): Promise<WorkbenchTaskListResponse>
}

export interface WorkbenchAdminApiPort {
  createTool(tool: WorkbenchToolDTO, signal?: AbortSignal): Promise<WorkbenchToolDTO>
  updateTool(id: string, tool: WorkbenchToolDTO, signal?: AbortSignal): Promise<WorkbenchToolDTO>
  deleteTool(id: string, signal?: AbortSignal): Promise<{ status: string }>
  createPreset(preset: WorkbenchPresetDTO, signal?: AbortSignal): Promise<WorkbenchPresetDTO>
  updatePreset(
    id: string,
    preset: WorkbenchPresetDTO,
    signal?: AbortSignal,
  ): Promise<WorkbenchPresetDTO>
  deletePreset(id: string, signal?: AbortSignal): Promise<{ status: string }>
}
