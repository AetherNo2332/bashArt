import type { AdminNavConfig } from '../types'
import { COL_CHANNEL, COL_KIND, COL_MODEL, COL_STATUS, COL_TIME, COL_USER } from './columns'

/** H 组（分析看板）：总览 / 日志 / 系统性能三条独立路由。 */

export const ANALYTICS_CONFIGS: readonly AdminNavConfig[] = [
  // ── H 分析看板 ────────────────────────────────────────────────────────────
  {
    id: 'overview',
    group: 'H',
    route: '/admin',
    titleKey: 'admin.config.overview.title',
    descriptionKey: 'admin.config.overview.description',
    kind: 'overview',
    port: 'getAnalyticsOverview',
  },
  {
    id: 'logs',
    group: 'H',
    route: '/admin/logs',
    titleKey: 'admin.config.logs.title',
    descriptionKey: 'admin.config.logs.description',
    kind: 'logs',
    port: 'listAnalyticsLogs',
    columns: [COL_TIME, COL_MODEL, COL_USER, COL_CHANNEL, COL_KIND, COL_STATUS],
  },
  {
    id: 'system-performance',
    group: 'H',
    route: '/admin/system-performance',
    titleKey: 'admin.config.system-performance.title',
    descriptionKey: 'admin.config.system-performance.description',
    // 系统性能（observability 能力包）：只读快照（进程 / 装配摘要 / 数据库连接池 / Redis），
    // 独立路由与面板承载；后端没有写端点与缓存清理端点，故不声明字段与动作。
    kind: 'system-performance',
    port: 'getSystemPerformance',
  },
]
