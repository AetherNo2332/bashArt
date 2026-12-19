import type {
  BillingAccount,
  BillingGrantRequest,
  BillingLedgerQuery,
  BillingLedgerResponse,
  BillingOrder,
  BillingOrderRequest,
  BillingRedeemBatch,
  BillingRedeemBatchRequest,
} from './contracts'

export interface BillingWalletPort {
  getAccount(userId?: string, signal?: AbortSignal): Promise<BillingAccount>
  redeem(code: string, signal?: AbortSignal): Promise<BillingAccount>
  listLedger(query?: BillingLedgerQuery, signal?: AbortSignal): Promise<BillingLedgerResponse>
  bindReferral(code: string, signal?: AbortSignal): Promise<{ referrer_user_id: string }>
}

export interface BillingAdminPort {
  grant(req: BillingGrantRequest, signal?: AbortSignal): Promise<BillingAccount>
  createRedeemBatch(req: BillingRedeemBatchRequest, signal?: AbortSignal): Promise<BillingRedeemBatch>
  executeOrderAction(req: BillingOrderRequest, signal?: AbortSignal): Promise<BillingOrder>
  getOrder(id: string, signal?: AbortSignal): Promise<BillingOrder>
  exportReconciliationCsv(day: string, signal?: AbortSignal): Promise<string>
}
