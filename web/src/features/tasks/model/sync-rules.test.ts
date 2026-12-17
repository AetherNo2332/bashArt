import { describe, expect, test } from 'bun:test'
import {
  activeSyncMode,
  canSaveSync,
  syncActions,
  syncAvailable,
  syncRuleLevels,
} from './sync-rules'
import type { MediaSyncState } from './types'

const unavailable: MediaSyncState = { mode: null, localOnly: false, available: false }
const localOnly: MediaSyncState = { mode: 'canvas', localOnly: true, available: true }
const cloudCopy: MediaSyncState = { mode: 'project', localOnly: false, available: true }

describe('媒体同步三级规则判定', () => {
  test('能力未接入时不可用，补传 / 删除副本均不可用', () => {
    expect(syncAvailable(unavailable)).toBe(false)
    expect(syncActions(unavailable)).toEqual({ backfill: false, deleteCopy: false })
  })

  test('本机缓存：可补传，不可删除云端副本', () => {
    expect(syncActions(localOnly)).toEqual({ backfill: true, deleteCopy: false })
  })

  test('云端副本：可删除副本，本机无缓存不可补传', () => {
    expect(syncActions(cloudCopy)).toEqual({ backfill: false, deleteCopy: true })
  })

  test('当前生效级别与保存条件', () => {
    expect(activeSyncMode(localOnly)).toBe('canvas')
    expect(activeSyncMode(unavailable)).toBeNull()
    expect(canSaveSync(cloudCopy, 'single')).toBe(true)
    expect(canSaveSync(cloudCopy, null)).toBe(false)
    expect(canSaveSync(unavailable, 'project')).toBe(false)
  })

  test('三级规则层级固定为项目 / 画布 / 单图', () => {
    expect(syncRuleLevels()).toEqual(['project', 'canvas', 'single'])
  })
})
