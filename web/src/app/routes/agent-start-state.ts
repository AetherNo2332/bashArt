export interface AgentStartState {
  prompt: string
  idempotencyKey: string
  accountScope: string
  modelId?: string
  reasoningLevel?: string
}

export interface AgentStartOptions {
  modelId?: string
  reasoningLevel?: string
}

function trimOptional(value: unknown): string | undefined {
  if (typeof value !== 'string') return undefined
  const trimmed = value.trim()
  return trimmed === '' ? undefined : trimmed
}

let fallbackSequence = 0

function newAgentStartId(): string {
  const webCrypto = globalThis.crypto
  if (typeof webCrypto?.randomUUID === 'function') return webCrypto.randomUUID()
  const bytes = new Uint8Array(16)
  if (typeof webCrypto?.getRandomValues === 'function') {
    webCrypto.getRandomValues(bytes)
    return Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join('')
  }
  fallbackSequence += 1
  return `agent-${Date.now()}-${fallbackSequence}`
}

export function createAgentStart(
  prompt: string,
  accountScope: string,
  newId: () => string = newAgentStartId,
  options?: AgentStartOptions,
): AgentStartState {
  const modelId = trimOptional(options?.modelId)
  const reasoningLevel = trimOptional(options?.reasoningLevel)
  return {
    prompt: prompt.trim(),
    idempotencyKey: newId(),
    accountScope,
    ...(modelId !== undefined ? { modelId } : {}),
    ...(reasoningLevel !== undefined ? { reasoningLevel } : {}),
  }
}

export function isAgentStartCurrent(
  start: AgentStartState | null,
  accountScope: string,
): start is AgentStartState {
  if (!start) return false
  // 刚从游客态通过登录弹窗进入 /agent/new 时，出发点可能记录空 scope，允许当前登录账号承接。
  return start.accountScope === accountScope || start.accountScope === ''
}

export function parseAgentStartState(
  raw: unknown,
  accountScope: string,
): AgentStartState | null {
  if (typeof raw !== 'object' || raw === null) return null
  const record = raw as Record<string, unknown>
  const prompt = typeof record.prompt === 'string' ? record.prompt.trim() : ''
  const idempotencyKey =
    typeof record.idempotencyKey === 'string' ? record.idempotencyKey.trim() : ''
  const scope = typeof record.accountScope === 'string' ? record.accountScope : ''
  if (prompt === '' || idempotencyKey === '') return null
  const modelId = trimOptional(record.modelId)
  const reasoningLevel = trimOptional(record.reasoningLevel)
  const candidate: AgentStartState = {
    prompt,
    idempotencyKey,
    accountScope: scope,
    ...(modelId !== undefined ? { modelId } : {}),
    ...(reasoningLevel !== undefined ? { reasoningLevel } : {}),
  }
  return isAgentStartCurrent(candidate, accountScope) ? candidate : null
}
