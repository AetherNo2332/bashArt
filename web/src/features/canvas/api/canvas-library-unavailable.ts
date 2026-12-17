import type { CanvasLibraryPorts } from '../model/ports'

/**
 * 目录端口未接入时的缺省实现：读返回空列表，写全部返回不可分类失败，
 * 不抛异常、不造成功假数据。真实端口由 `app/` 装配层注入。
 */
export function createUnavailableCanvasLibraryPorts(): CanvasLibraryPorts {
  return {
    status: 'unavailable',
    accountScope: 'unauthenticated',
    read: {
      list: () => Promise.resolve([]),
    },
    command: {
      create: () => Promise.resolve({ ok: false, reason: 'unavailable' }),
      rename: () => Promise.resolve({ ok: false, reason: 'unavailable' }),
      remove: () => Promise.resolve({ ok: false, reason: 'unavailable' }),
    },
  }
}
