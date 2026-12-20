/**
 * workbench 能力包对外合同（对齐 `backend/modules/workbench/surface/http`）。
 * 挂载在 `/api/workbench/*`。
 */

export interface WorkbenchToolDTO {
  id: string
  kind: string
  category_id?: string
  name: string
  subtitle?: string
  description?: string
  icon_resource_id?: string
  cover_resource_id?: string
  sort_order: number
  capability_json: string
  guide_json?: string
  enabled: boolean
  version: number
  created_by?: string
  updated_by?: string
  created_at: string
  updated_at: string
}

export interface WorkbenchPresetDTO {
  id: string
  tool_id: string
  name: string
  summary?: string
  prompt_template?: string
  default_params_json?: string
  sort_order: number
  enabled: boolean
  version: number
  created_by?: string
  updated_by?: string
  created_at: string
  updated_at: string
}

export interface WorkbenchReferenceInput {
  resource_id: string
  kind: string
  role?: string
  slot_key?: string
}

export interface WorkbenchTaskRequest {
  kind: string
  tool_id?: string
  preset_id?: string
  prompt: string
  model: string
  operation?: string
  resolution?: string
  width?: number
  height?: number
  parameters?: Record<string, unknown>
  references?: WorkbenchReferenceInput[]
  batch?: { id: string; index: number; count: number }
  idempotency_key?: string
  client_id?: string
  operation_id?: string
  max_charge_microcredits?: number
}

export interface WorkbenchTaskReceipt {
  task_id: string
  submission_id: string
  replayed: boolean
}

export interface WorkbenchSubmissionDTO {
  id: string
  user_id: string
  batch_id?: string
  batch_index: number
  batch_count: number
  task_id: string
  tool_id?: string
  preset_id?: string
  request_hash: string
  created_at: string
}

export interface WorkbenchTaskItemDTO {
  submission: WorkbenchSubmissionDTO
  task: unknown
}

export interface WorkbenchTaskListResponse {
  items: WorkbenchTaskItemDTO[]
  total: number
}

export type WorkbenchErrorCode =
  | 'unauthenticated'
  | 'invalid'
  | 'denied'
  | 'not_found'
  | 'conflict'
  | 'disabled'
  | 'unavailable'
  | 'aborted'
  | 'network'
  | 'unknown'

export interface WorkbenchError {
  kind: WorkbenchErrorCode
  status: number
  code: string
  message: string
}
