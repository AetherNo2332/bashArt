import { useCallback, useEffect, useRef, useState } from 'react'
import type { MessageKey } from '@/i18n'
import { useLeaveGuard } from '@/shared/hooks/use-leave-guard'
import type { AccountPorts } from '../model/ports'
import type {
  AccountUserOSSDraft,
  AccountUserOSSProbe,
  AccountUserOSSConfig,
  AccountUserOSSSettings,
} from '../model/types'

/** 本人自带 OSS 页 Notice 描述符；文案在渲染期经 `t(messageKey)` 求值，不落译文。 */
export interface OssNotice {
  tone: 'info' | 'warning' | 'danger'
  messageKey: MessageKey
  params?: Record<string, string | number>
  detail?: string
}

type LoadStatus = 'loading' | 'ready' | 'unavailable'

/** 凭证字段（留空保留既有密封凭证，不参与 dirty 比较）。 */
const SECRET_KEYS = ['accessKeyID', 'secretAccessKey', 'sessionToken'] as const
const SECRET_KEY_SET: ReadonlySet<string> = new Set(SECRET_KEYS)

/** 从 masked 基线投影一份可编辑草稿；凭证留空，待保存时由后端决定保留或覆盖。 */
function draftFromConfig(config: AccountUserOSSConfig | null): AccountUserOSSDraft {
  return {
    provider: config?.provider ?? '',
    enabled: config?.enabled ?? false,
    bucket: config?.bucket ?? '',
    endpoint: config?.endpoint ?? '',
    region: config?.region ?? '',
    pathPrefix: config?.pathPrefix ?? '',
    publicBaseURL: config?.publicBaseURL ?? '',
    cdnBaseURL: config?.cdnBaseURL ?? '',
    s3Preset: config?.s3Preset ?? '',
    pathStyle: config?.pathStyle ?? false,
    accessKeyID: '',
    secretAccessKey: '',
    sessionToken: '',
  }
}

/** 非凭证字段逐字段比较；凭证留空与既有密封凭证不算改动。 */
function isDirty(draft: AccountUserOSSDraft, baseline: AccountUserOSSConfig | null): boolean {
  const base = draftFromConfig(baseline)
  for (const key of Object.keys(draft) as (keyof AccountUserOSSDraft)[]) {
    if (SECRET_KEY_SET.has(key)) continue
    if (draft[key] !== base[key]) return true
  }
  return false
}

export interface OssSettingsController {
  status: LoadStatus
  settings: AccountUserOSSSettings | null
  draft: AccountUserOSSDraft
  dirty: boolean
  saving: boolean
  probing: boolean
  probe: AccountUserOSSProbe | null
  notice: OssNotice | null
  patch: <K extends keyof AccountUserOSSDraft>(
    key: K,
    value: AccountUserOSSDraft[K],
  ) => void
  reset: () => void
  save: () => void
  test: () => void
  reload: () => void
}

/**
 * 本人自带 OSS 设置 hook（B18d / 后端 B8b）：
 *
 * - 读轴：`ports.getUserOSS()` 拉 masked 配置与修订历史；未接通 / 失败落 unavailable，不造假基线；
 * - 草稿：本地编辑投影，凭证留空保留既有密封凭证；非凭证字段与基线比对出 dirty；
 * - 离开保护：dirty 期间由 `useLeaveGuard` 拦截浏览器原生离开；
 * - 写轴：`ports.saveUserOSS(draft)` 追加一条修订；失败按分类 kind 落 Notice，不伪造成功；
 *   成功后重读 masked 基线刷新版本与凭证状态；
 * - 自检：`ports.testUserOSS()` 对已保存配置跑一轮连通性自检；后端故障保留原因。
 */
export function useOssSettings(ports: AccountPorts): OssSettingsController {
  const [status, setStatus] = useState<LoadStatus>('loading')
  const [settings, setSettings] = useState<AccountUserOSSSettings | null>(null)
  const [draft, setDraft] = useState<AccountUserOSSDraft>(() => draftFromConfig(null))
  const [saving, setSaving] = useState(false)
  const [probing, setProbing] = useState(false)
  const [probe, setProbe] = useState<AccountUserOSSProbe | null>(null)
  const [notice, setNotice] = useState<OssNotice | null>(null)
  const aliveRef = useRef(true)

  useEffect(
    () => () => {
      aliveRef.current = false
    },
    [],
  )

  const load = useCallback(async () => {
    setStatus('loading')
    setNotice(null)
    let next: AccountUserOSSSettings | null
    try {
      next = await ports.getUserOSS()
    } catch {
      if (!aliveRef.current) return
      setStatus('unavailable')
      return
    }
    if (!aliveRef.current) return
    if (next === null) {
      setStatus('unavailable')
      return
    }
    setSettings(next)
    setDraft(draftFromConfig(next.config))
    setProbe(null)
    setStatus('ready')
  }, [ports])

  useEffect(() => {
    void load()
  }, [load])

  const dirty = settings !== null && isDirty(draft, settings.config)
  useLeaveGuard(dirty)

  const patch = useCallback(
    <K extends keyof AccountUserOSSDraft>(key: K, value: AccountUserOSSDraft[K]) => {
      setDraft((current) => ({ ...current, [key]: value }))
    },
    [],
  )

  const reset = useCallback(() => {
    if (settings === null) return
    setDraft(draftFromConfig(settings.config))
    setNotice(null)
  }, [settings])

  const save = useCallback(() => {
    if (saving || probing) return
    // fail-closed：后台未开放用户自有 S3 时，拦截“启用 + S3 提供方”的保存草稿。
    const s3Blocked = settings?.allowUserS3 === false && draft.enabled && draft.provider === 's3'
    if (s3Blocked) {
      setNotice({ tone: 'warning', messageKey: 'account.oss.notice.s3NotAllowed' })
      return
    }
    setSaving(true)
    setNotice(null)
    void (async () => {
      let result
      try {
        result = await ports.saveUserOSS(draft)
      } catch {
        if (!aliveRef.current) return
        setSaving(false)
        setNotice({ tone: 'danger', messageKey: 'account.oss.notice.saveFailed' })
        return
      }
      if (!aliveRef.current) return
      setSaving(false)
      if (result.ok) {
        setNotice({ tone: 'info', messageKey: 'account.oss.notice.saveSuccess' })
        await load()
        return
      }
      setNotice({
        tone: result.kind === 'unavailable' ? 'warning' : 'danger',
        messageKey: 'account.oss.notice.saveFailed',
        detail: result.message,
      })
    })()
  }, [draft, ports, probing, saving, load, settings])

  const test = useCallback(() => {
    if (saving || probing) return
    setProbing(true)
    setNotice(null)
    void (async () => {
      let next: AccountUserOSSProbe | null
      try {
        next = await ports.testUserOSS()
      } catch {
        if (!aliveRef.current) return
        setProbing(false)
        setNotice({ tone: 'danger', messageKey: 'account.oss.notice.probeUnavailable' })
        return
      }
      if (!aliveRef.current) return
      setProbing(false)
      if (next === null) {
        setNotice({ tone: 'warning', messageKey: 'account.oss.notice.probeUnavailable' })
        return
      }
      setProbe(next)
      if (next.ok) {
        setNotice({
          tone: 'info',
          messageKey: 'account.oss.notice.probeSuccess',
          params: { testedAt: next.testedAt },
        })
      } else {
        setNotice({
          tone: 'danger',
          messageKey:
            next.reason === 'skipped'
              ? 'account.oss.notice.probeSkipped'
              : 'account.oss.notice.probeFailed',
          detail: next.message,
        })
      }
    })()
  }, [ports, probing, saving])

  return {
    status,
    settings,
    draft,
    dirty,
    saving,
    probing,
    probe,
    notice,
    patch,
    reset,
    save,
    test,
    reload: load,
  }
}
