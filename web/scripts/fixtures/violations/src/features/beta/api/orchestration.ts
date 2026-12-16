export async function send(body: unknown): Promise<void> {
  const response = await request(body)
  if (response.reason === 'invalid_command') throw new Error('invalid')
  if (response.reason === 'operation_id_reused') throw new Error('reused')
  if (response.reason === 'entity_deleted') throw new Error('gone')
}

async function request(body: unknown): Promise<{ reason?: string }> {
  return { reason: String(body) }
}