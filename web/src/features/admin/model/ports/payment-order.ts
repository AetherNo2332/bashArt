/**
 * 轴：支付订单与对账。
 *
 * 归属：payment 能力包（订单、对账批次与明细、导出、手动作业）。
 *
 * 归属判定：订单查询与对账是同一条资金事实的两个视图，共享同一份金额与幂等语义；渠道配置与商品目录是配置事实，另立一轴。
 *
 * 可用性表达：本轴没有「未接通返回空」形态：读轴分类化失败原样上抛，导出轴抛 AdminFailure，写轴归一为分类化回执。
 *
 * 失败语义：读轴抛分类化 PaymentError；导出轴抛 AdminFailure；写轴返回 AdminPaymentOrderResult / AdminPaymentReconcileResult 判别联合。
 *
 * 待协同：列表读轴的真实实现不返回 null（失败即抛分类化错误）；这里保留 | null 是冻结装配层 payment-admin-ports.ts 以该形状声明所迫，收窄需与该文件同批处理。
 */

import type {
  AdminListPage,
  AdminPaymentOrderQuery,
  AdminPaymentOrderResult,
  AdminPaymentReconcileResult,
  AdminPaymentReconciliationItemQuery,
  AdminPaymentReconciliationQuery,
  AdminRow,
} from '../types'

/** 支付订单与对账轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface PaymentOrderPorts {
  listPayments(query?: AdminPaymentOrderQuery): Promise<AdminListPage<AdminRow> | null>
  listPaymentReconciliations(query?: AdminPaymentReconciliationQuery): Promise<AdminListPage<AdminRow> | null>
  listPaymentReconciliationItems(runId: string, query?: AdminPaymentReconciliationItemQuery): Promise<AdminListPage<AdminRow> | null>
  exportPaymentReconciliationCsv(day: string, signal?: AbortSignal): Promise<Blob>
  exportPaymentOrdersCsv(signal?: AbortSignal): Promise<Blob>
  exportPaymentRunsCsv(signal?: AbortSignal): Promise<Blob>
  exportPaymentItemsCsv(runId: string, signal?: AbortSignal): Promise<Blob>
  runPaymentReconciliation(day: string, signal?: AbortSignal): Promise<AdminPaymentReconcileResult>
  queryPaymentOrder(orderId: string, signal?: AbortSignal): Promise<AdminPaymentOrderResult>
  closePaymentOrder(orderId: string, signal?: AbortSignal): Promise<AdminPaymentOrderResult>
}
