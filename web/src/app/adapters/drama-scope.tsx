import { useQuery } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { appIdentityAdapter } from './identity-runtime'

export function DramaScope({ render }: { render: (id: string) => ReactNode }) {
  const t = useT()
  const profile = useQuery({
    queryKey: ['drama-session'],
    gcTime: 0,
    staleTime: 0,
    retry: false,
    queryFn: async ({ signal }) => (await appIdentityAdapter.getProfile(signal)).user_id,
  })
  if (profile.isFetching) return <p role="status">{t('drama.list.loading')}</p>
  if (profile.error || !profile.data)
    return (
      <div role="alert">
        {t('drama.session')}
        <Button onClick={() => void profile.refetch()}>{t('drama.list.retry')}</Button>
      </div>
    )
  return render(profile.data)
}
