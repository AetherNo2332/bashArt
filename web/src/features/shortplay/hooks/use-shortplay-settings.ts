import { useCallback, useEffect, useState } from 'react'
import type { ShortplayPorts } from '../model/ports'
import type { ModelChoice, ShortplaySettings } from '../model/types'
import { defaultSettings, settingsEqual } from '../model/rules'

/**
 * 设置面板投影：本地持有脏设置，整份保存、回执为权威。
 * 后端未接入时回退默认设置，保存动作不可用（B-04 / B-06）；模型槽目录待 B-03。
 */
export interface ShortplaySettingsApi {
  settings: ShortplaySettings
  dirty: boolean
  saving: boolean
  patch: (patch: Partial<ShortplaySettings>) => void
  setModelSlot: (slotId: string, choice: ModelChoice) => void
  save: () => Promise<boolean>
  reset: () => void
}

export function useShortplaySettings(ports: ShortplayPorts, projectId: string): ShortplaySettingsApi {
  const [snapshot, setSnapshot] = useState<ShortplaySettings>(() => defaultSettings())
  const [settings, setSettings] = useState<ShortplaySettings>(() => defaultSettings())
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    if (!ports.available || projectId === '') return
    let cancelled = false
    ports.settings
      .getSettings(projectId)
      .then((next) => {
        if (cancelled) return
        setSnapshot(next)
        setSettings(next)
      })
      .catch(() => undefined)
    return () => {
      cancelled = true
    }
  }, [ports, projectId])

  const patch = useCallback((next: Partial<ShortplaySettings>) => {
    setSettings((prev) => ({ ...prev, ...next }))
  }, [])

  const setModelSlot = useCallback((slotId: string, choice: ModelChoice) => {
    setSettings((prev) => ({
      ...prev,
      modelSlots: prev.modelSlots.map((slot) => (slot.slotId === slotId ? choice : slot)),
    }))
  }, [])

  const save = useCallback(async (): Promise<boolean> => {
    if (!ports.available) return false
    setSaving(true)
    try {
      const next = await ports.settings.saveSettings(projectId, settings)
      setSnapshot(next)
      setSettings(next)
      return true
    } catch {
      return false
    } finally {
      setSaving(false)
    }
  }, [ports, projectId, settings])

  const reset = useCallback(() => {
    setSettings(snapshot)
  }, [snapshot])

  const dirty = !settingsEqual(settings, snapshot)

  return { settings, dirty, saving, patch, setModelSlot, save, reset }
}
