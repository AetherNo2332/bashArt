import { ArrowUpRight, Megaphone } from 'lucide-react'
import { useT } from '@/i18n/react'
import { useAnnouncementBanners } from '../hooks/use-announcement-banners'
import type { AnnouncementsBannerPort } from '../model/ports'
import type { AnnouncementBannerItem } from '../model/types'

/** Only http(s) and site-relative links are followed; anything else renders as plain text. */
function safeBannerHref(link: string): string | null {
  const trimmed = link.trim()
  if (!trimmed) return null
  if (trimmed.startsWith('/') && !trimmed.startsWith('//')) return trimmed
  if (/^https?:\/\//i.test(trimmed)) return trimmed
  return null
}

function BannerRow({ banner }: { banner: AnnouncementBannerItem }) {
  const t = useT()
  const href = safeBannerHref(banner.link)
  const external = href !== null && /^https?:\/\//i.test(href)
  return (
    <div
      className="flex min-w-0 items-center gap-2 text-caption text-fg"
      data-announcement-banner-id={banner.id}
      data-notice-type={banner.noticeType}
    >
      <Megaphone aria-hidden className="size-3.5 shrink-0 text-accent" />
      {href ? (
        <a
          href={href}
          {...(external ? { target: '_blank', rel: 'noreferrer' } : {})}
          className="inline-flex min-w-0 items-center gap-1 font-medium text-fg underline-offset-2 hover:underline"
        >
          <span className="truncate">{banner.title}</span>
          <span className="shrink-0 text-muted">{t('announcements.banner.open')}</span>
          {external ? <ArrowUpRight aria-hidden className="size-3 shrink-0 text-muted" /> : null}
        </a>
      ) : (
        <span className="min-w-0 truncate">{banner.title}</span>
      )}
    </div>
  )
}

/**
 * Public active-banner strip.
 *
 * Reads through the injected public banner port only; no protected request is
 * issued. Loading / empty / unavailable all render nothing so the strip never
 * pushes an error state into the workspace chrome.
 */
export function AnnouncementBanner({ port }: { port?: AnnouncementsBannerPort }) {
  const t = useT()
  const { banners } = useAnnouncementBanners(port)
  if (banners.length === 0) return null
  return (
    <aside
      className="border-b border-line-subtle bg-raised"
      aria-label={t('announcements.banner.label')}
      data-announcements-banner
    >
      <div className="mx-auto flex w-full max-w-7xl flex-col gap-1 px-6 py-2">
        {banners.map((banner) => (
          <BannerRow key={banner.id} banner={banner} />
        ))}
      </div>
    </aside>
  )
}
