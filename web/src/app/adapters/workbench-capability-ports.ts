import type { LogicalModelAdapter } from '@/capabilities/logicalmodel'
import type { WorkbenchAdapter, WorkbenchError } from '@/capabilities/workbench'
import type {
  WorkbenchBatchItem,
  WorkbenchBatchStatus,
  WorkbenchCatalogPort,
  WorkbenchDraft,
  WorkbenchFailure,
  WorkbenchFailureReason,
  WorkbenchGenerationPort,
  WorkbenchKind,
  WorkbenchPromptPreset,
  WorkbenchScene,
} from '@/features/workbench'

/**
 * workbench / logicalmodel 能力包 → workbench 域端口翻译（装配层）。
 *
 * 已接通真实后端轴：
 * - `catalog.listCategories` / `listScenes` ← `GET /api/workbench/tools`；
 * - `catalog.listPresets` ← `GET /api/workbench/tools/{id}/presets`；
 * - `catalog.listModels` ← 公共目录 `GET /api/models`（不经管理员端点）；
 * - `generation.submit` ← `POST /api/workbench/tasks`；
 * - `generation.listBatches` ← `GET /api/workbench/tasks`。
 *
 * 后端缺口（返回 honest empty / unavailable，不伪造成功）：
 * - `catalog.listSpecs`：能力规格 JSON 结构需独立解析器，暂返回空数组；
 * - `generation.retry` / `cancel`：workbench HTTP 面无 retry / cancel 端点；
 * - `assets` / `quote` / `output` / `reference` / `navigation` 仍按 undefined 处理。
 */

function isWorkbenchError(value: unknown): value is WorkbenchError {
  return (
    typeof value === 'object' &&
    value !== null &&
    typeof (value as WorkbenchError).kind === 'string' &&
    typeof (value as WorkbenchError).status === 'number'
  )
}

function mapFailure(error: unknown): WorkbenchFailure {
  if (isWorkbenchError(error)) {
    let reason: WorkbenchFailureReason = 'unknown'
    if (error.kind === 'invalid') reason = 'validation'
    else if (error.kind === 'conflict') reason = 'conflict'
    else if (error.kind === 'not_found') reason = 'not_found'
    else if (error.kind === 'unavailable' || error.kind === 'disabled') reason = 'unavailable'
    return { reason, message: error.message || null }
  }
  return { reason: 'unknown', message: error instanceof Error ? error.message : String(error) }
}

function mapBatchStatus(task: unknown): WorkbenchBatchStatus {
  if (task !== null && typeof task === 'object' && 'status' in task) {
    const raw = String((task as { status?: unknown }).status ?? '').toLowerCase()
    if (raw === 'queued' || raw === 'pending') return 'queued'
    if (raw === 'running' || raw === 'in_progress') return 'running'
    if (raw === 'succeeded' || raw === 'completed') return 'succeeded'
    if (raw === 'cancelled' || raw === 'canceled') return 'cancelled'
    if (raw === 'failed' || raw === 'error') return 'failed'
  }
  return 'queued'
}

export interface WorkbenchCapabilityPorts {
  catalog: WorkbenchCatalogPort
  generation: WorkbenchGenerationPort
}

export function createWorkbenchCapabilityPorts(
  workbench: Pick<WorkbenchAdapter, 'listTools' | 'listPresets' | 'submitTask' | 'listTasks'>,
  models: Pick<LogicalModelAdapter, 'listCatalog'>,
): WorkbenchCapabilityPorts {
  const catalog: WorkbenchCatalogPort = {
    async listCategories(signal) {
      const tools = await workbench.listTools(signal)
      const seen = new Set<string>()
      const categories: Array<{ id: string; title: string }> = []
      for (const tool of tools) {
        if (!tool.enabled) continue
        const id = tool.category_id?.trim() || 'general'
        if (seen.has(id)) continue
        seen.add(id)
        categories.push({ id, title: id })
      }
      return categories
    },
    async listScenes(signal): Promise<WorkbenchScene[]> {
      const tools = await workbench.listTools(signal)
      return tools
        .filter((tool) => tool.enabled)
        .map((tool) => ({
          id: tool.id,
          title: tool.name,
          categoryId: tool.category_id?.trim() || 'general',
          description: tool.subtitle ?? tool.description ?? '',
        }))
    },
    async listModels(kind: WorkbenchKind, signal) {
      const list = await models.listCatalog(signal)
      return list
        .filter((item) => item.enabled && item.capability === kind)
        .map((item) => ({ id: item.code, label: item.name || item.code, kind }))
    },
    listSpecs: async () => [],
    async listPresets(kind: WorkbenchKind, signal): Promise<WorkbenchPromptPreset[]> {
      const tools = await workbench.listTools(signal)
      const matching = tools.filter((tool) => tool.enabled && tool.kind === kind)
      const results = await Promise.all(matching.map((tool) => workbench.listPresets(tool.id, signal)))
      return results.flat().map((preset) => ({
        id: preset.id,
        title: preset.name,
        category: preset.tool_id,
      }))
    },
  }

  const generation: WorkbenchGenerationPort = {
    async submit(draft: WorkbenchDraft, signal) {
      if (!draft.modelId) {
        return { ok: false, failure: { reason: 'validation', message: 'model is required' } }
      }
      try {
        const references = draft.slots.flatMap((slot) =>
          slot.refs.map((ref) => ({
            resource_id: ref.resourceId,
            kind: slot.kind === 'reference' ? 'image' : 'frame',
            slot_key: slot.kind,
          })),
        )
        const receipt = await workbench.submitTask(
          {
            kind: draft.kind,
            ...(draft.sceneId ? { tool_id: draft.sceneId } : {}),
            prompt: draft.prompt,
            model: draft.modelId,
            ...(draft.specId ? { resolution: draft.specId } : {}),
            ...(references.length > 0 ? { references } : {}),
            batch: { id: receiptBatchId(), index: 0, count: draft.count },
            idempotency_key: crypto.randomUUID(),
          },
          signal,
        )
        const batch: WorkbenchBatchItem = {
          id: receipt.submission_id,
          status: 'queued',
          createdAt: Date.now(),
          prompt: draft.prompt,
          modelId: draft.modelId,
          specId: draft.specId ?? '',
          count: draft.count,
          outputs: [],
        }
        return { ok: true, batch }
      } catch (error) {
        return { ok: false, failure: mapFailure(error) }
      }
    },
    async listBatches(signal) {
      const response = await workbench.listTasks({ limit: 40, offset: 0 }, signal)
      return response.items.map((item) => ({
        id: item.submission.id,
        status: mapBatchStatus(item.task),
        createdAt: Date.parse(item.submission.created_at) || 0,
        prompt: '',
        modelId: '',
        specId: '',
        count: item.submission.batch_count || 1,
        outputs: [],
      }))
    },
    retry: async () => ({ ok: false, failure: { reason: 'unavailable', message: null } }),
    cancel: async () => ({ ok: false, failure: { reason: 'unavailable', message: null } }),
  }

  return { catalog, generation }
}

function receiptBatchId(): string {
  return crypto.randomUUID()
}
