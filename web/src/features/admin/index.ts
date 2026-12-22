/**
 * admin 域唯一对外门面：只再导出窄接口，不含实现。
 * 其他域 / 装配层只允许 `import ... from '@/features/admin'`。
 */

export { AdminPage } from './ui/admin-page'
export { AdminShell } from './ui/admin-shell'
export { createUnavailableAdminPorts } from './api/unavailable-ports'

export { ADMIN_CONFIGS } from './model/configs/registry'
export { GROUPS, GROUP_IDS } from './model/configs/groups'
export {
  resolveAdminRoute,
  configById,
  configsByGroup,
  matchRoute,
  routeTemplatesUnique,
  allGroupsKnown,
} from './model/route'

export type { AdminPorts } from './model/ports'
export type {
  AdminActionResult,
  AdminWriteResult,
  AdminStorageResourceQuery,
  AdminDeleteSummary,
  ProbeRow,
  UpstreamCandidateRow,
} from './model/ports'
export type { AdminConfigData } from './hooks/use-admin-data'
export type {
  AdminConfig,
  AdminRow,
  AdminListPage,
  AdminDataStatus,
  AdminUserQuery,
  AdminLoginLogQuery,
  AdminPaymentOrderQuery,
  AdminPaymentOrderResult,
  AdminPaymentOrderView,
  AdminPaymentReconcileReport,
  AdminPaymentReconcileResult,
  AdminPaymentReconciliationItemQuery,
  AdminPaymentReconciliationQuery,
  AdminFailure,
  AdminUserDraft,
  AdminUserGroupDraft,
  AdminUserUpdateDraft,
  AdminUserDetailView,
  AdminUserIdentityBinding,
  AdminBulkDisableResult,
  AnalyticsOverview,
  AnalyticsLogQuery,
  AnalyticsLogStats,
  GroupId,
  ConfigKind,
  ConfigField,
  ConfigColumn,
  ConfigAction,
  ConfigRowAction,
  AdminActionIntent,
  AnnouncementWriteInput,
  BannerWriteInput,
ChannelModelWriteInput,
  ChannelWriteInput,
  BillingBulkResolveResult,
  BillingResolveDraft,
  RedeemBatchCreateResult,
  RedeemBatchDraft,
  GapId,
  AdminStorageProbe,
  AdminStorageResourceStats,
  AdminStorageResourceSort,
  AdminStorageResourceState,
  AdminChannelHealth,
  AdminChannelModelHealth,
  AdminChannelRecentFailure,
  AdminResourceStat,
  AnalyticsFailureStat,
  AnalyticsKpi,
  AnalyticsModelStat,
  AnalyticsTrendPoint,
  AnalyticsUserStat,
  LogicalModelDraft,
  LogicalRevisionDraft,
  LogicalRouteDraft,
  LogicalPriceSKUDraft,
  LogicalModelDetailView,
} from './model/types'
