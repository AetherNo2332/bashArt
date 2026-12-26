import type {
  AssetsAdapter,
  AssetsAssetFolder,
  AssetsFolderFilter,
  AssetsFolderPage,
  AssetsResource,
  AssetsResourceFilter,
  AssetsResourcePage,
  AssetsResourceScope,
  AssetsRestoreResult,
  AssetsTrashResult,
  AssetsDeleteResult,
} from '@/capabilities/assets'
import type { StorageQuotaUserReadPort } from '@/capabilities/storage-quota'
import { ASSET_KINDS } from '@/features/assets'
import type {
  AssetCapabilityFlags,
  AssetFilter,
  AssetFolderPage,
  AssetFolderQuery,
  AssetItem,
  AssetKind,
  AssetPage,
  AssetScope,
  AssetsPorts,
  DeleteResult,
  QuotaStatus,
  ResourceOutcome,
  RestoreResult,
  TrashResult,
} from '@/features/assets'

/**
 * assets 能力包 → assets 域端口翻译（装配层）。
 *
 * 已接通真实轴（对齐后端 handler）：
 * - `quota.status` ← storage-quota 能力包 `GET /storage-quota/status`（配额 / 账本轴已迁出 assets）；
 * - `catalog.list` ← `GET /assets/resources`（活跃）/ `GET /assets/trash`（回收站，`filter.trashed`）；
 * - `catalog.folders` ← `GET /assets/catalog/folders`；
 * - `deletion.trash / restore / purge` ← `POST /assets/resources/{trash,restore}`、
 *   `DELETE /assets/resources/purge`（逐 ID 分类结果原样映射，不压成 boolean）；
 * - `scope.bind / unbind` ← `POST|DELETE /assets/resources/{id}/scopes`；
 * - `access.resolve` ← `GET /assets/resolve?resource_id=&mode=file`；
 * - `ingest.reserve` ← `POST /assets/uploads/reserve`。
 *
 * 诚实不可用 / 降级（不伪造成功）：
 * - `ingest.uploadChunk / complete / registerDirect`：域端口不携带文件字节、也不产完整 `AssetItem`，
 *   沿用 fallback 拒绝；`capabilities.upload=false`，批量上传入口保持禁用；
 * - `probe`：域端口按 `uploadKey` 提交，后端 `POST /assets/probe` 只接收原始媒体字节且无按 key
 *   读回本人字节的端点，无法忠实映射 → `probe: null`、`capabilities.probe=false`；
 * - `ark` / `external`：后端无对应能力包，保持 `fallback`（null）；
 * - `capabilities.edit=false`：后端无资源元数据（name/tags/note 等）写端点，新建 / 编辑不放开；
 * - `capabilities.folderFilter=false`：后端 `Resource` 无 `folder_id` / 名称等目录归属字段，
 *   `folderId` 只能诚实为 null；文件夹列表真实展示但不可当作资源筛选条件；
 * - `capabilities.folderManage=false`：目录只有 CreateFolder / ListFolders，无重命名 / 移动 / 删除端点；
 * - `capabilities.fileOps=false`：复制 / 下载 / 移动 / 导入导出没有对应后端动作。
 *
 * `Resource` 缺的展示字段（name / category / tags / folderId / source / note / arkAssetId /
 * updatedAt）一律用域类型的诚实空值（''、[]、null、0），不拿 ID、objectKey 或假名称顶替；
 * 文件夹的 `count` 无读模型字段，保持 null。
 */

export type AssetsCapability = Pick<
  AssetsAdapter,
  | 'resolve'
  | 'reserve'
  | 'listOwnResources'
  | 'listTrash'
  | 'trash'
  | 'restore'
  | 'purge'
  | 'listFolders'
  | 'bindScope'
  | 'unbindScope'
>

export interface AssetsCapabilityOptions {
  /**
   * 当前账号 scope（profile.user_id）。缺省沿用 fallback 的 accountScope；
   * route-modules 可用 identity profile 注入，账号切换时重建 ports 触发重拉与旧结果丢弃。
   */
  accountScope?: string
}

/** 已接通能力轴标记：仅 library / lifecycle 为 true，其余 UI 动作保持诚实禁用。 */
const WIRED_CAPABILITIES: AssetCapabilityFlags = {
  library: true,
  lifecycle: true,
  folderFilter: false,
  folderManage: false,
  upload: false,
  edit: false,
  fileOps: false,
  probe: false,
}

/** 后端零值时间（Go `time.Time{}`）与空串都视为“未设置”。 */
function parseTimestamp(value: string | undefined | null): number | null {
  if (value === undefined || value === null) return null
  const text = value.trim()
  if (text === '' || text.startsWith('0001-01-01')) return null
  const parsed = Date.parse(text)
  return Number.isFinite(parsed) ? parsed : null
}

const KNOWN_ASSET_KINDS: ReadonlySet<string> = new Set(ASSET_KINDS)

/**
 * `Resource.Kind`（后端默认 `file`，其余可为 image/video/audio/text/model/entity 等）→ 域 kind。
 * 已声明类型原样保留；未知值归 `file`（后端自己的兜底档），不伪造成 image/video。
 */
function toAssetKind(raw: string): AssetKind {
  const normalized = raw.trim().toLowerCase()
  return KNOWN_ASSET_KINDS.has(normalized) ? (normalized as AssetKind) : 'file'
}

/** `Resource` → 域 `AssetItem`（只映射真实字段，缺失字段一律诚实空值）。 */
function toAssetItem(resource: AssetsResource, trashedListing: boolean): AssetItem {
  const createdAt = parseTimestamp(resource.created_at) ?? 0
  const trashedAt = parseTimestamp(resource.trashed_at)
  const codec = [resource.video_codec, resource.audio_codec]
    .map((value) => (typeof value === 'string' ? value.trim() : ''))
    .filter((value) => value !== '')
    .join(' / ')
  return {
    id: resource.id,
    ref: { resourceId: resource.id, version: null },
    kind: toAssetKind(resource.kind),
    // 后端 Resource 没有这些元数据字段；给域类型诚实空值，不拿 ID / objectKey 冒充名称。
    name: '',
    category: '',
    tags: [],
    folderId: null,
    source: '',
    note: '',
    arkAssetId: null,
    status: trashedListing || trashedAt !== null ? 'trash' : 'active',
    facts: {
      width: resource.width > 0 ? resource.width : null,
      height: resource.height > 0 ? resource.height : null,
      durationMillis: resource.duration_millis > 0 ? resource.duration_millis : null,
      sizeBytes: typeof resource.stored_bytes === 'number' ? resource.stored_bytes : null,
      container: resource.container.trim() !== '' ? resource.container : null,
      codec: codec !== '' ? codec : null,
    },
    createdAt,
    // 后端无 updated_at；未知为 0。
    updatedAt: 0,
    trashedAt,
    deletionPending: resource.deletion_pending === true,
    deletionError: typeof resource.deletion_error === 'string' ? resource.deletion_error : '',
  }
}

function toAssetPage(page: AssetsResourcePage, trashedListing: boolean): AssetPage {
  const items = Array.isArray(page.items) ? page.items : []
  return {
    items: items.map((resource) => toAssetItem(resource, trashedListing)),
    total: typeof page.total === 'number' ? page.total : items.length,
    page: typeof page.page === 'number' ? page.page : 1,
    pageSize: typeof page.page_size === 'number' ? page.page_size : 20,
  }
}

/** 目录文件夹 → 域 `AssetFolder`；后端不返回素材计数，`count` 诚实为 null。 */
function toAssetFolder(folder: AssetsAssetFolder): AssetFolderPage['items'][number] {
  return {
    id: folder.id,
    name: folder.name,
    parentId: folder.parent_id === '' ? null : folder.parent_id,
    count: null,
  }
}

function toAssetFolderPage(page: AssetsFolderPage): AssetFolderPage {
  const items = Array.isArray(page.items) ? page.items : []
  return {
    items: items.map(toAssetFolder),
    total: typeof page.total === 'number' ? page.total : items.length,
    page: typeof page.page === 'number' ? page.page : 1,
    pageSize: typeof page.page_size === 'number' ? page.page_size : 20,
  }
}

function toResourcesOutcome(outcome: { resource_id: string; outcome: string; reason: string }): ResourceOutcome {
  return { resourceId: outcome.resource_id, outcome: outcome.outcome, reason: outcome.reason }
}

function toTrashResult(result: AssetsTrashResult): TrashResult {
  return {
    trashed: result.trashed ?? [],
    failed: result.failed ?? [],
    referenced: result.referenced ?? [],
    notFound: result.not_found ?? [],
    outcomes: (result.outcomes ?? []).map(toResourcesOutcome),
  }
}

function toRestoreResult(result: AssetsRestoreResult): RestoreResult {
  return {
    restored: result.restored ?? [],
    failed: result.failed ?? [],
    notFound: result.not_found ?? [],
    outcomes: (result.outcomes ?? []).map(toResourcesOutcome),
  }
}

function toDeleteResult(result: AssetsDeleteResult): DeleteResult {
  return {
    deleted: result.deleted ?? [],
    failed: result.failed ?? [],
    referenced: result.referenced ?? [],
    notFound: result.not_found ?? [],
    outcomes: (result.outcomes ?? []).map(toResourcesOutcome),
  }
}

/**
 * 域过滤 → 后端 query。
 * 只下发后端真实解析的字段；`category` / `folderId` 没有对应后端字段（本地收窄），
 * `trashed` 由调用方选择 `/assets/resources` vs `/assets/trash` 表达。
 */
function toResourceFilter(filter: AssetFilter): AssetsResourceFilter {
  const query: AssetsResourceFilter = {
    sort: filter.sort,
    page: filter.page,
    page_size: filter.pageSize,
  }
  const keyword = filter.keyword.trim()
  if (keyword !== '') query.keyword = keyword
  if (filter.kind !== null) query.kind = filter.kind
  if (filter.projectId !== null && filter.projectId.trim() !== '') {
    query.project_id = filter.projectId.trim()
  }
  if (filter.canvasId !== null && filter.canvasId.trim() !== '') {
    query.canvas_id = filter.canvasId.trim()
  }
  if (filter.scope !== null && filter.scope.type.trim() !== '' && filter.scope.id.trim() !== '') {
    query.scope_type = filter.scope.type.trim()
    query.scope_id = filter.scope.id.trim()
  }
  return query
}

function toFolderFilter(query?: AssetFolderQuery): AssetsFolderFilter | undefined {
  if (query === undefined) return undefined
  const result: AssetsFolderFilter = {}
  if (query.parentId !== undefined && query.parentId !== null && query.parentId !== '') {
    result.parent_id = query.parentId
  }
  if (query.root !== undefined) result.root = query.root
  const keyword = query.keyword?.trim()
  if (keyword !== undefined && keyword !== '') result.keyword = keyword
  if (query.sort !== undefined) result.sort = query.sort
  if (query.page !== undefined) result.page = query.page
  if (query.pageSize !== undefined) result.page_size = query.pageSize
  return result
}

function toScope(scope: AssetScope): AssetsResourceScope {
  return { Type: scope.type, ID: scope.id }
}

function fromScope(scope: AssetsResourceScope): AssetScope {
  return { type: scope.Type, id: scope.ID }
}

/** storage-quota 读模型 → 域配额投影；有效额度映射为域口径的 grantedBytes。 */
function toQuotaStatus(quota: Awaited<ReturnType<StorageQuotaUserReadPort['status']>>): QuotaStatus {
  return {
    known: true,
    usedBytes: quota.usedBytes,
    grantedBytes: quota.effectiveBytes,
    reservedBytes: quota.reservedBytes,
    dailyUsedBytes: quota.dailyUsedBytes,
    dailyBudgetBytes: quota.dailyBudgetBytes,
    overLimit: quota.overLimit,
    graceExpired: quota.graceExpired,
  }
}

export function createAssetsCapabilityPorts(
  assets: AssetsCapability,
  quota: StorageQuotaUserReadPort,
  fallback: AssetsPorts,
  options?: AssetsCapabilityOptions,
): AssetsPorts {
  const accountScope = options?.accountScope ?? fallback.accountScope
  return {
    ...fallback,
    available: true,
    accountScope,
    capabilities: WIRED_CAPABILITIES,
    catalog: {
      async list(filter, signal) {
        const query = toResourceFilter(filter)
        const page = filter.trashed
          ? await assets.listTrash(query, signal)
          : await assets.listOwnResources(query, signal)
        return toAssetPage(page, filter.trashed)
      },
      async folders(query, signal) {
        const filter = toFolderFilter(query)
        const page = filter === undefined ? await assets.listFolders(undefined, signal) : await assets.listFolders(filter, signal)
        return toAssetFolderPage(page)
      },
    },
    quota: {
      async status(signal) {
        return toQuotaStatus(await quota.status(signal))
      },
    },
    access: {
      async resolve(ref, signal) {
        if (ref.resourceId === '') {
          throw new Error('assets access.resolve requires a non-empty resourceId')
        }
        const resolved = await assets.resolve(ref.resourceId, 'file', signal)
        // legacy 直链兜底 `ExpiresAt === null`（无有效期 / 永久）原样保留 null；合法时间串按
        // `Date.parse` 取有限 ms；非法 / 空串 / 零值时间串 fail-safe 归 null。不保留旧的
        // 零值时间 → 0 哨兵语义，也不把 null 转成 0 / 负 epoch。
        const expiresAt = resolved.expires_at === null ? null : parseTimestamp(resolved.expires_at)
        return { url: resolved.url, expiresAt }
      },
    },
    ingest: {
      ...fallback.ingest,
      async reserve(req, signal) {
        const reservation = await assets.reserve(
          { upload_key: req.uploadKey, total_size: req.sizeBytes },
          signal,
        )
        return { uploadKey: reservation.upload_key, sizeBytes: reservation.size }
      },
    },
    deletion: {
      async trash(ids, signal) {
        return toTrashResult(await assets.trash(ids, signal))
      },
      async restore(ids, signal) {
        return toRestoreResult(await assets.restore(ids, signal))
      },
      async purge(ids, signal) {
        return toDeleteResult(await assets.purge(ids, signal))
      },
    },
    scope: {
      async bind(resourceId, scope, signal) {
        return fromScope(await assets.bindScope(resourceId, toScope(scope), signal))
      },
      async unbind(resourceId, scope, signal) {
        await assets.unbindScope(resourceId, toScope(scope), signal)
      },
    },
    // probe 按 uploadKey 无法用现有原始字节合同忠实映射：保持诚实不可用。
    probe: null,
    ark: fallback.ark,
    external: fallback.external,
  }
}
