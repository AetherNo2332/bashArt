import { z } from 'zod'

// 页面装配层解释线格式：保留 zod 结构项触发 G16（断言 label 不变）。
const ResultSchema = z.object({ reason: z.string().optional() })

export function BetaPage({ result }: { result: { reason?: string } }) {
  const parsed = ResultSchema.parse(result)
  return <p>{parsed.reason ?? 'ok'}</p>
}
