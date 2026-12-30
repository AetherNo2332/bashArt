import { useEffect, useState } from 'react'
import type { AccountPorts } from '../model/ports'
import type { FeedbackItem, FeedbackStatus } from '../model/types'

export function useFeedbacks(ports: AccountPorts) {
  const [items, setItems] = useState<FeedbackItem[]>([])
  const [filter, setFilter] = useState<FeedbackStatus | 'all'>('all')
  const [revision, setRevision] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    let active = true
    setLoading(true)
    setError(null)
    ports.getFeedbacks().then(
      (next) => {
        if (active) setItems(next)
      },
      (cause: unknown) => {
        if (active) setError(cause instanceof Error ? cause.message : '')
      },
    ).finally(() => {
      if (active) setLoading(false)
    })
    return () => { active = false }
  }, [ports, revision])

  return {
    items: filter === 'all' ? items : items.filter((item) => item.status === filter),
    filter,
    setFilter,
    loading,
    error,
    refresh: () => setRevision((value) => value + 1),
  }
}
