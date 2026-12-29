import * as Dialog from '@radix-ui/react-dialog'
import { useEffect, useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { cn } from '@/shared/ui/cn'
import { Notice } from '@/shared/ui/notice'
import { UserStoragePanel } from '../user-storage-panel'
import type { AdminPorts } from '../../model/ports'
import type { AdminCurrentActor, AdminUserDetailView } from '../../model/types'
import { isSelfTarget } from '../../model/user-form-guards'
import { PromoterHint } from '../promoter/promoter-hint'
import { UserPromoterTab } from '../promoter/user-promoter-tab'
import { useUserPromoter } from '../promoter/use-user-promoter'
import { AuditEventsTab } from '../user-detail/audit-events-tab'
import { CreditAdjustDialog } from '../user-detail/credit-adjust-dialog'
import { CreditLedgerTab } from '../user-detail/credit-ledger-tab'
import { UserTasksTab } from '../user-detail/user-tasks-tab'
import { UserStoragePanel } from '../user-storage-panel'

type DetailTab =
  | 'overview'
  | 'promoter'
  | 'storage'
  | 'creditLedger'
  | 'tasks'
  | 'storage'
  | 'audit'
  | 'adminActions'

const TABS: ReadonlyArray<{ id: DetailTab; labelKey: MessageKey }> = [
  { id: 'overview', labelKey: 'admin.users.detail.tab.overview' },
  { id: 'promoter', labelKey: 'admin.users.detail.tab.promoter' },
  { id: 'storage', labelKey: 'admin.config.user-storage.title' },
  { id: 'creditLedger', labelKey: 'admin.users.detail.tab.creditLedger' },
  { id: 'tasks', labelKey: 'admin.users.detail.tab.tasks' },
  { id: 'storage', labelKey: 'admin.users.detail.tab.storage' },
  { id: 'audit', labelKey: 'admin.users.detail.tab.audit' },
  { id: 'adminActions', labelKey: 'admin.users.detail.tab.adminActions' },
]

interface NoticeState {
  tone: 'info' | 'danger'
  text: string
}

/**
 * 用户详情抽屉：Tab 导航（概览 / 推广人 / 积分流水 / 生成任务 / 存储 / 审计事件 / 管理操作）。
 *
 * 概览与联邦绑定保留，推广人继续消费既有子包；积分流水 / 任务 / 存储 / 审计各自经 AdminPorts
 * 对应读端口取数，未接通显示明确不可用空态，不造假投影；管理操作提供两步调额与启停动作。
 */
export function UserDetailDrawer(props: {
  userId: string | null
  /** 当前会话管理员快照（装配层注入）；缺省视为非自我。 */
  currentActor?: AdminCurrentActor
  onClose: () => void
  ports: AdminPorts
}) {
  const t = useT()
  const { userId, currentActor, onClose, ports } = props
  const [detail, setDetail] = useState<AdminUserDetailView | null>(null)
  const [loading, setLoading] = useState(false)
  const [failed, setFailed] = useState(false)
  const [tab, setTab] = useState<DetailTab>('overview')
  const [adjustOpen, setAdjustOpen] = useState(false)
  const [actionNotice, setActionNotice] = useState<NoticeState | null>(null)
  const [actionSubmitting, setActionSubmitting] = useState(false)
  const [reloadTick, setReloadTick] = useState(0)
  const promoterState = useUserPromoter(ports, userId)

  useEffect(() => {
    if (userId === null) {
      setDetail(null)
      setFailed(false)
      return
    }
    setTab('overview')
    setAdjustOpen(false)
    setActionNotice(null)
  }, [userId])

  useEffect(() => {
    if (userId === null) {
      setDetail(null)
      setFailed(false)
      return
    }
    let cancelled = false
    setLoading(true)
    setFailed(false)
    ports
      .getUserDetail(userId)
      .then((result) => {
        if (cancelled) return
        setDetail(result)
        setLoading(false)
      })
      .catch(() => {
        if (cancelled) return
        setFailed(true)
        setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [ports, userId, reloadTick])

  if (userId === null) return null

  const facts: Array<[string, string]> = [
    [t('admin.users.detail.username'), detail?.username ?? ''],
    [t('admin.users.detail.email'), detail?.email ?? ''],
    [t('admin.users.detail.phone'), detail?.phone ?? ''],
    [t('admin.users.detail.role'), detail?.role ?? ''],
    [t('admin.users.detail.status'), detail?.status ?? ''],
    [t('admin.users.detail.provider' as MessageKey), detail?.provider ?? ''],
    [t('admin.users.detail.group'), detail?.userGroup ?? ''],
    [t('admin.users.detail.createdAt'), detail?.createdAt ?? ''],
    [t('admin.users.detail.lastLoginAt'), detail?.lastLoginAt ?? ''],
  ]

  const isDisabled = detail?.status === 'disabled'
  const selfTarget = isSelfTarget(currentActor, userId ?? '')
  const targetName = detail?.displayName || detail?.username || userId

  const runStatusAction = async () => {
    if (actionSubmitting || detail === null) return
    setActionSubmitting(true)
    setActionNotice(null)
    try {
      // 当前 AdminUserUpdateDraft 要求带齐字段；从详情投影回传原值，仅把 status 切为 active。
      const result = isDisabled
        ? await ports.updateUser(userId, {
            displayName: detail.displayName || detail.username,
            role: detail.role,
            status: 'active',
            userGroup: detail.userGroup,
            isPromoter: detail.isPromoter,
          })
        : await ports.disableUser(userId)
      setActionSubmitting(false)
      if (result.ok) {
        setActionNotice({
          tone: 'info',
          text: isDisabled ? t('admin.users.enableSuccess') : t('admin.users.disableSuccess'),
        })
        setReloadTick((tick) => tick + 1)
      } else {
        setActionNotice({
          tone: 'danger',
          text: result.message || t('admin.users.detail.adminActions.actionFailed'),
        })
      }
    } catch (err) {
      setActionSubmitting(false)
      const classified = err as Partial<{ message: string }>
      setActionNotice({
        tone: 'danger',
        text: classified.message || t('admin.users.detail.adminActions.actionFailed'),
      })
    }
  }

  return (
    <Dialog.Root open onOpenChange={(next) => (next ? undefined : onClose())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content
          className={cn(
            'fixed right-0 top-0 z-modal flex h-full flex-col gap-3 border-l border-line bg-elevated shadow-xl',
            tab === 'storage' ? 'w-[min(880px,calc(100vw-2rem))]' : 'w-[min(420px,calc(100vw-2rem))]',
          )}
        >
          <Dialog.Title className="px-4 pt-3 text-heading font-semibold text-fg">
            {t('admin.users.detail.title')}
          </Dialog.Title>

          <div role="tablist" aria-label={t('admin.users.detail.title')} className="grid grid-cols-4 gap-1 px-4">
            {TABS.map((item) => (
              <Button
                key={item.id}
                role="tab"
                aria-selected={tab === item.id}
                variant="ghost"
                size="sm"
                onClick={() => setTab(item.id)}
              >
                {t(item.labelKey)}
              </Button>
            ))}
          </div>

          <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-4 py-3">
            {loading && tab === 'overview' ? <p className="text-caption text-muted">{t('admin.users.detail.loading')}</p> : null}
            {failed && tab === 'overview' ? <Notice tone="danger">{t('admin.users.detail.loadFailed')}</Notice> : null}

            {tab === 'overview' ? (
              <>
                {detail && !loading ? (
                  <dl className="flex flex-col gap-2">
                    {facts.map(([label, value]) => (
                      <div key={label} className="flex items-start justify-between gap-4">
                        <dt className="text-caption text-muted">{label}</dt>
                        <dd className="text-ui text-fg">{value || '—'}</dd>
                      </div>
                    ))}
                    <div className="flex items-start justify-between gap-4">
                      <dt className="text-caption text-muted">{t('admin.users.detail.promoter')}</dt>
                      <dd className="text-ui text-fg">{detail.isPromoter ? t('admin.common.yes') : t('admin.common.no')}</dd>
                    </div>
                    <div className="flex items-start justify-between gap-4">
                      <dt className="text-caption text-muted">{t('admin.users.detail.emailVerified')}</dt>
                      <dd className="text-ui text-fg">{detail.emailVerified ? t('admin.common.yes') : t('admin.common.no')}</dd>
                    </div>
                  </dl>
                ) : null}

                {detail && detail.identities.length > 0 ? (
                  <section className="flex flex-col gap-2">
                    <h3 className="text-ui font-medium text-fg">{t('admin.users.detail.identities')}</h3>
                    {detail.identities.map((binding) => (
                      <div key={`${binding.provider}:${binding.subject}`} className="rounded-md border border-line bg-surface px-3 py-2">
                        <p className="text-ui text-fg">{binding.provider}</p>
                        <p className="text-caption text-muted">{binding.subject}</p>
                        {binding.providerUsername ? (
                          <p className="text-caption text-muted">{binding.providerUsername}</p>
                        ) : null}
                      </div>
                    ))}
                  </section>
                ) : null}

                {detail && detail.identities.length === 0 ? (
                  <p className="text-caption text-muted">{t('admin.users.detail.noIdentities')}</p>
                ) : null}
              </>
            ) : null}

            {tab === 'promoter' ? (
              <section className="flex flex-col gap-2">
                <h3 className="text-ui font-medium text-fg">{t('admin.promoter.section.title')}</h3>
                <PromoterHint settings={promoterState.settings} />
                <UserPromoterTab state={promoterState} />
              </section>
            ) : null}

            {tab === 'storage' ? (
              <div className="flex flex-col gap-3">
                <div className="flex items-center justify-between gap-3 rounded-md border border-line bg-surface px-3 py-2">
                  <span className="text-caption text-muted">{t('admin.userStorage.targetUser.label')}</span>
                  <code className="font-mono text-caption text-fg">{userId}</code>
                </div>
                <UserStoragePanel key={userId} ports={ports} initialUserId={userId} />
              </div>
            ) : null}
            {tab === 'creditLedger' ? <CreditLedgerTab userId={userId} ports={ports} /> : null}
            {tab === 'tasks' ? <UserTasksTab userId={userId} ports={ports} /> : null}
            {tab === 'storage' ? <UserStoragePanel userId={userId} ports={ports} /> : null}
            {tab === 'audit' ? <AuditEventsTab userId={userId} ports={ports} /> : null}

            {tab === 'adminActions' ? (
              <section className="flex flex-col gap-3">
                <h3 className="text-ui font-medium text-fg">{t('admin.users.detail.adminActions.title')}</h3>
                <p className="text-caption text-muted">{t('admin.users.detail.adminActions.creditHint')}</p>
                <div>
                  <Button variant="default" size="sm" onClick={() => setAdjustOpen(true)}>
                    {t('admin.action.adjustCredit')}
                  </Button>
                </div>
                <div className="flex flex-col gap-2 rounded-md border border-line bg-surface px-3 py-2">
                  <p className="text-caption text-muted">
                    {t('admin.users.detail.adminActions.statusHint', { status: detail?.status ?? '' })}
                  </p>
                  <div>
                    {isDisabled ? (
                      <Button
                        variant="outline"
                        size="sm"
                        disabled={actionSubmitting || detail === null}
                        onClick={() => void runStatusAction()}
                      >
                        {t('admin.action.enable')}
                      </Button>
                    ) : (
                      <Button
                        variant="danger"
                        size="sm"
                        disabled={actionSubmitting || detail === null || selfTarget}
                        onClick={() => void runStatusAction()}
                      >
                        {t('admin.action.disable')}
                      </Button>
                    )}
                  </div>
                  {selfTarget ? (
                    <p className="text-caption text-muted">{t('admin.users.field.selfEditHint' as MessageKey)}</p>
                  ) : null}
                </div>
                {actionNotice ? <Notice tone={actionNotice.tone}>{actionNotice.text}</Notice> : null}
              </section>
            ) : null}
          </div>
        </Dialog.Content>
      </Dialog.Portal>

      <CreditAdjustDialog
        open={adjustOpen}
        userId={userId}
        userName={targetName}
        ports={ports}
        onClose={() => setAdjustOpen(false)}
        onSuccess={() => setReloadTick((tick) => tick + 1)}
      />
    </Dialog.Root>
  )
}
