/**
 * billing 管理员设置键的形状元数据。
 *
 * 归属依据：后端 `capability/policysettings/module.go:111` 把内置键 `auto_refund_enabled`
 * 登记为 `Owner: "billing"`（`kindBool`、默认 `false`），由 billing 阈值构造消费
 * （`backend/assembly/slice1.go:1244` 的 `thresholds.AutoRefundDisabled = !autoRefundEnabled(...)`）；
 * 前端注册表把该键归到 billing 自动退款页（`billing-auto-refund`）。
 *
 * 形状（wire 为 JSON boolean 标量、表单行键 `autoRefundEnabled`）只在这里声明一次；
 * 装配层按 scope 查表搬运，不在适配器写 key → 形状分支。
 */

import type { PolicyShape, ScalarBoolPolicyShape } from '@/capabilities/policysettings'

export const AUTO_REFUND_SHAPE: ScalarBoolPolicyShape = {
  scope: 'auto_refund_enabled',
  mode: 'scalar-bool',
  rowKey: 'autoRefundEnabled',
}

/** billing 自持形状的键（装配层与 policysettings 的形状表合并使用）。 */
export const BILLING_POLICY_SHAPES: readonly PolicyShape[] = [AUTO_REFUND_SHAPE]
