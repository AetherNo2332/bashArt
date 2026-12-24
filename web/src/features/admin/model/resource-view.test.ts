import { describe, expect, test } from 'bun:test'
import { viewResourceRow } from './resource-view'

describe('资源行视图投影', () => {
  test('补齐字段映射，缺失事实回退空值', () => {
    const view = viewResourceRow({
      id: 'r1',
      user: 'u1',
      userName: '张三',
      kind: 'image',
      objectKey: 'objects/a.png',
      width: 800,
      height: 600,
      durationMillis: 1200,
      status: 'ready',
    })
    expect(view).toMatchObject({
      id: 'r1',
      userId: 'u1',
      userName: '张三',
      objectKey: 'objects/a.png',
      width: 800,
      height: 600,
      durationMillis: 1200,
      ready: true,
    })
  })

  test('未知状态 / 缺字段不编造，ready 为 false', () => {
    const view = viewResourceRow({ id: 'r2', status: 'uploading' })
    expect(view).toMatchObject({ userId: '', userName: '', objectKey: '', width: 0, height: 0, durationMillis: 0, ready: false })
  })
})
