import { useCallback, useRef, useState } from 'react'
import type { AdminPorts } from '../model/ports'
import {
  SKILL_SEARCH_PAGE_SIZE,
  skillSearchOptionFromRow,
  type SkillSearchOption,
} from '../model/skill-curation-options'

export type SkillSearchPhase = 'idle' | 'loading' | 'ready' | 'failed'

export interface SkillSearchState {
  keyword: string
  setKeyword: (value: string) => void
  options: SkillSearchOption[]
  total: number
  phase: SkillSearchPhase
  search: (keyword?: string) => Promise<void>
  reset: () => void
}

/**
 * Event-driven skill catalog search for the admin pickers: no debounce timer,
 * no polling; the caller triggers `search` on panel open / submit. Stale
 * responses are dropped via a request sequence.
 */
export function useAdminSkillSearch(ports: AdminPorts): SkillSearchState {
  const [keyword, setKeyword] = useState('')
  const [options, setOptions] = useState<SkillSearchOption[]>([])
  const [total, setTotal] = useState(0)
  const [phase, setPhase] = useState<SkillSearchPhase>('idle')
  const requestRef = useRef(0)

  const search = useCallback(
    async (raw?: string) => {
      const term = (raw ?? '').trim()
      const seq = ++requestRef.current
      setPhase('loading')
      try {
        const page = await ports.listSkills({
          keyword: term || undefined,
          pageSize: SKILL_SEARCH_PAGE_SIZE,
        })
        if (seq !== requestRef.current) return
        const rows = Array.isArray(page?.rows) ? page.rows : []
        const mapped: SkillSearchOption[] = []
        for (const row of rows) {
          const option = skillSearchOptionFromRow(row)
          if (option) mapped.push(option)
        }
        setOptions(mapped)
        setTotal(typeof page?.total === 'number' ? page.total : mapped.length)
        setPhase('ready')
      } catch {
        if (seq !== requestRef.current) return
        setOptions([])
        setTotal(0)
        setPhase('failed')
      }
    },
    [ports],
  )

  const reset = useCallback(() => {
    requestRef.current += 1
    setKeyword('')
    setOptions([])
    setTotal(0)
    setPhase('idle')
  }, [])

  return { keyword, setKeyword, options, total, phase, search, reset }
}
