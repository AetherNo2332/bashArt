import { useCallback, useEffect, useRef, useState } from 'react'
import type { AuthPorts } from '../api/ports'
import { defaultUnavailableSettings } from '../api/unavailable'
import type { AuthFailure, AuthSettings } from '../model/types'

export type SettingsStatus = 'loading' | 'ready' | 'error'

export interface AuthSettingsState {
  status: SettingsStatus
  settings: AuthSettings
  /** 配置读取失败原因（amber + 重新读取）；ready 时为 null。 */
  error: AuthFailure | null
  reload: () => void
}

/**
 * 公开登录配置快照：经端口读取，loading / ready / error 三态；
 * 失败保留上一份快照并允许重新读取。不在组件内直接 fetch。
 */
export function useAuthSettings(ports: AuthPorts): AuthSettingsState {
  const [status, setStatus] = useState<SettingsStatus>('loading')
  const [settings, setSettings] = useState<AuthSettings>(defaultUnavailableSettings)
  const [error, setError] = useState<AuthFailure | null>(null)
  const attemptRef = useRef(0)

  const reload = useCallback(() => {
    attemptRef.current += 1
    const attempt = attemptRef.current
    setStatus('loading')
    ports
      .loadSettings()
      .then((next) => {
        if (attemptRef.current !== attempt) return
        setSettings(next)
        setError(null)
        setStatus('ready')
      })
      .catch((failure: AuthFailure) => {
        if (attemptRef.current !== attempt) return
        setError(failure)
        setStatus('error')
      })
  }, [ports])

  useEffect(() => {
    reload()
  }, [reload])

  return { status, settings, error, reload }
}
