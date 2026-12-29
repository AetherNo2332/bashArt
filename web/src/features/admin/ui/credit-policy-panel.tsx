import { useCallback, useEffect, useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { InputNumber } from '@/shared/ui/input-number'
import { Notice } from '@/shared/ui/notice'
import { Switch } from '@/shared/ui/switch'
import type { AdminPorts } from '../model/ports'

interface CreditPolicyDraft {
  signupBonusMicrocredits: number
  checkinBonusMicrocredits: number
  enabled: boolean
  dailyCheckinEnabled: boolean
}

type CreditPolicyNotice = {
  tone: 'info' | 'warning' | 'danger'
  text: string
}

/**
 * 后台积分发放策略面板（挂在 `credit-operations` 列表顶部）：
 * 读写 `billing/admin/credit-policy` 与 `/reset`，携带 CAS `expectedRevision`；
 * 未接通 / 读取失败诚实展示不可用提示，不造假默认提交。
 */
export function CreditPolicyPanel(props: { ports: AdminPorts }) {
  const t = useT()
  const { ports } = props
  const [draft, setDraft] = useState<CreditPolicyDraft | null>(null)
  const [revision, setRevision] = useState<number>(0)
  const [loading, setLoading] = useState(true)
  const [loadFailed, setLoadFailed] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [notice, setNotice] = useState<CreditPolicyNotice | null>(null)

  const load = useCallback(async () => {
    setLoading(true)
    setLoadFailed(false)
    try {
      const snapshot = await ports.getCreditPolicy()
      if (snapshot === null) {
        setDraft(null)
        setLoadFailed(true)
      } else {
        setDraft({ ...snapshot.policy })
        setRevision(snapshot.revision)
      }
    } catch {
      setDraft(null)
      setLoadFailed(true)
    } finally {
      setLoading(false)
    }
  }, [ports])

  useEffect(() => {
    void load()
  }, [load])

  const handleSave = async () => {
    if (draft === null || submitting) return
    setSubmitting(true)
    setNotice(null)
    const result = await ports.saveCreditPolicy(draft, revision)
    setSubmitting(false)
    if (result.ok) {
      if (result.revision !== null) setRevision(result.revision)
      setNotice({ tone: 'info', text: t('admin.creditPolicy.notice.saved') })
      void load()
    } else if (result.kind === 'conflict') {
      setNotice({ tone: 'warning', text: t('admin.creditPolicy.notice.conflict') })
    } else {
      setNotice({
        tone: 'danger',
        text: `${t('admin.creditPolicy.notice.saveFailed')}${result.message ? ` · ${result.message}` : ''}`,
      })
    }
  }

  const handleReset = async () => {
    if (submitting) return
    setSubmitting(true)
    setNotice(null)
    const result = await ports.resetCreditPolicy(revision)
    setSubmitting(false)
    if (result.ok) {
      setNotice({ tone: 'info', text: t('admin.creditPolicy.notice.reset') })
      void load()
    } else if (result.kind === 'conflict') {
      setNotice({ tone: 'warning', text: t('admin.creditPolicy.notice.conflict') })
    } else {
      setNotice({
        tone: 'danger',
        text: `${t('admin.creditPolicy.notice.saveFailed')}${result.message ? ` · ${result.message}` : ''}`,
      })
    }
  }

  return (
    <section className="flex flex-col gap-3 rounded-md border border-line bg-surface p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h3 className="text-ui font-semibold text-fg">{t('admin.creditPolicy.title')}</h3>
          <p className="text-caption text-muted">{t('admin.creditPolicy.description')}</p>
        </div>
        <span className="font-mono text-caption text-muted">rev {revision}</span>
      </div>

      {loading ? <p className="text-caption text-muted">{t('admin.creditPolicy.loading')}</p> : null}
      {!loading && loadFailed ? (
        <Notice tone="warning">{t('admin.creditPolicy.loadFailed')}</Notice>
      ) : null}
      {notice ? <Notice tone={notice.tone}>{notice.text}</Notice> : null}

      {!loading && draft !== null ? (
        <>
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
            <label className="flex items-center justify-between gap-2 rounded-md border border-line bg-app px-3 py-2">
              <span className="text-caption text-fg">{t('admin.creditPolicy.field.enabled')}</span>
              <Switch
                checked={draft.enabled}
                disabled={submitting}
                onCheckedChange={(enabled) => setDraft({ ...draft, enabled })}
              />
            </label>
            <label className="flex items-center justify-between gap-2 rounded-md border border-line bg-app px-3 py-2">
              <span className="text-caption text-fg">
                {t('admin.creditPolicy.field.dailyCheckinEnabled')}
              </span>
              <Switch
                checked={draft.dailyCheckinEnabled}
                disabled={submitting}
                onCheckedChange={(dailyCheckinEnabled) =>
                  setDraft({ ...draft, dailyCheckinEnabled })
                }
              />
            </label>
            <label className="flex flex-col gap-1">
              <span className="text-caption text-muted">
                {t('admin.creditPolicy.field.signupBonus')}
              </span>
              <InputNumber
                value={draft.signupBonusMicrocredits}
                min={0}
                disabled={submitting}
                onChange={(value) =>
                  setDraft({ ...draft, signupBonusMicrocredits: value ?? 0 })
                }
              />
            </label>
            <label className="flex flex-col gap-1">
              <span className="text-caption text-muted">
                {t('admin.creditPolicy.field.checkinBonus')}
              </span>
              <InputNumber
                value={draft.checkinBonusMicrocredits}
                min={0}
                disabled={submitting}
                onChange={(value) =>
                  setDraft({ ...draft, checkinBonusMicrocredits: value ?? 0 })
                }
              />
            </label>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Button variant="default" size="sm" disabled={submitting} onClick={() => void handleSave()}>
              {t('admin.common.save')}
            </Button>
            <Button variant="outline" size="sm" disabled={submitting} onClick={() => void handleReset()}>
              {t('admin.creditPolicy.action.reset')}
            </Button>
            <Button variant="ghost" size="sm" disabled={submitting} onClick={() => void load()}>
              {t('admin.feedbacks.action.refresh')}
            </Button>
          </div>
        </>
      ) : null}
    </section>
  )
}
