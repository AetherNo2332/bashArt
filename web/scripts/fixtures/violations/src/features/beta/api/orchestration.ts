import { REASON_CODES } from '@/features/beta/model/rules'

export async function send(body: unknown): Promise<void> {
  const response = await request(body)
  if (REASON_CODES.includes(response.reason ?? '')) throw new Error(String(response.reason))
}

async function request(body: unknown): Promise<{ reason?: string }> {
  return { reason: String(body) }
}
