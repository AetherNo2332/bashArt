import { useState } from 'react'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { useT } from '@/i18n/react'
import { formatDateTime } from '@/i18n/index'
import { createUnavailableShortplayPorts } from '../api/unavailable-ports'
import { useShortplayList } from '../hooks/use-shortplay-list'
import type { ShortplayPorts } from '../model/ports'
import { EmptyState } from './empty-state'
import { GapBanner } from './gap-banner'
import { ShortplayCard } from './shortplay-card'

/** 列表页装配：卡片网格 / 空态 / 删除确认；取数与删除经 hooks 与端口。 */
export interface ShortplaysPageProps {
  /** 装配层注入的端口；缺省回退未接入占位，页面仍完整渲染外壳与空态。 */
  ports?: ShortplayPorts
  onOpen?: (projectId: string) => void
  onNew?: () => void
}

export function ShortplaysPage({ ports: propPorts, onOpen, onNew }: ShortplaysPageProps) {
  const t = useT()
  const ports = propPorts ?? createUnavailableShortplayPorts()
  const list = useShortplayList(ports)
  const [confirmId, setConfirmId] = useState<string | null>(null)

  const askDelete = (projectId: string) => setConfirmId(projectId)

  const confirmDelete = () => {
    if (confirmId === null) return
    void list
      .remove(confirmId)
      .catch(() => undefined)
      .finally(() => setConfirmId(null))
  }

  return (
    <div className="flex h-full flex-col gap-3 p-4">
      <header className="flex items-center justify-between gap-2">
        <div className="flex flex-col gap-1">
          <h1 className="text-title font-semibold text-fg">{t('shortplay.list.title')}</h1>
          <p className="text-body text-muted">{t('shortplay.list.subtitle')}</p>
        </div>
        <Button variant="default" disabled={!ports.available} onClick={() => onNew?.()}>
          {t('shortplay.list.new')}
        </Button>
      </header>

      {!ports.available ? <GapBanner noticeKey="shortplay.list.unavailableNotice" /> : null}

      {list.projects.length === 0 ? (
        <EmptyState title={t('shortplay.list.emptyTitle')} hint={t('shortplay.list.emptyHint')} />
      ) : (
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {list.projects.map((project) => (
            <ShortplayCard
              key={project.id}
              project={project}
              tagLabel={t('shortplay.list.tag')}
              metaLine={t('shortplay.list.episodeCount', { count: project.episodeCount })}
              updatedAtLabel={t('shortplay.list.updatedAt', { time: formatDateTime(project.updatedAt) })}
              deleteLabel={t('shortplay.list.deleteConfirm')}
              available={ports.available}
              onOpen={(id) => onOpen?.(id)}
              onDelete={askDelete}
            />
          ))}
        </div>
      )}

      <ConfirmDialog
        open={confirmId !== null}
        title={t('shortplay.list.deleteTitle')}
        description={t('shortplay.list.deleteBody')}
        confirmLabel={t('shortplay.list.deleteConfirm')}
        cancelLabel={t('shortplay.common.cancel')}
        danger
        onConfirm={confirmDelete}
        onCancel={() => setConfirmId(null)}
      />
    </div>
  )
}
