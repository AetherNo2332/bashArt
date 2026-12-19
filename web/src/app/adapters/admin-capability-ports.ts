import type { AffiliateAdminPort } from '@/capabilities/affiliate'
import type {
  AdminResource,
  AdminResourceFilter,
  AssetAdminPort,
} from '@/capabilities/assets'
import type {
  AnnouncementDTO,
  AnnouncementsAdminPort,
  AnnouncementsError,
  BannerDTO,
} from '@/capabilities/announcements'
import type {
  PolicySettingsAdminPort,
  PolicySettingsError,
} from '@/capabilities/policysettings'
import type {
  AdminDeleteSummary,
  AdminListPage,
  AdminPorts,
  AdminRow,
  AdminStorageResourceQuery,
  AdminWriteResult,
  AnnouncementWriteInput,
  BannerWriteInput,
} from '@/features/admin'

/**
 * 能力包 → admin 域端口翻译（装配层薄转发）。
 *
 * 只做 DTO ↔ 域形状映射，不重写后端规则：不判权限、不校验取值形状、不造默认值。
 * 本轮接通：
 * - `getPolicySetting` / `savePolicySetting` ← `/admin/settings`（storage.system / site_appearance）；
 * - `listStorageResources` / `deleteStorageResources` ← `/assets/admin/resources`；
 * - `listAffiliateCommissions` ← `/affiliate/admin/commissions`；
 * - `listAnnouncements` / `listBannerAnnouncements` ← `/admin/announcements`、`/admin/banner-announcements`。
 * 其余能力轴沿用 fallback（未接通回退，不伪造成功）。
 */

/** 表单草稿行键 ↔ 后端 site_appearance JSON 键（camelCase ↔ snake_case）。 */
const APPEARANCE_ROW_FIELDS = [
  ['brandName', 'brand_name'],
  ['brandSlug', 'brand_slug'],
  ['loginTitle', 'login_title'],
  ['loginDescription', 'login_description'],
  ['loginVideo', 'login_video'],
  ['loginPoster', 'login_poster'],
  ['seoTitle', 'seo_title'],
  ['seoDescription', 'seo_description'],
  ['footerCopyright', 'footer_copyright'],
  ['purchaseLink', 'purchase_link'],
] as const

function recordOrEmpty(value: unknown): Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {}
}

/** 后端设置值 → 表单草稿行（storage.system 既有形状）。 */
function storageToRow(setting: { value: unknown; revision: number }): AdminRow {
  const raw = recordOrEmpty(setting.value)
  return {
    bucket: typeof raw.bucket === 'string' ? raw.bucket : '',
    endpoint: typeof raw.endpoint === 'string' ? raw.endpoint : '',
    cdnBaseUrl: typeof raw.cdn_base_url === 'string' ? raw.cdn_base_url : '',
    revision: setting.revision,
  }
}

/** 表单草稿行 → 后端 storage.system 设置值；空可选字段不下发，bucket 由表单校验必填。 */
function rowToStorageValue(draft: AdminRow): Record<string, string> {
  const value: Record<string, string> = {}
  const bucket = typeof draft.bucket === 'string' ? draft.bucket.trim() : ''
  const endpoint = typeof draft.endpoint === 'string' ? draft.endpoint.trim() : ''
  const cdnBaseUrl = typeof draft.cdnBaseUrl === 'string' ? draft.cdnBaseUrl.trim() : ''
  if (bucket) value.bucket = bucket
  if (endpoint) value.endpoint = endpoint
  if (cdnBaseUrl) value.cdn_base_url = cdnBaseUrl
  return value
}

/** 后端 site_appearance JSON → 表单草稿行。 */
function appearanceToRow(value: unknown, revision: number): AdminRow {
  const raw = recordOrEmpty(value)
  const row: AdminRow = { revision }
  for (const [rowKey, wireKey] of APPEARANCE_ROW_FIELDS) {
    row[rowKey] = typeof raw[wireKey] === 'string' ? raw[wireKey] : ''
  }
  return row
}

/** 表单草稿行 → 后端 site_appearance 设置值；空可选字段不下发。 */
function rowToAppearanceValue(draft: AdminRow): Record<string, string> {
  const value: Record<string, string> = {}
  for (const [rowKey, wireKey] of APPEARANCE_ROW_FIELDS) {
    const v = typeof draft[rowKey] === 'string' ? (draft[rowKey] as string).trim() : ''
    if (v) value[wireKey] = v
  }
  return value
}

/** 管理面资源行 → AdminRow；列键与注册表声明一一对应。 */
function resourceToRow(item: AdminResource): AdminRow {
  return {
    id: item.ID,
    user: item.UserID,
    kind: item.Kind,
    storageLocation: item.StorageLocation,
    size: item.StoredBytes,
    time: item.CreatedAt,
  }
}

function toFilter(query?: AdminStorageResourceQuery): AdminResourceFilter | undefined {
  if (!query) return undefined
  return {
    user_id: query.userId,
    keyword: query.keyword,
    kind: query.kind,
    location: query.location,
    page: query.page,
    page_size: query.pageSize,
  }
}

function toFiniteNumber(value: number | string): number {
  const parsed = typeof value === 'number' ? value : Number(value)
  return Number.isFinite(parsed) ? parsed : 0
}

/** 公告 wire 行 → AdminRow；列键与编辑器预填字段一一对应。 */
function announcementToRow(item: AnnouncementDTO): AdminRow {
  return {
    id: item.id,
    title: item.title,
    status: item.status,
    time: item.published_at,
    level: item.level,
    pinned: item.pinned,
    content: item.content,
    imageResourceId: item.image_resource_id,
  }
}

/** 横幅 wire 行 → AdminRow；列键与编辑器预填字段一一对应。 */
function bannerToRow(item: BannerDTO): AdminRow {
  return {
    id: item.id,
    title: item.title,
    status: item.status,
    time: item.created_at,
    noticeType: item.notice_type,
    link: item.link,
    sortOrder: item.sort_order,
    startsAt: item.starts_at,
    endsAt: item.ends_at,
  }
}

/** admin 域公告写表单 → wire snake_case 载荷。 */
function announcementToWire(input: AnnouncementWriteInput) {
  return {
    title: input.title.trim(),
    content: input.content.trim(),
    image_resource_id: input.imageResourceId.trim(),
    level: input.level,
    pinned: input.pinned,
  }
}

/** admin 域横幅写表单 → wire snake_case 载荷。 */
function bannerToWire(input: BannerWriteInput) {
  return {
    title: input.title.trim(),
    title_runs: input.titleRuns.map((run) => ({
      text: run.text,
      font_size: 0,
      font_weight: '',
      font_family: '',
      color: '',
    })),
    notice_type: input.noticeType,
    link: input.link.trim(),
    status: input.status,
    sort_order: input.sortOrder,
    starts_at: input.startsAt,
    ends_at: input.endsAt,
  }
}

/** 能力包分类错误 → admin 域写结果；不解析字符串、不吞失败。 */
function announcementsErrorToResult(err: unknown): AdminWriteResult {
  const classified = err as Partial<AnnouncementsError>
  return {
    ok: false,
    kind: typeof classified.kind === 'string' ? classified.kind : 'unknown',
    message: typeof classified.message === 'string' ? classified.message : '',
  }
}

export function createAdminCapabilityPorts(
  policySettings: PolicySettingsAdminPort,
  assetsAdmin: AssetAdminPort,
  affiliate: Pick<AffiliateAdminPort, 'commissions'>,
  announcements: AnnouncementsAdminPort,
  fallback: AdminPorts,
): AdminPorts {
  return {
    ...fallback,

    async getPolicySetting(scope: string): Promise<AdminRow | null> {
      const setting = await policySettings.get(scope)
      if (setting === null) return null
      return scope === 'site_appearance'
        ? appearanceToRow(setting.value, setting.revision)
        : storageToRow(setting)
    },

    async savePolicySetting(
      scope: string,
      draft: AdminRow,
      expectedRevision?: number,
    ): Promise<AdminWriteResult> {
      try {
        const value = scope === 'site_appearance' ? rowToAppearanceValue(draft) : rowToStorageValue(draft)
        const stored = await policySettings.set(scope, value, expectedRevision)
        return { ok: true, key: stored.key, revision: stored.revision }
      } catch (err) {
        const classified = err as Partial<PolicySettingsError>
        return {
          ok: false,
          kind: typeof classified.kind === 'string' ? classified.kind : 'unknown',
          message: typeof classified.message === 'string' ? classified.message : '',
        }
      }
    },

    async listStorageResources(query?: AdminStorageResourceQuery) {
      const page = await assetsAdmin.listResources(toFilter(query))
      return { rows: page.items.map(resourceToRow), total: page.total, page: page.page }
    },

    async deleteStorageResources(ids: string[]): Promise<AdminDeleteSummary> {
      const result = await assetsAdmin.deleteResources(ids)
      return {
        deleted: result.Deleted,
        failed: result.Failed,
        referenced: result.Referenced,
      }
    },

    async listAffiliateCommissions(): Promise<AdminListPage<AdminRow> | null> {
      const result = await affiliate.commissions({ page: 1, page_size: 20 })
      const commissions = result.commissions ?? []
      const rows: AdminRow[] = commissions.map((record) => ({
        user: `${record.referrer_user_id} → ${record.referred_user_id}`,
        kind: record.reference_key,
        amount: toFiniteNumber(record.amount_microcredits),
        time: record.created_at,
      }))
      return { rows, total: result.total, page: result.page }
    },

    async listAnnouncements(): Promise<AdminListPage<AdminRow> | null> {
      const page = await announcements.listAnnouncements({ page: 1, page_size: 20 })
      return { rows: page.items.map(announcementToRow), total: page.total, page: page.page }
    },

    async listBannerAnnouncements(): Promise<AdminListPage<AdminRow> | null> {
      const page = await announcements.listBanners({ page: 1, page_size: 20 })
      return { rows: page.items.map(bannerToRow), total: page.total, page: page.page }
    },

    async createAnnouncement(input: AnnouncementWriteInput): Promise<AdminWriteResult> {
      try {
        const created = await announcements.createAnnouncement(announcementToWire(input))
        return { ok: true, key: created.id, revision: 0 }
      } catch (err) {
        return announcementsErrorToResult(err)
      }
    },

    async updateAnnouncement(id: string, input: AnnouncementWriteInput): Promise<AdminWriteResult> {
      try {
        const updated = await announcements.updateAnnouncement(id, announcementToWire(input))
        return { ok: true, key: updated.id, revision: 0 }
      } catch (err) {
        return announcementsErrorToResult(err)
      }
    },

    async closeAnnouncement(id: string): Promise<AdminWriteResult> {
      try {
        const closed = await announcements.closeAnnouncement(id)
        return { ok: true, key: closed.id, revision: 0 }
      } catch (err) {
        return announcementsErrorToResult(err)
      }
    },

    async createBanner(input: BannerWriteInput): Promise<AdminWriteResult> {
      try {
        const created = await announcements.createBanner(bannerToWire(input))
        return { ok: true, key: created.id, revision: 0 }
      } catch (err) {
        return announcementsErrorToResult(err)
      }
    },

    async updateBanner(id: string, input: BannerWriteInput): Promise<AdminWriteResult> {
      try {
        const updated = await announcements.updateBanner(id, bannerToWire(input))
        return { ok: true, key: updated.id, revision: 0 }
      } catch (err) {
        return announcementsErrorToResult(err)
      }
    },

    async deleteBanner(id: string): Promise<AdminWriteResult> {
      try {
        await announcements.deleteBanner(id)
        return { ok: true, key: id, revision: 0 }
      } catch (err) {
        return announcementsErrorToResult(err)
      }
    },
  }
}