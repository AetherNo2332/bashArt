import type { AdminNavConfig } from '../types'
import { COL_CHANNELS, COL_DEVICE, COL_GROUP, COL_IS_DEFAULT, COL_NAME, COL_OVERRIDES, COL_RATE, COL_ROLE, COL_STATUS, COL_TIME, COL_USER, COL_USERS } from './columns'

/** A 组（用户 / 权限）：用户、分组、登录日志、反馈收件箱。 */

export const USERS_CONFIGS: readonly AdminNavConfig[] = [
  // ── A 用户 / 权限 ─────────────────────────────────────────────────────────
  {
    id: 'users',
    group: 'A',
    route: '/admin/users',
    titleKey: 'admin.config.users.title',
    descriptionKey: 'admin.config.users.description',
    kind: 'list',
    port: 'listUsers',
    columns: [COL_NAME, COL_ROLE, COL_STATUS, COL_GROUP, COL_TIME],
    actions: [
      { key: 'new', labelKey: 'admin.common.new', variant: 'default', disabled: false },
      { key: 'disable', labelKey: 'admin.action.disable', variant: 'danger', disabled: false },
      { key: 'bulkDisable', labelKey: 'admin.action.bulkDisable', variant: 'ghost', disabled: false },
    ],
  },
  {
    id: 'user-groups',
    group: 'A',
    route: '/admin/user-groups',
    titleKey: 'admin.config.user-groups.title',
    descriptionKey: 'admin.config.user-groups.description',
    kind: 'list',
    port: 'listUserGroups',
    columns: [COL_NAME, COL_RATE, COL_IS_DEFAULT, COL_OVERRIDES, COL_USERS, COL_CHANNELS],
    actions: [
      { key: 'new', labelKey: 'admin.common.new', variant: 'default', intent: 'createUserGroup' },
    ],
    rowActions: [
      { key: 'edit', labelKey: 'admin.common.edit', variant: 'outline', intent: 'editUserGroup' },
      { key: 'delete', labelKey: 'admin.common.delete', variant: 'danger', intent: 'deleteUserGroup' },
    ],
  },
  {
    id: 'login-logs',
    group: 'A',
    route: '/admin/login-logs',
    titleKey: 'admin.config.login-logs.title',
    descriptionKey: 'admin.config.login-logs.description',
    kind: 'list',
    port: 'listLoginLogs',
    columns: [COL_USER, COL_STATUS, COL_DEVICE, COL_TIME],
    defaultPageSize: 20,
    filters: [
      {
        key: 'actorUserId',
        labelKey: 'admin.column.user',
        kind: 'text',
        paramKey: 'actorUserId',
        placeholderKey: 'admin.users.searchPlaceholder',
      },
      {
        key: 'keyword',
        labelKey: 'admin.column.keyword',
        kind: 'text',
        paramKey: 'keyword',
        placeholderKey: 'admin.users.searchPlaceholder',
      },
      {
        key: 'ip',
        labelKey: 'admin.column.ip',
        kind: 'text',
        paramKey: 'ip',
        placeholderKey: 'admin.column.ip',
      },
    ],
  },
  {
    id: 'feedbacks',
    group: 'A',
    route: '/admin/feedbacks',
    titleKey: 'admin.config.feedbacks.title',
    descriptionKey: 'admin.config.feedbacks.description',
    // 反馈收件箱（feedback 能力包）：管理端分页读 + 行内处置（改状态 / 写备注），独立面板承载；
    // 筛选词表与列由面板与能力包投影派生，注册表只声明页面形态与取数端口。
    kind: 'feedback-inbox',
    port: 'listFeedbacks',
  },
]
