/**
 * 标量归一纯函数（无业务语义、无 IO）：wire 值 → 标准标量形状。
 * 不夹带任一消费方的私有校验或默认业务值；这里的 0 仅为数值类型兜底。
 */

/**
 * 把 `number | string | boolean | null | undefined` 归一为有限数；
 * 无法解析（NaN / Infinity）时归 0，不做单位换算或金额计算。
 */
export function toFiniteNumber(value: number | string | boolean | null | undefined): number {
  const parsed = typeof value === 'number' ? value : Number(value)
  return Number.isFinite(parsed) ? parsed : 0
}
