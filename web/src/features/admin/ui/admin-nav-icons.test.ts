import { describe, expect, test } from 'bun:test'
import { ADMIN_CONFIGS } from '../model/configs/registry'
import { CONFIG_ICONS } from './admin-nav-icons'

describe('admin 侧栏图标映射', () => {
  test('注册表里的每个配置对象都有专属图标，新增配置不会静默回退到分组图标', () => {
    const missing = ADMIN_CONFIGS.filter((config) => CONFIG_ICONS[config.id] === undefined).map(
      (config) => config.id,
    )
    expect(missing).toEqual([])
  })
})
