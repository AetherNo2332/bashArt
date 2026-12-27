/**
 * admin 域端口（纯类型声明）。IO 一律经此注入，业务组件不直接访问 services / 持久化。
 *
 * 形状：一条能力轴一个文件、一个窄接口；本文件只做聚合与再导出，不再声明方法。
 * 30 条轴：user / user-group / user-inspection / affiliate /
 * audit / mail / provider / provider-probe / model-catalog / model-default / payment-order /
 * payment-channel / billing / skill-tool / policy-setting / asset-resource /
 * asset-job / platform-storage / storage-quota / storage-quota-policy / task-policy /
 * identity-policy / assets-policy / announcement / analytics / system-performance / feedback /
 * provider-catalog / price-tier / model-batch。
 * 每条轴的端口契约声明在 ./axes/ 下的同名文件（目录 = 能力轴声明面：一个文件一条轴）。
 *
 * 后端合同未对齐的能力，端口按各轴自己的形状表达「未接通」（读轴用本轴具名的
 * XxxUnavailable 别名表达 / 抛错，写轴分类化回执 kind='unavailable'），页面据此
 * 渲染外壳、表单骨架与空态，不造本地假成功提交链路。真实 wire 适配由 app 装配层
 * 注入各轴窄接口的实现。
 *
 * 读轴的 null 一律具名化：裸 `| null` 不再出现在端口声明里——「该轴未接通 / 读取失败」
 * 是轴级事实，由各轴文件自己声明的 XxxUnavailable 承载；轴内列表读轴若两份实现都不
 * 返回 null，则收窄为非 null（失败即抛错），不靠 | null 兜底。
 *
 * `AdminPorts` 是各轴窄接口的聚合体，只为既有消费方（注册表动态取数、装配层
 * 派生类型）保留一个入口；它不新增能力，也不持有整域 available 标志——
 * 可用性按能力轴表达，见各轴文件的「可用性表达」。
 */

import type { AdminActionResult, AdminWriteResult } from './axes/shared'
import type { UserPorts, UserUnavailable } from './axes/user'
import type { UserGroupPorts, UserGroupUnavailable } from './axes/user-group'
import type { UserInspectionPorts, UserInspectionUnavailable } from './axes/user-inspection'
import type { AffiliatePorts, AffiliateUnavailable } from './axes/affiliate'
import type { AuditPorts } from './axes/audit'
import type { MailPorts, MailUnavailable } from './axes/mail'
import type { ProviderPorts, ProviderUnavailable } from './axes/provider'
import type { ProviderProbePorts, ProviderProbeUnavailable, UpstreamCandidateRow, ProbeRow } from './axes/provider-probe'
import type { ModelCatalogPorts, ModelCatalogUnavailable } from './axes/model-catalog'
import type { LogicalSimulationPorts } from './axes/logical-simulation'
import type { PaymentOrderPorts } from './axes/payment-order'
import type { PaymentChannelPorts, PaymentChannelUnavailable } from './axes/payment-channel'
import type { BillingPorts } from './axes/billing'
import type { SkillToolPorts } from './axes/skill-tool'
import type { PolicySettingPorts, PolicySettingUnavailable } from './axes/policy-setting'
import type { AssetResourcePorts, AssetResourceUnavailable, AdminDeleteSummary, AdminStorageResourceQuery } from './axes/asset-resource'
import type { AssetJobPorts, AssetJobUnavailable } from './axes/asset-job'
import type { PlatformStoragePorts, PlatformStorageUnavailable } from './axes/platform-storage'
import type { StorageQuotaPorts, StorageQuotaUnavailable } from './axes/storage-quota'
import type { StorageQuotaPolicyPorts, StorageQuotaPolicyUnavailable } from './axes/storage-quota-policy'
import type { TaskPolicyPorts, TaskPolicyUnavailable } from './axes/task-policy'
import type { IdentityPolicyPorts, IdentityPolicyUnavailable } from './axes/identity-policy'
import type { IdentityActivityPorts, IdentityActivityUnavailable } from './axes/identity-activity'
import type { ModelDefaultsPorts, ModelDefaultsUnavailable } from './axes/model-default'
import type { AssetsPolicyPorts, AssetsPolicyUnavailable } from './axes/assets-policy'
import type { AnnouncementPorts, AdminAnnouncementQuery, AdminBannerQuery } from './axes/announcement'
import type { AnalyticsPorts, AnalyticsUnavailable } from './axes/analytics'
import type { SystemPerformancePorts, SystemPerformanceUnavailable } from './axes/system-performance'
import type { FeedbackAdminPorts, FeedbackUnavailable } from './axes/feedback'
import type { ProviderCatalogPorts } from './axes/provider-catalog'
import type { PriceTierPorts } from './axes/price-tier'
import type { ModelBatchPorts } from './axes/model-batch'

export type { AdminActionResult, AdminWriteResult }
export type { UserPorts, UserUnavailable }
export type { UserGroupPorts, UserGroupUnavailable }
export type { UserInspectionPorts, UserInspectionUnavailable }
export type { AffiliatePorts, AffiliateUnavailable }
export type { AuditPorts }
export type { MailPorts, MailUnavailable }
export type { ProviderPorts, ProviderUnavailable }
export type { ProviderProbePorts, ProviderProbeUnavailable, UpstreamCandidateRow, ProbeRow }
export type { ModelCatalogPorts, ModelCatalogUnavailable }
export type { LogicalSimulationPorts } from './axes/logical-simulation'
export type { PaymentOrderPorts }
export type { PaymentChannelPorts, PaymentChannelUnavailable }
export type { BillingPorts }
export type { SkillToolPorts }
export type { PolicySettingPorts, PolicySettingUnavailable }
export type { AssetResourcePorts, AssetResourceUnavailable, AdminDeleteSummary, AdminStorageResourceQuery }
export type { AssetJobPorts, AssetJobUnavailable }
export type { PlatformStoragePorts, PlatformStorageUnavailable }
export type { StorageQuotaPorts, StorageQuotaUnavailable }
export type { StorageQuotaPolicyPorts, StorageQuotaPolicyUnavailable }
export type { TaskPolicyPorts, TaskPolicyUnavailable }
export type { IdentityPolicyPorts, IdentityPolicyUnavailable }
export type { IdentityActivityPorts, IdentityActivityUnavailable }
export type { ModelDefaultsPorts, ModelDefaultsUnavailable }
export type { AssetsPolicyPorts, AssetsPolicyUnavailable }
export type { AnnouncementPorts, AdminAnnouncementQuery, AdminBannerQuery }
export type { AnalyticsPorts, AnalyticsUnavailable }
export type { SystemPerformancePorts, SystemPerformanceUnavailable }
export type { FeedbackAdminPorts, FeedbackUnavailable }
export type { ProviderCatalogPorts }
export type { PriceTierPorts }
export type { ModelBatchPorts }

/**
 * admin 域端口聚合体：各能力轴窄接口的交集。
 *
 * 用途：注册表按方法名动态取数、装配层从方法签名派生类型、既有消费方按
 * `keyof AdminPorts` 索引。轴的新增与失败语义调整在各自轴文件里做，
 * 不在这里加方法。
 */
export interface AdminPorts extends
  UserPorts,
  UserGroupPorts,
  UserInspectionPorts,
  AffiliatePorts,
  AuditPorts,
  MailPorts,
  ProviderPorts,
  ProviderProbePorts,
  ModelCatalogPorts,
  LogicalSimulationPorts,
  PaymentOrderPorts,
  PaymentChannelPorts,
  BillingPorts,
  SkillToolPorts,
  PolicySettingPorts,
  AssetResourcePorts,
  AssetJobPorts,
  PlatformStoragePorts,
  StorageQuotaPorts,
  StorageQuotaPolicyPorts,
  TaskPolicyPorts,
  IdentityPolicyPorts,
  IdentityActivityPorts,
  ModelDefaultsPorts,
  AssetsPolicyPorts,
  AnnouncementPorts,
  AnalyticsPorts,
  SystemPerformancePorts,
  FeedbackAdminPorts,
  ProviderCatalogPorts,
  PriceTierPorts,
  ModelBatchPorts {}
