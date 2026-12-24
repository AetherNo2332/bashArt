export interface PendingStart {
  prompt: string
  idempotencyKey: string
  accountScope: string
}

let fallbackSequence = 0

function newHomeAgentId(): string {
  const webCrypto = globalThis.crypto
  if (typeof webCrypto?.randomUUID === 'function') return webCrypto.randomUUID()
  const bytes = new Uint8Array(16)
  if (typeof webCrypto?.getRandomValues === 'function') {
    webCrypto.getRandomValues(bytes)
    return Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join('')
  }
  fallbackSequence += 1
  return `home-${Date.now()}-${fallbackSequence}`
}

export function createHomeAgentStart(
  prompt: string,
  accountScope: string,
  newId: () => string = newHomeAgentId,
): PendingStart {
  return {
    prompt: prompt.trim(),
    idempotencyKey: newId(),
    accountScope,
  }
}

export function isHomeAgentStartCurrent(
  pending: PendingStart | null,
  accountScope: string,
): pending is PendingStart {
  return pending !== null && pending.accountScope === accountScope
}
