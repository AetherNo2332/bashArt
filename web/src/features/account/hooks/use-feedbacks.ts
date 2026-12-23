import { useCallback, useEffect, useRef, useState } from 'react'
import type { MessageKey } from '@/i18n'
import type { AccountPorts } from '../model/ports'
import type { FeedbackDraft, FeedbackItem, FeedbackStatus } from '../model/types'
import { validateFeedbackDraft, type FeedbackDraftErrors } from '../model/validation'

export type FeedbackFilter = 'all' | FeedbackStatus
export type FeedbackLoadStatus = 'loading' | 'ready' | 'error'

/** 反馈提交提示描述符；渲染期经 `t(messageKey)` 求值，不落译文。 */
export interface FeedbackNotice {
  tone: 'info' | 'warning' | 'danger'
  messageKey: MessageKey
  detail?: string
}

export interface FeedbackLoadError {
  kind: string
  message: string
}

const DEFAULT_PAGE_SIZE = 50

const INITIAL_DRAFT: FeedbackDraft = {
  category: 'bug',
  title: '',
  content: '',
}

const ERROR_MESSAGE_KEY: Record<string, MessageKey> = {
  invalid: 'account.feedback.error.invalid',
  unauthenticated: 'account.feedback.error.unauthenticated',
  forbidden: 'account.feedback.error.forbidden',
  unavailable: 'account.feedback.error.unavailable',
  network: 'account.feedback.error.network',
}

/** 分类化错误 kind → 文案 key；未知 kind 退回传入的兜底 key。 */
export function resolveFeedbackErrorKey(kind: string, fallback: MessageKey): MessageKey {
  return ERROR_MESSAGE_KEY[kind] ?? fallback
}

export interface FeedbacksController {
  filter: FeedbackFilter
  status: FeedbackLoadStatus
  items: FeedbackItem[]
  total: number
  loadError: FeedbackLoadError | null
  draft: FeedbackDraft
  fieldErrors: FeedbackDraftErrors
  submitting: boolean
  notice: FeedbackNotice | null
  setFilter: (next: FeedbackFilter) => void
  patchDraft: <K extends keyof FeedbackDraft>(key: K, value: FeedbackDraft[K]) => void
  reload: () => void
  submit: () => Promise<void>
}

/**
 * 我的反馈 hook：本人记录分页查询、状态筛选、错误 / 重试态与新建提交。
 *
 * - 列表失败显式落 `status = 'error'` 与分类化 `loadError`，绝不伪装成空态；
 * - 提交失败保留草稿内容并落危险 / 警告 Notice，不伪造成功回执；
 * - 提交成功后清空标题与正文并刷新列表；若当前筛选与新条目状态不符则切回 `all`。
 */
export function useFeedbacks(ports: AccountPorts): FeedbacksController {
  const [filter, setFilterState] = useState<FeedbackFilter>('all')
  const [status, setStatus] = useState<FeedbackLoadStatus>('loading')
  const [items, setItems] = useState<FeedbackItem[]>([])
  const [total, setTotal] = useState(0)
  const [loadError, setLoadError] = useState<FeedbackLoadError | null>(null)
  const [draft, setDraft] = useState<FeedbackDraft>(INITIAL_DRAFT)
  const [fieldErrors, setFieldErrors] = useState<FeedbackDraftErrors>({})
  const [submitting, setSubmitting] = useState(false)
  const [notice, setNotice] = useState<FeedbackNotice | null>(null)

  const aliveRef = useRef(true)
  const seqRef = useRef(0)
  const abortRef = useRef<AbortController | null>(null)

  useEffect(() => {
    aliveRef.current = true
    return () => {
      aliveRef.current = false
      abortRef.current?.abort()
    }
  }, [])

  const load = useCallback(
    async (targetFilter: FeedbackFilter) => {
      abortRef.current?.abort()
      const controller = new AbortController()
      abortRef.current = controller
      const seq = seqRef.current + 1
      seqRef.current = seq

      setStatus('loading')
      setLoadError(null)

      const query =
        targetFilter === 'all'
          ? { page: 1, pageSize: DEFAULT_PAGE_SIZE }
          : { page: 1, pageSize: DEFAULT_PAGE_SIZE, status: targetFilter }

      let result
      try {
        result = await ports.listFeedbacks(query, controller.signal)
      } catch {
        if (!aliveRef.current || seq !== seqRef.current || controller.signal.aborted) return
        setItems([])
        setTotal(0)
        setLoadError({ kind: 'unknown', message: '' })
        setStatus('error')
        return
      }

      if (!aliveRef.current || seq !== seqRef.current || controller.signal.aborted) return
      if (!result.ok) {
        if (result.kind === 'aborted') return
        setItems([])
        setTotal(0)
        setLoadError({ kind: result.kind, message: result.message })
        setStatus('error')
        return
      }

      setItems(result.items)
      setTotal(result.total)
      setLoadError(null)
      setStatus('ready')
    },
    [ports],
  )

  useEffect(() => {
    void load(filter)
  }, [filter, load])

  const setFilter = useCallback((next: FeedbackFilter) => {
    setFilterState(next)
  }, [])

  const reload = useCallback(() => {
    void load(filter)
  }, [filter, load])

  const patchDraft = useCallback(
    <K extends keyof FeedbackDraft>(key: K, value: FeedbackDraft[K]) => {
      setDraft((current) => ({ ...current, [key]: value }))
      if (key === 'title' || key === 'content') {
        const fieldKey: 'title' | 'content' = key
        setFieldErrors((current) => {
          if (!current[fieldKey]) return current
          const next = { ...current }
          delete next[fieldKey]
          return next
        })
      }
    },
    [],
  )

  const submit = useCallback(async () => {
    if (submitting) return
    const errors = validateFeedbackDraft(draft)
    if (errors.title || errors.content) {
      setFieldErrors(errors)
      setNotice(null)
      return
    }

    setFieldErrors({})
    setSubmitting(true)
    setNotice(null)

    const payload: FeedbackDraft = {
      category: draft.category,
      title: draft.title.trim(),
      content: draft.content.trim(),
    }

    let result
    try {
      result = await ports.submitFeedback(payload)
    } catch {
      if (!aliveRef.current) return
      setSubmitting(false)
      setNotice({ tone: 'danger', messageKey: 'account.feedback.submitFailed' })
      return
    }

    if (!aliveRef.current) return
    setSubmitting(false)

    if (!result.ok) {
      setNotice({
        tone: result.kind === 'unavailable' ? 'warning' : 'danger',
        messageKey: resolveFeedbackErrorKey(result.kind, 'account.feedback.submitFailed'),
        detail: result.message || undefined,
      })
      return
    }

    setDraft((current) => ({ ...current, title: '', content: '' }))
    setNotice({ tone: 'info', messageKey: 'account.feedback.submitSuccess' })
    if (filter === 'all' || filter === result.item.status) {
      await load(filter)
    } else {
      setFilterState('all')
    }
  }, [draft, filter, load, ports, submitting])

  return {
    filter,
    status,
    items,
    total,
    loadError,
    draft,
    fieldErrors,
    submitting,
    notice,
    setFilter,
    patchDraft,
    reload,
    submit,
  }
}
