import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import { clearOAuthPending, loadOAuthPending, saveOAuthPending } from './oauth-pending'

const win = new Window({ url: 'http://localhost/' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.sessionStorage = win.sessionStorage

describe('OAuth pending 会话存储', () => {
  test('保存后读回 provider / state / next', () => {
    saveOAuthPending({ provider: 'linuxdo', state: 'st-1', next: '/workbench' })
    expect(loadOAuthPending()).toEqual({ provider: 'linuxdo', state: 'st-1', next: '/workbench' })
  })

  test('损坏 JSON / 缺字段回退 null（fail-closed）', () => {
    win.sessionStorage.setItem('bashart:oauth-pending', '{not-json')
    expect(loadOAuthPending()).toBeNull()

    win.sessionStorage.setItem('bashart:oauth-pending', JSON.stringify({ provider: 'linuxdo' }))
    expect(loadOAuthPending()).toBeNull()
  })

  test('clearOAuthPending 清空 pending', () => {
    saveOAuthPending({ provider: 'linuxdo', state: 'st-1', next: '/workbench' })
    clearOAuthPending()
    expect(loadOAuthPending()).toBeNull()
  })
})
