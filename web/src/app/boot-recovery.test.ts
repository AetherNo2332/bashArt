import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'

/**
 * reportBootFailure 契约：`<html>` 两个 dataset 字段置 failed，且 window 收到
 * `bashcanvas:boot-failed` CustomEvent。
 */

const win = new Window({ url: 'http://localhost/' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document

describe('reportBootFailure', () => {
  test('标记 html 节点 failed 并派发 boot-failed 事件', async () => {
    const { BOOT_FAILED_EVENT, reportBootFailure } = await import('./boot-recovery')

    const receivedTypes: string[] = []
    const target = win as unknown as {
      addEventListener: (name: string, handler: (event: { type: string }) => void) => void
    }
    target.addEventListener(BOOT_FAILED_EVENT, (event) => {
      receivedTypes.push(event.type)
    })

    reportBootFailure()

    expect(win.document.documentElement.dataset.boot).toBe('failed')
    expect(win.document.documentElement.dataset.bootStatus).toBe('failed')
    expect(receivedTypes).toEqual([BOOT_FAILED_EVENT])
  })
})