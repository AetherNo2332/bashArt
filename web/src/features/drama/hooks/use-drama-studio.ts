import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { keys } from './queries'
import type { DramaWorkspacePorts } from '../model/ports'
import type { Summary } from '../model/types'
import { filterEpisodes } from '../model/episodes.rules'
import { failureReason } from '../model/errors.rules'
import { episodeActions, lifecycle } from '../model/lifecycle.rules'

export function useDramaStudio(ports: DramaWorkspacePorts, id: string, episodeId?: string) {
  const { userScope: user = 'isolated', projectRead, episodeFlow, workCommand, dispatch } = ports
  const client = useQueryClient()
  const [episodeSearch, setEpisodeSearch] = useState('')
  // 选中态只保存用户覆盖值：URL 的 episodeId 变化时仍能立即跟随，不会被旧 state 锁住。
  const [selected, selectEpisode] = useState<string | undefined>(undefined)
  const [summary, setSummary] = useState<Summary>()
  const detail = useQuery({
    queryKey: keys.detail(user, id),
    enabled: !!projectRead,
    retry: false,
    queryFn: ({ signal }) => projectRead!.getProject(id, signal),
  })
  const project = detail.error ? undefined : detail.data
  const rows = project?.episodes ?? []
  const activeEpisodeId = selected ?? episodeId ?? rows[0]?.id
  const context = useQuery({
    queryKey: keys.context(user, id, activeEpisodeId),
    enabled: !!episodeFlow && !!activeEpisodeId && !!project && !detail.error,
    retry: false,
    queryFn: ({ signal }) => episodeFlow!.context(id, activeEpisodeId!, signal),
  })
  const mutation = useMutation({
    mutationFn: async ({ run }: { run: () => Promise<Summary | void>; episode?: string }) => {
      const result = await run()
      if (result) setSummary(result)
    },
    onSettled: async (_, error, { episode }) => {
      if (error && failureReason(error) !== 'conflict') return
      await Promise.all([
        client.invalidateQueries({ queryKey: keys.list(user), exact: true }),
        client.invalidateQueries({ queryKey: keys.detail(user, id), exact: true }),
        client.invalidateQueries({ queryKey: keys.context(user, id, episode), exact: !!episode }),
      ])
    },
  })
  const error = detail.error ?? context.error ?? mutation.error
  const data = context.error ? undefined : context.data
  const actions =
    project?.settings && data ? episodeActions(project.settings.mode, data.episode) : undefined
  const action = project && lifecycle(project.status)
  const busy = mutation.isPending || detail.isFetching || context.isFetching
  function write(run: () => Promise<Summary | void>, episode?: string, onSuccess?: () => void) {
    if (!busy) mutation.mutate({ run, episode }, { onSuccess })
  }
  const next = actions?.next,
    scope = actions?.scope
  return {
    project,
    episodeSearch,
    setEpisodeSearch,
    episodes: filterEpisodes(rows, episodeSearch),
    activeEpisodeId,
    selectEpisode,
    context: data,
    summary,
    busy,
    loading: detail.isLoading,
    contextLoading: context.isLoading,
    error: error ? failureReason(error) : null,
    unavailable: !projectRead || !!detail.error || !project,
    retry: () => {
      mutation.reset()
      if (detail.error) void detail.refetch()
      else if (context.error) void context.refetch()
    },
    action,
    change: action && workCommand ? () => write(() => workCommand[action](id)) : undefined,
    queue: dispatch ? (op: keyof typeof dispatch) => write(() => dispatch[op](id)) : undefined,
    next,
    scope,
    advance:
      episodeFlow && next && activeEpisodeId
        ? () => write(() => episodeFlow.advance(id, activeEpisodeId, next), activeEpisodeId)
        : undefined,
    confirm:
      episodeFlow && scope && activeEpisodeId
        ? () => write(() => episodeFlow.confirm(id, activeEpisodeId, scope), activeEpisodeId)
        : undefined,
    write,
    workCommand,
    episodeFlow,
  }
}
export type Studio = ReturnType<typeof useDramaStudio>
