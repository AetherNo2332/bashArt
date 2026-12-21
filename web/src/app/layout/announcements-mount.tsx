import { lazy, Suspense, useEffect, useState } from 'react'
import type {
  AnnouncementsBannerPort,
  AnnouncementsFeedPort,
  AnnouncementsSession,
} from '@/features/announcements'
import { ensureLocaleAreas } from '@/i18n'
import { useIdentitySession } from '../providers/identity-session'

/**
 * Shell assembly for the announcements feature.
 *
 * The entry shell runs before any route chunk, so the feature + its message
 * chunk are loaded on demand and only after the locale area is ready (the i18n
 * kernel does not re-notify after `ensureLocaleAreas`, so the feature must not
 * render before its messages arrive). Ports are injected; production lazily
 * imports the announcements runtime, tests pass a fake port.
 */
const loadAnnouncementsFeature = () =>
  Promise.all([import('@/features/announcements'), ensureLocaleAreas(['announcements'])])

const LazyAnnouncementBanner = lazy(() =>
  loadAnnouncementsFeature().then(([module]) => ({ default: module.AnnouncementBanner })),
)

const LazyAnnouncementFeedEntry = lazy(() =>
  loadAnnouncementsFeature().then(([module]) => ({ default: module.AnnouncementFeedEntry })),
)

function useBannerPort(provided?: AnnouncementsBannerPort): AnnouncementsBannerPort | undefined {
  const [resolved, setResolved] = useState<AnnouncementsBannerPort | undefined>(provided)
  useEffect(() => {
    if (provided) {
      setResolved(provided)
      return
    }
    let alive = true
    void import('../adapters/announcements-runtime')
      .then((runtime) => {
        if (alive) setResolved(runtime.appAnnouncementsBannerPort)
      })
      .catch(() => undefined)
    return () => {
      alive = false
    }
  }, [provided])
  return provided ?? resolved
}

function useFeedPort(
  provided: AnnouncementsFeedPort | undefined,
  enabled: boolean,
): AnnouncementsFeedPort | undefined {
  const [resolved, setResolved] = useState<AnnouncementsFeedPort | undefined>(provided)
  useEffect(() => {
    if (provided) {
      setResolved(provided)
      return
    }
    // Guests and loading sessions never pull the runtime or issue a protected request.
    if (!enabled) return
    let alive = true
    void import('../adapters/announcements-runtime')
      .then((runtime) => {
        if (alive) setResolved(runtime.appAnnouncementsFeedPort)
      })
      .catch(() => undefined)
    return () => {
      alive = false
    }
  }, [provided, enabled])
  return provided ?? resolved
}

/** Public active banner strip below the workspace navigation; guests included. */
export function AnnouncementsBannerSlot({ port }: { port?: AnnouncementsBannerPort }) {
  const resolved = useBannerPort(port)
  if (!resolved) return null
  return (
    <Suspense fallback={null}>
      <LazyAnnouncementBanner port={resolved} />
    </Suspense>
  )
}

/** Signed-in feed entry; `session` is projected by the connected wrapper below. */
export function AnnouncementsFeedSlot({
  session,
  port,
}: {
  session: AnnouncementsSession
  port?: AnnouncementsFeedPort
}) {
  const resolved = useFeedPort(port, session === 'user')
  if (session !== 'user' || !resolved) return null
  return (
    <Suspense fallback={null}>
      <LazyAnnouncementFeedEntry session={session} port={resolved} />
    </Suspense>
  )
}

/**
 * Bridges the single identity session source into the announcements entry.
 * Guests and pending sessions render nothing: no feed request, no error state.
 */
export function ConnectedAnnouncementsFeed({ port }: { port?: AnnouncementsFeedPort }) {
  const { isLoading, isAuthenticated } = useIdentitySession()
  const session: AnnouncementsSession = isLoading ? 'loading' : isAuthenticated ? 'user' : 'guest'
  return <AnnouncementsFeedSlot session={session} port={port} />
}
