import { useEffect, useState } from 'react'
import type { AffiliatePorts } from '../model/ports'
import type {
  ReferralOverview,
  ReferralRecord,
  ReferralRecordKind,
} from '../model/types'

export const REFERRAL_PAGE_SIZE = 10

/**
 * 推广中心数据投影：概览 + 双 Tab 记录分页。
 * 不可用 / 403 由概览 `available=false` 表达；记录源缺失时为空页。
 */
export function useReferral(ports: AffiliatePorts) {
  const [overview, setOverview] = useState<ReferralOverview | null>(null)
  const [records, setRecords] = useState<ReferralRecord[]>([])
  const [total, setTotal] = useState(0)
  const [kind, setKind] = useState<ReferralRecordKind>('invite')
  const [page, setPage] = useState(1)

  useEffect(() => {
    let alive = true
    ports
      .getReferralOverview()
      .then((next) => {
        if (alive) setOverview(next)
      })
      .catch(() => {
        if (alive) setOverview(null)
      })
    return () => {
      alive = false
    }
  }, [ports])

  useEffect(() => {
    let alive = true
    ports
      .getReferralRecords(kind, page)
      .then((result) => {
        if (!alive) return
        setRecords(result.records)
        setTotal(result.total)
      })
      .catch(() => {
        if (!alive) return
        setRecords([])
        setTotal(0)
      })
    return () => {
      alive = false
    }
  }, [ports, kind, page])

  const switchKind = (next: ReferralRecordKind) => {
    setKind(next)
    setPage(1)
  }

  const pageCount = Math.max(1, Math.ceil(total / REFERRAL_PAGE_SIZE))

  return { overview, records, total, kind, page, pageCount, switchKind, setPage }
}

