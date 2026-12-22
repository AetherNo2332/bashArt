import * as Dialog from '@radix-ui/react-dialog'
import { useEffect, useState } from 'react'
import { useT } from '@/i18n/react'
import { Notice } from '@/shared/ui/notice'
import type { AdminPorts } from '../../model/ports'
import type { AdminUserDetailView } from '../../model/types'
import { PromoterHint } from '../promoter/promoter-hint'
import { UserPromoterTab } from '../promoter/user-promoter-tab'
import { useUserPromoter } from '../promoter/use-user-promoter'

/**
 * 用户详情抽屉：概览 + 联邦绑定。账本 / 存储 / 任务 / 审计等分域子页签
 * 对应合同尚未在本域接通，抽屉内保留明确占位，不造假投影。
 */
export function UserDetailDrawer(props: {
  userId: string | null
  onClose: () => void
  ports: AdminPorts
}) {
  const t = useT()
  const { userId, onClose, ports } = props
  const [detail, setDetail] = useState<AdminUserDetailView | null>(null)
  const [loading, setLoading] = useState(false)
  const [failed, setFailed] = useState(false)
  const promoterState = useUserPromoter(ports, userId)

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
  }, [ports, userId])

  if (userId === null) return null

  const facts: Array<[string, string]> = [
    [t('admin.users.detail.username'), detail?.username ?? ''],
    [t('admin.users.detail.email'), detail?.email ?? ''],
    [t('admin.users.detail.phone'), detail?.phone ?? ''],
    [t('admin.users.detail.role'), detail?.role ?? ''],
    [t('admin.users.detail.status'), detail?.status ?? ''],
    [t('admin.users.detail.group'), detail?.userGroup ?? ''],
    [t('admin.users.detail.createdAt'), detail?.createdAt ?? ''],
    [t('admin.users.detail.lastLoginAt'), detail?.lastLoginAt ?? ''],
  ]

  return (
    <Dialog.Root open onOpenChange={(next) => (next ? undefined : onClose())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content className="fixed right-0 top-0 z-modal flex h-full w-[min(420px,calc(100vw-2rem))] flex-col gap-3 border-l border-line bg-elevated shadow-xl">
          <Dialog.Title className="px-4 pt-3 text-heading font-semibold text-fg">
            {t('admin.users.detail.title')}
          </Dialog.Title>

          <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-4 py-3">
            {loading ? <p className="text-caption text-muted">{t('admin.users.detail.loading')}</p> : null}
            {failed ? <Notice tone="danger">{t('admin.users.detail.loadFailed')}</Notice> : null}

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

            <section className="flex flex-col gap-2">
              <h3 className="text-ui font-medium text-fg">{t('admin.promoter.section.title')}</h3>
              <PromoterHint settings={promoterState.settings} />
              <UserPromoterTab state={promoterState} />
            </section>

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

            <Notice tone="warning">{t('admin.users.detail.subpanelsPending')}</Notice>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
