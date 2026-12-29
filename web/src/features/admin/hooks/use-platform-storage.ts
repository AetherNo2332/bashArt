import { useCallback, useEffect, useRef, useState } from 'react'
import type { MessageKey } from '@/i18n'
import { useLeaveGuard } from '@/shared/hooks/use-leave-guard'
import type { AdminPorts } from '../model/ports'
import {
  resetDraftForDriver,
  validateStorageDraft,
  type StorageDraftErrors,
} from '../model/storage-validation'
import type {
  AdminPlatformStorageConfig,
  AdminPlatformStorageDraft,
  AdminPlatformStorageProbe,
} from '../model/types'

/** 平台存储配置页 Notice 描述符；文案在渲染期经 `t(messageKey)` 求值，不落译文。 */
export interface PlatformStorageNotice {
  tone: 'info' | 'warning' | 'danger'
  messageKey: MessageKey
  /** 渲染期插值参数（自检摘要 / 字节数等）。 */
  params?: Record<string, string | number>
  /** 分类化后端原因（可选），附在译文后展示。 */
  detail?: string
}

type LoadStatus = 'loading' | 'ready' | 'unavailable'

/** 凭证字段（留空表示保留既有密封凭证，不参与 dirty 比较）。 */
const SECRET_KEYS = ['accessKeyID', 'accessKeySecret', 'sessionToken'] as const
const SECRET_KEY_SET: ReadonlySet<string> = new Set(SECRET_KEYS)

/** 缺省零值基线：读取未完成 / 未接通前，草稿初始化为空驱动。 */
const EMPTY_CONFIG: AdminPlatformStorageConfig = {
  driver: '',
  bucket: '',
  endpoint: '',
  region: '',
  pathPrefix: '',
  publicBaseURL: '',
  cdnBaseURL: '',
  cdnAuthMode: '',
  requireCDN: false,
  allowPrivateProxy: false,
  pathStyle: false,
  s3Preset: '',
  hasAccessKeySecret: false,
  hasSessionToken: false,
  testedDigest: '',
  testedAt: '',
  revision: 0,
  updatedBy: '',
  updatedAt: '',
}

/** 从 masked 基线投影一份可编辑草稿；凭证留空，待保存时由后端决定保留或覆盖。 */
function draftFromConfig(config: AdminPlatformStorageConfig): AdminPlatformStorageDraft {
  return {
    driver: config.driver,
    bucket: config.bucket,
    endpoint: config.endpoint,
    region: config.region,
    pathPrefix: config.pathPrefix,
    publicBaseURL: config.publicBaseURL,
    cdnBaseURL: config.cdnBaseURL,
    cdnAuthMode: config.cdnAuthMode,
    requireCDN: config.requireCDN,
    allowPrivateProxy: config.allowPrivateProxy,
    pathStyle: config.pathStyle,
    s3Preset: config.s3Preset,
    accessKeyID: '',
    accessKeySecret: '',
    sessionToken: '',
  }
}

/** 非凭证字段逐字段比较；凭证留空与既有密封凭证不算改动。 */
function isDirty(draft: AdminPlatformStorageDraft, baseline: AdminPlatformStorageConfig): boolean {
  const base = draftFromConfig(baseline)
  for (const key of Object.keys(draft) as (keyof AdminPlatformStorageDraft)[]) {
    if (SECRET_KEY_SET.has(key)) continue
    if (draft[key] !== base[key]) return true
  }
  return false
}

export interface PlatformStorageController {
  status: LoadStatus
  config: AdminPlatformStorageConfig | null
  draft: AdminPlatformStorageDraft
  dirty: boolean
  saving: boolean
  probing: boolean
  probe: AdminPlatformStorageProbe | null
  notice: PlatformStorageNotice | null
  errors: StorageDraftErrors
  patch: <K extends keyof AdminPlatformStorageDraft>(
    key: K,
    value: AdminPlatformStorageDraft[K],
  ) => void
  changeDriver: (nextDriver: string) => void
  reset: () => void
  save: () => void
  test: () => void
  reload: () => void
}

/**
 * 平台存储配置管理面 hook（B18c / 后端 B9b）：
 *
 * - 读轴：`ports.getPlatformStorageConfig()` 拉 masked 配置；未接通 / 失败落 unavailable，不造假基线；
 * - 草稿：本地编辑投影，凭证留空保留既有密封凭证；非凭证字段与基线比对出 dirty；
 * - 离开保护：dirty 期间由 `useLeaveGuard` 拦截浏览器原生离开；
 * - 写轴：`ports.savePlatformStorageConfig(draft, revision)` 做 CAS 保存，冲突 / 不可用 / 校验失败
 *   按分类 kind 落 Notice，不伪造成功；成功后重读 masked 基线刷新 revision 与自检结论；
 * - 自检：`ports.testPlatformStorageConfig(draft)` 用草稿合并既有凭证跑一轮写 → 读回 → 删，
 *   结论不落库；失败 / 不可用保留后端原因。
 */
export function usePlatformStorage(ports: AdminPorts): PlatformStorageController {
  const [status, setStatus] = useState<LoadStatus>('loading')
  const [config, setConfig] = useState<AdminPlatformStorageConfig | null>(null)
  const [draft, setDraft] = useState<AdminPlatformStorageDraft>(() => draftFromConfig(EMPTY_CONFIG))
  const [saving, setSaving] = useState(false)
  const [probing, setProbing] = useState(false)
  const [probe, setProbe] = useState<AdminPlatformStorageProbe | null>(null)
  const [notice, setNotice] = useState<PlatformStorageNotice | null>(null)
  const aliveRef = useRef(true)

  useEffect(() => {
    // StrictMode 会挂载 → 清理 → 再挂载：每次挂载都要复位存活标记，
    // 否则首次清理置 false 后异步读轴结果全被丢弃，页面永久停在加载态。
    aliveRef.current = true
    return () => {
      aliveRef.current = false
    }
  }, [])

  const load = useCallback(async (keepNotice: boolean) => {
    if (!keepNotice) {
      setStatus('loading')
      setNotice(null)
    }
    let next: AdminPlatformStorageConfig | null
    try {
      next = await ports.getPlatformStorageConfig()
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
    setConfig(next)
    setDraft(draftFromConfig(next))
    setProbe(null)
    setStatus('ready')
  }, [ports])

  useEffect(() => {
    void load(false)
  }, [load])

  const dirty = config !== null && isDirty(draft, config)
  useLeaveGuard(dirty)

  // 草稿形状预检：基线未接通前无可校验基线，错误表为空；提交前复用同一纯函数。
  const errors: StorageDraftErrors =
    config !== null ? validateStorageDraft(draft, config) : {}

  const patch = useCallback(
    <K extends keyof AdminPlatformStorageDraft>(key: K, value: AdminPlatformStorageDraft[K]) => {
      setDraft((current) => ({ ...current, [key]: value }))
    },
    [],
  )

  const changeDriver = useCallback((nextDriver: string) => {
    setDraft((current) => resetDraftForDriver(current, nextDriver))
  }, [])

  const reset = useCallback(() => {
    if (config === null) return
    setDraft(draftFromConfig(config))
    setNotice(null)
  }, [config])

  const save = useCallback(() => {
    if (config === null || saving || probing) return
    if (Object.keys(validateStorageDraft(draft, config)).length > 0) {
      setNotice({ tone: 'danger', messageKey: 'admin.platformStorage.notice.invalid' })
      return
    }
    setSaving(true)
    setNotice(null)
    void (async () => {
      let result
      try {
        result = await ports.savePlatformStorageConfig(draft, config.revision)
      } catch {
        if (!aliveRef.current) return
        setSaving(false)
        setNotice({ tone: 'danger', messageKey: 'admin.platformStorage.notice.saveFailed' })
        return
      }
      if (!aliveRef.current) return
      setSaving(false)
      if (result.ok) {
        setNotice({ tone: 'info', messageKey: 'admin.platformStorage.notice.saveSuccess' })
        await load(true)
        return
      }
      const tone = result.kind === 'conflict' ? 'warning' : result.kind === 'unavailable' ? 'warning' : 'danger'
      setNotice({
        tone,
        messageKey:
          result.kind === 'conflict'
            ? 'admin.platformStorage.notice.conflict'
            : 'admin.platformStorage.notice.saveFailed',
        detail: result.message,
      })
    })()
  }, [config, draft, ports, probing, saving, load])

  const test = useCallback(() => {
    if (config === null || saving || probing) return
    if (Object.keys(validateStorageDraft(draft, config)).length > 0) {
      setNotice({ tone: 'danger', messageKey: 'admin.platformStorage.notice.invalid' })
      return
    }
    setProbing(true)
    setNotice(null)
    void (async () => {
      let next: AdminPlatformStorageProbe | null
      try {
        next = await ports.testPlatformStorageConfig(draft)
      } catch {
        if (!aliveRef.current) return
        setProbing(false)
        setNotice({ tone: 'danger', messageKey: 'admin.platformStorage.notice.probeUnavailable' })
        return
      }
      if (!aliveRef.current) return
      setProbing(false)
      if (next === null) {
        setNotice({ tone: 'warning', messageKey: 'admin.platformStorage.notice.probeUnavailable' })
        return
      }
      setProbe(next)
      if (next.ok) {
        setNotice({
          tone: 'info',
          messageKey: 'admin.platformStorage.notice.probeSuccess',
          params: { digest: next.digest, bytes: next.bytes },
        })
      } else {
        setNotice({
          tone: 'danger',
          messageKey:
            next.reason === 'skipped'
              ? 'admin.platformStorage.notice.probeSkipped'
              : 'admin.platformStorage.notice.probeFailed',
          detail: next.message,
        })
      }
    })()
  }, [config, draft, ports, probing, saving])

  const reload = useCallback(() => {
    void load(false)
  }, [load])

  return {
    status,
    config,
    draft,
    dirty,
    saving,
    probing,
    probe,
    notice,
    errors,
    patch,
    changeDriver,
    reset,
    save,
    test,
    reload,
  }
}
