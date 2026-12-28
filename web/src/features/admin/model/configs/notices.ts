import type { AdminNavConfig } from '../types'
import { COL_ENDS_AT, COL_ID, COL_KIND, COL_LINK, COL_LOCATION, COL_NOTICE_TYPE, COL_OBJECT_KEY, COL_SIZE, COL_SORT_ORDER, COL_SPEC, COL_STARTS_AT, COL_STATUS, COL_TIME, COL_TITLE, COL_USER } from './columns'

/** G 组（公告 / 资源 / 记忆）：公告、横幅、经验、资源、用户存储。 */

export const NOTICES_CONFIGS: readonly AdminNavConfig[] = [
  // ── G 公告 / 资源 / 记忆 ──────────────────────────────────────────────────
  {
    id: 'announcements',
    group: 'G',
    route: '/admin/announcements',
    titleKey: 'admin.config.announcements.title',
    descriptionKey: 'admin.config.announcements.description',
    kind: 'list',
    port: 'listAnnouncements',
    columns: [COL_TITLE, COL_STATUS, COL_TIME],
    defaultPageSize: 20,
    filters: [
      {
        key: 'keyword',
        labelKey: 'admin.column.keyword',
        kind: 'text',
        paramKey: 'keyword',
        placeholderKey: 'admin.logs.filter.keywordPlaceholder',
      },
      {
        key: 'status',
        labelKey: 'admin.column.status',
        kind: 'select',
        paramKey: 'status',
        options: [
          { value: 'active', labelKey: 'admin.status.active' },
          { value: 'closed', labelKey: 'admin.status.closed' },
        ],
      },
    ],
    actions: [
      { key: 'new', labelKey: 'admin.common.new', variant: 'default', intent: 'createAnnouncement' },
    ],
    rowActions: [
      { key: 'edit', labelKey: 'admin.common.edit', variant: 'outline', intent: 'editAnnouncement' },
      {
        key: 'close',
        labelKey: 'admin.common.close',
        variant: 'outline',
        intent: 'closeAnnouncement',
        hideWhenStatus: 'closed',
      },
    ],
  },
  {
    id: 'banner-announcements',
    group: 'G',
    route: '/admin/banner-announcements',
    titleKey: 'admin.config.banner-announcements.title',
    descriptionKey: 'admin.config.banner-announcements.description',
    kind: 'list',
    port: 'listBannerAnnouncements',
    columns: [COL_NOTICE_TYPE, COL_TITLE, COL_LINK, COL_SORT_ORDER, COL_STARTS_AT, COL_ENDS_AT, COL_STATUS, COL_TIME],
    defaultPageSize: 20,
    filters: [
      {
        key: 'keyword',
        labelKey: 'admin.column.keyword',
        kind: 'text',
        paramKey: 'keyword',
        placeholderKey: 'admin.logs.filter.keywordPlaceholder',
      },
      {
        key: 'status',
        labelKey: 'admin.column.status',
        kind: 'select',
        paramKey: 'status',
        options: [
          { value: 'active', labelKey: 'admin.status.active' },
          { value: 'inactive', labelKey: 'admin.status.inactive' },
        ],
      },
    ],
    actions: [
      { key: 'new', labelKey: 'admin.common.new', variant: 'default', intent: 'createBanner' },
    ],
    rowActions: [
      { key: 'edit', labelKey: 'admin.common.edit', variant: 'outline', intent: 'editBanner' },
      {
        key: 'delete',
        labelKey: 'admin.common.delete',
        variant: 'danger',
        intent: 'deleteBanner',
      },
    ],
  },
  {
    id: 'agent-lessons',
    group: 'G',
    route: '/admin/agent-lessons',
    titleKey: 'admin.config.agent-lessons.title',
    descriptionKey: 'admin.config.agent-lessons.description',
    kind: 'list',
    gap: 'B-06',
    gapLabelKey: 'admin.gap.B-06',
    port: 'listAgentLessons',
    columns: [COL_USER, COL_TITLE, COL_TIME],
  },
  {
    id: 'resources',
    group: 'G',
    route: '/admin/resources',
    titleKey: 'admin.config.resources.title',
    descriptionKey: 'admin.config.resources.description',
    kind: 'list',
    port: 'listStorageResources',
    // 列键与端口投影出的 AdminRow 键一一对应（id / objectKey / user / kind / spec 派生 / status /
    // provider / bucket / mimeType / storageLocation / size / time）。
    columns: [
      COL_ID,
      COL_OBJECT_KEY,
      COL_USER,
      COL_KIND,
      COL_SPEC,
      COL_STATUS,
      { key: 'provider', labelKey: 'admin.column.provider' },
      { key: 'bucket', labelKey: 'admin.column.bucket' },
      { key: 'mimeType', labelKey: 'admin.column.mimeType' },
      COL_LOCATION,
      COL_SIZE,
      COL_TIME,
    ],
    // 端口已接 `deleteStorageResources`；行选择 / 全选 / 半选 / 二次确认与
    // deleted / failed / referenced 仲裁摘要在 `storage-resources-panel` 内完成，
    // 动作 intent 供声明驱动动作框架识别；未选择时按钮保持禁用，不造假删除链路。
    actions: [
      { key: 'delete', labelKey: 'admin.common.delete', variant: 'danger', intent: 'deleteStorageResources' },
    ],
  },
  {
    id: 'user-storage',
    group: 'G',
    route: '/admin/user-storage',
    titleKey: 'admin.config.user-storage.title',
    descriptionKey: 'admin.config.user-storage.description',
    kind: 'list',
    port: 'getUserStorageOverview',
    // 面板独立挂载：按用户 ID 查用量 / 额度账本，发放与撤销在 `user-storage-panel` 内完成；
    // 行选择 / 二次确认 / 分类化失败均收敛在面板与 hook，不在这里声明通用列表列。
  },
]
