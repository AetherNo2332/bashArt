import { describe, expect, test } from 'bun:test'
import {
  isKnownSection,
  isSectionEnabled,
  resolveSection,
  visibleSections,
} from './settings-sections'
import { UNAVAILABLE_FEATURE_FLAGS, type AccountFeatureFlags } from './types'

const enabledFlags: AccountFeatureFlags = {
  creditsEnabled: true,
  customChannelsEnabled: true,
  frontendModelsEnabled: true,
  runningHubEnabled: true,
  arkAssetsEnabled: true,
}

describe('设置分组：深链解析与门控', () => {
  test('已知分组原样解析', () => {
    expect(resolveSection('models', enabledFlags)).toBe('models')
  })

  test('非法分组回落到 profile', () => {
    expect(resolveSection('nope', enabledFlags)).toBe('profile')
    expect(resolveSection(null, enabledFlags)).toBe('profile')
    expect(resolveSection(undefined, enabledFlags)).toBe('profile')
  })

  test('被门控关闭的分组回落到 profile', () => {
    expect(resolveSection('wallet', UNAVAILABLE_FEATURE_FLAGS)).toBe('profile')
    expect(resolveSection('models', UNAVAILABLE_FEATURE_FLAGS)).toBe('profile')
    expect(resolveSection('channels', UNAVAILABLE_FEATURE_FLAGS)).toBe('profile')
    expect(resolveSection('runninghub', UNAVAILABLE_FEATURE_FLAGS)).toBe('profile')
    expect(resolveSection('ark-assets', UNAVAILABLE_FEATURE_FLAGS)).toBe('profile')
  })

  test('开关开启时门控分组可见', () => {
    expect(isSectionEnabled('wallet', enabledFlags)).toBe(true)
    expect(isSectionEnabled('models', enabledFlags)).toBe(true)
    expect(isSectionEnabled('channels', enabledFlags)).toBe(true)
    expect(isSectionEnabled('runninghub', enabledFlags)).toBe(true)
    expect(isSectionEnabled('ark-assets', enabledFlags)).toBe(true)
  })

  test('非门控分组始终可见', () => {
    expect(isSectionEnabled('profile', UNAVAILABLE_FEATURE_FLAGS)).toBe(true)
    expect(isSectionEnabled('diagnostics', UNAVAILABLE_FEATURE_FLAGS)).toBe(true)
  })

  test('visibleSections 按注册表顺序过滤', () => {
    const visible = visibleSections(UNAVAILABLE_FEATURE_FLAGS)
    expect(visible).toContain('profile')
    expect(visible).not.toContain('wallet')
    expect(visible).not.toContain('models')
    expect(visible).not.toContain('channels')
    expect(visible).not.toContain('runninghub')
    expect(visible).not.toContain('ark-assets')
    expect(visible.indexOf('profile')).toBeLessThan(visible.indexOf('diagnostics'))
  })

  test('isKnownSection 只认注册表内 id', () => {
    expect(isKnownSection('profile')).toBe(true)
    expect(isKnownSection('settings')).toBe(false)
  })
})
