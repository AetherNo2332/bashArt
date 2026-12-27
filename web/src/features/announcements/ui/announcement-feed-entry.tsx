import { Bell, Check, ChevronDown, Pin } from 'lucide-react'
import { useState } from 'react'
import { formatDateTime, type MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { EmptyState } from '@/shared/ui/empty-state'
import { Markdown } from '@/shared/ui/markdown'
import { Popover } from '@/shared/ui/popover'
import { Tag } from '@/shared/ui/tag'
import { useAnnouncementFeed } from '../hooks/use-announcement-feed'
import { announcementLevelLabelKey, announcementLevelTone } from '../model/level-badge'
import type { AnnouncementsFeedPort } from '../model/ports'
import type { AnnouncementItem, AnnouncementsSession } from '../model/types'

const MAX_VISIBLE_UNREAD = 99

function AnnouncementRow(props: {
  item: AnnouncementItem
  expanded: boolean
  onToggle: () => void
}) {
  const t = useT()
  const { item, expanded, onToggle } = props
  const unread = item.readAt === null
  const levelTone = announcementLevelTone(item.level)
  const levelLabelKey = announcementLevelLabelKey(item.level)
  const published = new Date(item.publishedAt)
  const publishedLabel = Number.isNaN(published.getTime()) ? '' : formatDateTime(published)
  return (
    <article
      className="rounded-xl border border-line-subtle bg-surface"
      data-announcement-id={item.id}
      data-read={unread ? 'false' : 'true'}
    >
      <button
        type="button"
        className="flex w-full items-start gap-2 rounded-xl px-3 py-2 text-left"
        aria-expanded={expanded}
        onClick={onToggle}
      >
        <span className="mt-0.5 flex size-4 shrink-0 items-center justify-center" aria-hidden="true">
          {unread ? (
            <span className="size-1.5 rounded-full bg-accent" />
          ) : (
            <Check className="size-3.5 text-muted" />
          )}
        </span>
        <span className="min-w-0 flex-1">
          <span className="flex min-w-0 flex-wrap items-center gap-1.5">
            <span className="min-w-0 break-words text-ui font-medium text-fg">{item.title}</span>
            <Tag tone={levelTone}>{t(levelLabelKey as MessageKey)}</Tag>
            {item.pinned ? (
              <span className="inline-flex shrink-0 items-center gap-0.5 rounded-md border border-line-subtle px-1.5 text-label text-muted">
                <Pin aria-hidden className="size-3" />
                {t('announcements.feed.pinned')}
              </span>
            ) : null}
            {unread ? (
              <span className="shrink-0 text-label font-medium text-accent">
                {t('announcements.feed.unread')}
              </span>
            ) : null}
          </span>
          {!expanded ? (
            <span className="mt-1 block truncate text-caption text-muted">{item.content}</span>
          ) : null}
          {publishedLabel ? (
            <time dateTime={item.publishedAt} className="mt-1 block text-caption tabular-nums text-muted">
              {publishedLabel}
            </time>
          ) : null}
        </span>
        <ChevronDown
          aria-hidden
          className={`mt-0.5 size-4 shrink-0 text-muted transition-transform${expanded ? ' rotate-180' : ''}`}
        />
      </button>
      {expanded ? (
        <div className="border-t border-line-subtle px-3 py-2">
          <Markdown content={item.content} />
        </div>
      ) : null}
    </article>
  )
}

/**
 * Signed-in announcement entry: bell trigger + feed popover.
 *
 * Guests and loading sessions render nothing and never call the feed port.
 * A 401 from the port quietly hides the entry instead of showing an error.
 */
export function AnnouncementFeedEntry({
  session,
  port,
}: {
  session: AnnouncementsSession
  port?: AnnouncementsFeedPort
}) {
  const t = useT()
  const { status, items, unreadCount, marking, markReadFailed, markRead } =
    useAnnouncementFeed(port, session === 'user')
  const [expandedId, setExpandedId] = useState<string | null>(null)

  if (session !== 'user' || !port || status === 'guest') return null

  const unreadIds = items.filter((item) => item.readAt === null).map((item) => item.id)
  const badge = unreadCount > MAX_VISIBLE_UNREAD ? `${MAX_VISIBLE_UNREAD}+` : String(unreadCount)
  const entryLabel =
    unreadCount > 0
      ? t('announcements.entry.unreadLabel', { count: unreadCount })
      : t('announcements.entry.label')

  const toggle = (item: AnnouncementItem) => {
    const next = expandedId === item.id ? null : item.id
    setExpandedId(next)
    if (next !== null && item.readAt === null) void markRead([item.id])
  }

  return (
    <Popover
      side="bottom"
      align="end"
      width={360}
      maxHeight={460}
      ariaLabel={t('announcements.feed.panelLabel')}
      trigger={
        <button
          type="button"
          className="studio-navigation-icon studio-navigation-announcement-trigger relative"
          data-announcements-entry
          aria-label={entryLabel}
          title={t('announcements.entry.label')}
        >
          <Bell aria-hidden />
          {unreadCount > 0 ? (
            <span
              className="absolute -right-0.5 -top-0.5 inline-flex min-w-4 items-center justify-center rounded-full bg-accent px-1 text-label font-semibold leading-4 text-accent-fg"
              aria-hidden="true"
              data-announcements-unread
            >
              {badge}
            </span>
          ) : null}
        </button>
      }
    >
      <div className="flex flex-col gap-2" data-announcements-panel>
        <div className="flex items-center justify-between gap-2 px-1">
          <div className="flex min-w-0 items-baseline gap-2">
            <span className="text-heading font-semibold text-fg">
              {t('announcements.feed.title')}
            </span>
            {unreadCount > 0 ? (
              <span className="text-caption text-muted">
                {t('announcements.feed.unreadCount', { count: unreadCount })}
              </span>
            ) : null}
          </div>
          {unreadCount > 0 ? (
            <Button
              variant="ghost"
              size="sm"
              disabled={marking}
              onClick={() => void markRead(unreadIds)}
            >
              {t('announcements.feed.markAllRead')}
            </Button>
          ) : null}
        </div>
        {markReadFailed ? (
          <p role="status" className="px-1 text-caption text-danger">
            {t('announcements.feed.markReadFailed')}
          </p>
        ) : null}
        {status === 'loading' || status === 'idle' ? (
          <p role="status" className="px-1 py-4 text-caption text-muted">
            {t('announcements.feed.loading')}
          </p>
        ) : status === 'unavailable' ? (
          <EmptyState
            title={t('announcements.feed.unavailable')}
            description={t('announcements.feed.unavailableHint')}
          />
        ) : items.length === 0 ? (
          <EmptyState
            title={t('announcements.feed.empty')}
            description={t('announcements.feed.emptyHint')}
          />
        ) : (
          <div className="flex flex-col gap-1.5">
            {items.map((item) => (
              <AnnouncementRow
                key={item.id}
                item={item}
                expanded={expandedId === item.id}
                onToggle={() => toggle(item)}
              />
            ))}
          </div>
        )}
      </div>
    </Popover>
  )
}
