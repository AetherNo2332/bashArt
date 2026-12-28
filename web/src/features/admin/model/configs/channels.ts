import type { AdminNavConfig } from '../types'
import { COL_NAME, COL_PROTOCOL, COL_STATUS, COL_TIME } from './columns'

/** B 组（渠道 / 模型）：渠道单入口工作区。 */

export const CHANNELS_CONFIGS: readonly AdminNavConfig[] = [
  // ── B 渠道 / 模型 ──────────────────────────────────────────────────────────
  {
    id: 'channels',
    group: 'B',
    route: '/admin/channels',
    titleKey: 'admin.config.channels.title',
    descriptionKey: 'admin.config.channels.description',
    kind: 'list',
    port: 'listChannels',
    columns: [COL_NAME, COL_PROTOCOL, COL_STATUS, COL_TIME],
    rowActions: [
      { key: 'moveUp', labelKey: 'admin.action.moveUp', variant: 'ghost', intent: 'reorderChannelUp' },
      { key: 'moveDown', labelKey: 'admin.action.moveDown', variant: 'ghost', intent: 'reorderChannelDown' },
      { key: 'fetchUpstream', labelKey: 'admin.action.fetchUpstream', variant: 'outline', intent: 'fetchUpstream' },
      { key: 'edit', labelKey: 'admin.common.edit', variant: 'outline', intent: 'editChannel' },
      { key: 'delete', labelKey: 'admin.common.delete', variant: 'danger', intent: 'deleteChannel' },
    ],
    // 新建 / 编辑 / 删除已接通；配置文件导入 / 导出已接通（导出 JSON、导入兼容格式）。
    actions: [
      { key: 'new', labelKey: 'admin.common.new', variant: 'default', intent: 'createChannel' },
      { key: 'export', labelKey: 'admin.action.export', variant: 'ghost', intent: 'exportChannelsConfig' },
      { key: 'import', labelKey: 'admin.action.import', variant: 'ghost', intent: 'importChannelsConfig' },
    ],
  },
]
