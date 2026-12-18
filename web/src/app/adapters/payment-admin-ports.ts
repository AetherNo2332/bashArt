import type { PaymentReconciliationPort } from '@/capabilities/payment'
import type { AdminPorts } from '@/features/admin'

/**
 * payment 能力包 → admin 域端口翻译（装配层）。
 *
 * 仅映射后端真实存在且可被浏览器消费的轴：
 * - `exportPaymentReconciliationCsv` ← `GET /billing/recon/export?day=`（admin 鉴权）。
 *
 * 其余 C 组轴在本切片无真实后端读端点，保持 fallback（不伪造成功）：
 * - `listPayments`：payment surface 无订单列表路由，`api.Pay` 合同也无 List 方法；
 * - `listCreditOperations` / `listRedemptionCodes`：账本 / 兑换码归 billing 线；
 * - `listAffiliateCommissions`：归 affiliate 能力包（`createAdminCapabilityPorts` 接通）。
 *
 * 适配器只做 DTO / 错误分类翻译，不重算支付规则（不算金额、不判权限、不造 URL）。
 */
export type PaymentAdminCapability = Pick<PaymentReconciliationPort, 'exportCsv'>

export function createPaymentAdminPorts(
  payment: PaymentAdminCapability,
  fallback: AdminPorts,
): AdminPorts {
  return {
    ...fallback,
    async exportPaymentReconciliationCsv(day: string, signal?: AbortSignal): Promise<Blob | null> {
      return payment.exportCsv(day, signal)
    },
  }
}
