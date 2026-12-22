import { describe, expect, test } from 'bun:test'
import { DENSITY_TIERS } from './density'
import { ASSET_LABEL_KEYS } from './labels'
import { ASSET_KINDS, ASSET_SORTS } from './types'

describe('素材标签键映射', () => {
  test('类型 → 文案键', () => {
    expect(ASSET_LABEL_KEYS.kind.text).toBe('assets.filter.kind.text')
    expect(ASSET_LABEL_KEYS.kind.file).toBe('assets.filter.kind.file')
  })

  test('封面 → 文案键', () => {
    expect(ASSET_LABEL_KEYS.cover.image).toBe('assets.card.cover.image')
    expect(ASSET_LABEL_KEYS.cover.model).toBe('assets.card.cover.model')
  })

  test('上传状态 → 文案键', () => {
    expect(ASSET_LABEL_KEYS.status.queued).toBe('assets.batch.status.queued')
    expect(ASSET_LABEL_KEYS.status.failed).toBe('assets.batch.status.failed')
  })

  test('密度档 → 文案键', () => {
    expect(ASSET_LABEL_KEYS.density.cozy).toBe('assets.density.cozy')
    expect(ASSET_LABEL_KEYS.density.compact).toBe('assets.density.compact')
  })

  test('排序 → 文案键', () => {
    expect(ASSET_LABEL_KEYS.sort.created_at_desc).toBe('assets.sort.created_at_desc')
    expect(ASSET_LABEL_KEYS.sort.stored_bytes_asc).toBe('assets.sort.stored_bytes_asc')
  })

  test('枚举全集都有文案键（表不缺项）', () => {
    for (const kind of ASSET_KINDS) expect(ASSET_LABEL_KEYS.kind[kind]).toMatch(/^assets\./)
    for (const sort of ASSET_SORTS) expect(ASSET_LABEL_KEYS.sort[sort]).toMatch(/^assets\./)
    for (const tier of DENSITY_TIERS) expect(ASSET_LABEL_KEYS.density[tier.id]).toMatch(/^assets\./)
  })

  test('类型表与封面表同 key 空间但文案不同', () => {
    expect(Object.keys(ASSET_LABEL_KEYS.kind)).toEqual(Object.keys(ASSET_LABEL_KEYS.cover))
    expect(ASSET_LABEL_KEYS.kind.image).not.toBe(ASSET_LABEL_KEYS.cover.image)
  })

  test('未知 key 无兜底：取值为 undefined（兜底留给调用点）', () => {
    const unknown = 'nope'
    const lookup = (table: object) => (table as Record<string, string | undefined>)[unknown]
    expect(lookup(ASSET_LABEL_KEYS.kind)).toBeUndefined()
    expect(lookup(ASSET_LABEL_KEYS.cover)).toBeUndefined()
    expect(lookup(ASSET_LABEL_KEYS.status)).toBeUndefined()
    expect(lookup(ASSET_LABEL_KEYS.density)).toBeUndefined()
    expect(lookup(ASSET_LABEL_KEYS.sort)).toBeUndefined()
  })
})
