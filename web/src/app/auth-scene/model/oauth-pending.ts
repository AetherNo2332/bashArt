/**
 * 第三方登录 pending 会话存储（装配层 IO；纯模块，不 import React / hooks）。
 *
 * `begin` 成功后落 `{provider, state, next}`；回调页凭它校验一次性 state，
 * 成功后回跳安全 next 并清除。sessionStorage 随浏览器会话结束失效，不写 localStorage。
 */

export interface OAuthPending {
  provider: string
  state: string
  next: string
}

const STORAGE_KEY = 'bashart:oauth-pending'

function readStorage(): Storage | null {
  return typeof window === 'undefined' ? null : window.sessionStorage
}

/** 写入 pending；缺关键字段不落库。 */
export function saveOAuthPending(pending: OAuthPending): void {
  const storage = readStorage()
  if (!storage) return
  if (!pending.provider || !pending.state) {
    storage.removeItem(STORAGE_KEY)
    return
  }
  storage.setItem(STORAGE_KEY, JSON.stringify(pending))
}

/** 读取 pending；缺字段 / 损坏 JSON 一律回退 null（fail-closed，不伪造回调）。 */
export function loadOAuthPending(): OAuthPending | null {
  const storage = readStorage()
  if (!storage) return null
  const raw = storage.getItem(STORAGE_KEY)
  if (!raw) return null
  try {
    const parsed = JSON.parse(raw) as Partial<OAuthPending>
    if (
      typeof parsed.provider !== 'string' ||
      typeof parsed.state !== 'string' ||
      typeof parsed.next !== 'string'
    ) {
      return null
    }
    return { provider: parsed.provider, state: parsed.state, next: parsed.next }
  } catch {
    return null
  }
}

export function clearOAuthPending(): void {
  const storage = readStorage()
  if (!storage) return
  storage.removeItem(STORAGE_KEY)
}
