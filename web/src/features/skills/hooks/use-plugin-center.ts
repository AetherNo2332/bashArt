import { useCallback, useEffect, useMemo, useState } from 'react'
import type { SkillsPorts } from '../model/ports'
import { filterPlugins } from '../model/filters'
import { emptyPluginSettings } from '../model/manifest'
import { emptyPluginFilter } from '../model/types'
import type { PluginFilter, PluginItem, PluginSettings } from '../model/types'

export type PluginCenterStatus = 'loading' | 'ready' | 'error'

export interface PluginCenter {
  status: PluginCenterStatus
  error: string | null
  filter: PluginFilter
  plugins: PluginItem[]
  settingsPlugin: PluginItem | null
  settingsValues: Record<string, string | boolean | number>
  saving: boolean
  reload: () => void
  patchFilter: (patch: Partial<PluginFilter>) => void
  toggle: (plugin: PluginItem) => Promise<boolean>
  openSettings: (plugin: PluginItem) => void
  closeSettings: () => void
  patchSetting: (key: string, value: string | boolean | number) => void
  saveSettings: () => Promise<boolean>
}

/**
 * 插件中心读模型：插件目录经端口读取，分类 / 状态 / 来源 / 关键词筛选本地持有。
 * 启用开关与 manifest 设置提交走端口；端口未接入时开关返回当前态不变、设置保存失败。
 */
export function usePluginCenter(ports: SkillsPorts): PluginCenter {
  const [plugins, setPlugins] = useState<PluginItem[]>([])
  const [status, setStatus] = useState<PluginCenterStatus>('loading')
  const [error, setError] = useState<string | null>(null)
  const [filter, setFilter] = useState<PluginFilter>(emptyPluginFilter())
  const [settingsPlugin, setSettingsPlugin] = useState<PluginItem | null>(null)
  const [settingsValues, setSettingsValues] = useState<Record<string, string | boolean | number>>({})
  const [saving, setSaving] = useState(false)
  const [reloadToken, setReloadToken] = useState(0)

  useEffect(() => {
    let alive = true
    setStatus('loading')
    setError(null)
    ports
      .listPlugins()
      .then((list) => {
        if (!alive) return
        setPlugins(list)
        setStatus('ready')
      })
      .catch((reason: unknown) => {
        if (!alive) return
        setError(reason instanceof Error ? reason.message : null)
        setStatus('error')
      })
    return () => {
      alive = false
    }
  }, [ports, reloadToken])

  const reload = useCallback(() => setReloadToken((token) => token + 1), [])

  const patchFilter = useCallback((patch: Partial<PluginFilter>) => {
    setFilter((prev) => ({ ...prev, ...patch }))
  }, [])

  const toggle = useCallback(
    async (plugin: PluginItem): Promise<boolean> => {
      const nextEnabled = plugin.status !== 'enabled'
      try {
        const applied = await ports.setPluginEnabled(plugin.id, nextEnabled)
        setPlugins((prev) =>
          prev.map((item) =>
            item.id === plugin.id ? { ...item, status: applied ? 'enabled' : 'disabled' } : item,
          ),
        )
        return applied
      } catch {
        return false
      }
    },
    [ports],
  )

  const openSettings = useCallback((plugin: PluginItem) => {
    setSettingsPlugin(plugin)
    setSettingsValues(emptyPluginSettings(plugin).values)
  }, [])

  const closeSettings = useCallback(() => {
    setSettingsPlugin(null)
    setSettingsValues({})
  }, [])

  const patchSetting = useCallback((key: string, value: string | boolean | number) => {
    setSettingsValues((prev) => ({ ...prev, [key]: value }))
  }, [])

  const saveSettings = useCallback(async (): Promise<boolean> => {
    if (settingsPlugin === null || saving) return false
    setSaving(true)
    const settings: PluginSettings = { pluginId: settingsPlugin.id, values: settingsValues }
    try {
      const ok = await ports.savePluginSettings(settings)
      if (ok) closeSettings()
      return ok
    } catch {
      return false
    } finally {
      setSaving(false)
    }
  }, [ports, settingsPlugin, settingsValues, saving, closeSettings])

  const filtered = useMemo(() => filterPlugins(plugins, filter), [plugins, filter])

  return {
    status,
    error,
    filter,
    plugins: filtered,
    settingsPlugin,
    settingsValues,
    saving,
    reload,
    patchFilter,
    toggle,
    openSettings,
    closeSettings,
    patchSetting,
    saveSettings,
  }
}
