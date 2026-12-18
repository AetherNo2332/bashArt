import { describe, expect, test } from 'bun:test'
import { emptyPluginSettings, normalizeManifestFields } from './manifest'
import type { PluginItem } from './types'

const PLUGIN: PluginItem = {
  id: 'plugin-1',
  name: 'Demo',
  version: '1.0.0',
  description: '',
  source: 'official',
  trusted: true,
  status: 'enabled',
  categories: ['text'],
  contributionType: '',
  entryPosition: '',
  capabilityTags: [],
  publishedAt: null,
  updatedAt: null,
  blockedReason: null,
  manifestFields: [
    { key: 'endpoint', label: 'Endpoint', kind: 'text', options: [], required: false, defaultValue: null, placeholder: '', help: '' },
    { key: 'enabled', label: 'Enabled', kind: 'switch', options: [], required: false, defaultValue: null, placeholder: '', help: '' },
    { key: 'ratio', label: 'Ratio', kind: 'number', options: [], required: false, defaultValue: null, placeholder: '', help: '' },
  ],
}

describe('manifest 字段归一', () => {
  test('补齐缺省项，保留显式声明', () => {
    const [first, second, third] = normalizeManifestFields(PLUGIN.manifestFields)
    expect(first?.placeholder).toBe('')
    expect(second?.defaultValue).toBeNull()
    expect(third?.kind).toBe('number')
  })
})

describe('空插件设置投影', () => {
  test('按 kind 兜底默认值：switch false / number 0 / text 空串', () => {
    const settings = emptyPluginSettings(PLUGIN)
    expect(settings.pluginId).toBe('plugin-1')
    expect(settings.values.endpoint).toBe('')
    expect(settings.values.enabled).toBe(false)
    expect(settings.values.ratio).toBe(0)
  })
})
