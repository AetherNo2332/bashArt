/**
 * admin 域端口（纯类型声明）。IO 一律经此注入，业务组件不直接访问 services / 持久化。
 *
 * 形状：一条能力轴一个文件、一个窄接口；本文件只做聚合与再导出，不再声明方法。
 * 21 条轴（见 ./ports/ 下同名文件）：user / user-group / user-inspection / affiliate /
 * audit / mail / provider / provider-probe / model-catalog / payment-order /
 * payment-channel / billing / skill-tool / ecommerce / policy-setting / asset-resource /
 * asset-job / platform-storage / storage-quota / announcement / analytics。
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

import type { AdminActionResult, AdminWriteResult } from './ports/shared'
import type { UserPorts, UserUnavailable } from './ports/user'
import type { UserGroupPorts, UserGroupUnavailable } from './ports/user-group'
import type { UserInspectionPorts, UserInspectionUnavailable } from './ports/user-inspection'
import type { AffiliatePorts, AffiliateUnavailable } from './ports/affiliate'
import type { AuditPorts } from './ports/audit'
import type { MailPorts, MailUnavailable } from './ports/mail'
import type { ProviderPorts, ProviderUnavailable } from './ports/provider'
import type { ProviderProbePorts, ProviderProbeUnavailable, UpstreamCandidateRow, ProbeRow } from './ports/provider-probe'
import type { ModelCatalogPorts, ModelCatalogUnavailable } from './ports/model-catalog'
import type { PaymentOrderPorts } from './ports/payment-order'
import type { PaymentChannelPorts, PaymentChannelUnavailable } from './ports/payment-channel'
import type { BillingPorts } from './ports/billing'
import type { SkillToolPorts } from './ports/skill-tool'
import type { EcommercePorts, EcommerceUnavailable } from './ports/ecommerce'
import type { PolicySettingPorts, PolicySettingUnavailable } from './ports/policy-setting'
import type { AssetResourcePorts, AssetResourceUnavailable, AdminDeleteSummary, AdminStorageResourceQuery } from './ports/asset-resource'
import type { AssetJobPorts, AssetJobUnavailable } from './ports/asset-job'
import type { PlatformStoragePorts, PlatformStorageUnavailable } from './ports/platform-storage'
import type { StorageQuotaPorts, StorageQuotaUnavailable } from './ports/storage-quota'
import type { AnnouncementPorts } from './ports/announcement'
import type { AnalyticsPorts, AnalyticsUnavailable } from './ports/analytics'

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
export type { PaymentOrderPorts }
export type { PaymentChannelPorts, PaymentChannelUnavailable }
export type { BillingPorts }
export type { SkillToolPorts }
export type { EcommercePorts, EcommerceUnavailable }
export type { PolicySettingPorts, PolicySettingUnavailable }
export type { AssetResourcePorts, AssetResourceUnavailable, AdminDeleteSummary, AdminStorageResourceQuery }
export type { AssetJobPorts, AssetJobUnavailable }
export type { PlatformStoragePorts, PlatformStorageUnavailable }
export type { StorageQuotaPorts, StorageQuotaUnavailable }
export type { AnnouncementPorts }
export type { AnalyticsPorts, AnalyticsUnavailable }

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
  PaymentOrderPorts,
  PaymentChannelPorts,
  BillingPorts,
  SkillToolPorts,
  EcommercePorts,
  PolicySettingPorts,
  AssetResourcePorts,
  AssetJobPorts,
  PlatformStoragePorts,
  StorageQuotaPorts,
  AnnouncementPorts,
  AnalyticsPorts {}
