import { useCallback, useEffect, useRef, useState } from 'react'
import { useDevice } from '@/shared/device/device-context'
import type { AdminActionResult } from '../model/ports'
import type {
  AdminBatchResult,
  AdminChannelHealth,
  AdminChannelModelHealth,
  AdminChannelModelRecord,
  AdminChannelPricePatch,
  AdminChannelRecord,
  AdminPriceTierRecord,
  ChannelConfigImportResult,
  ChannelModelWriteInput,
  ChannelWriteInput,
  ProtocolMetadataDTO,
} from '../model/types'
import type { AdminPorts } from '../model/ports'
import type { ProbeRow, UpstreamCandidateRow } from '../model/axes/provider-probe'
import { channelFromRow, channelModelFromRow, channelModelHealthKey } from '../model/channel-workspace'
import type { ProtocolCatalogFailure } from '../model/protocol-catalog'

/**
 * 渠道工作区 / 全渠道模型面板的取数与写动作编排。
 *
 * 数据全部来自注入端口；健康与状态只读时聚合，一次加载，不轮询。
 * 写动作统一返回判别联合（分类化 kind + message），失败绝不伪造成功或静默吞掉；
 * 下载 Blob 与文件读取留在本层，UI 只呈现与触发。
 */

export type ChannelWorkspaceExportResult =
  | { ok: true; blob: Blob; count: number }
  | { ok: false; kind: string; message: string }

export type ChannelWorkspaceProbeResult =
  | { ok: true; detail: string }
  | { ok: false; kind: string; message: string }

export interface ChannelWorkspaceController {
  channels: AdminChannelRecord[]
  models: AdminChannelModelRecord[]
  channelHealth: Map<string, AdminChannelHealth>
  modelHealth: Map<string, AdminChannelModelHealth>
  /** undefined = 尚未读取；null = 读取失败不可用；数组 = 服务端真实价格档。 */
  tiersByModel: Record<string, AdminPriceTierRecord[] | null>
  protocols: ProtocolMetadataDTO[]
  loading: boolean
  loadError: string
  healthError: string
  protocolError: string
  /** 协议目录加载失败分类（kind + message）；成功或未失败为 null。 */
  protocolFailure: ProtocolCatalogFailure | null
  busy: boolean
  pendingId: string | null
  reload: () => Promise<void>
  loadChannelModels: (channelId: string) => Promise<void>
  loadTiers: (channelModelId: string) => Promise<void>
  createChannel: (input: ChannelWriteInput) => Promise<AdminActionResult>
  updateChannel: (id: string, input: ChannelWriteInput) => Promise<AdminActionResult>
  toggleChannel: (channel: AdminChannelRecord, enabled: boolean) => Promise<AdminActionResult>
  duplicateChannel: (id: string) => Promise<AdminActionResult>
  deleteChannel: (id: string) => Promise<AdminActionResult>
  updateConcurrencyLimit: (id: string, limit: number) => Promise<AdminActionResult>
  reorderChannels: (ids: string[]) => Promise<AdminActionResult>
  reorderChannelModels: (channelId: string, ids: string[]) => Promise<AdminActionResult>
  exportChannels: (ids?: string[]) => Promise<ChannelWorkspaceExportResult>
  downloadExport: (blob: Blob, filename: string) => void
  inspectImportFile: (
    file: File,
  ) => Promise<
    { ok: true; names: string[]; count: number } | { ok: false; kind: string; message: string }
  >
  importChannels: (file: File) => Promise<ChannelConfigImportResult>
  saveChannelModel: (input: ChannelModelWriteInput, id?: string) => Promise<AdminActionResult>
  deleteChannelModel: (id: string) => Promise<AdminActionResult>
  toggleChannelModel: (id: string, enabled: boolean) => Promise<AdminActionResult>
  probeChannelModel: (id: string) => Promise<ChannelWorkspaceProbeResult>
  fetchUpstreamModels: (channelId: string) => Promise<UpstreamCandidateRow[] | null>
  importUpstreamModels: (
    channelId: string,
    candidates: UpstreamCandidateRow[],
  ) => Promise<AdminActionResult>
  batchDeleteChannelModels: (ids: string[]) => Promise<AdminBatchResult>
  batchRepriceChannelModels: (
    ids: string[],
    patch: AdminChannelPricePatch,
  ) => Promise<AdminBatchResult>
  batchUpdateChannelModelProtocol: (
    ids: string[],
    protocol: string,
  ) => Promise<AdminBatchResult>
  savePriceTier: (tier: AdminPriceTierRecord) => Promise<AdminActionResult>
  deletePriceTier: (id: string) => Promise<AdminActionResult>
}

function messageOf(err: unknown): string {
  const classified = err as Partial<{ kind: string; message: string }>
  return typeof classified?.message === 'string' ? classified.message : ''
}

function kindOf(err: unknown): string {
  const classified = err as Partial<{ kind: string }>
  return typeof classified?.kind === 'string' ? classified.kind : 'unknown'
}

function actionFailure(err: unknown): AdminActionResult {
  return { ok: false, kind: kindOf(err), message: messageOf(err) }
}

export function useChannelWorkspace(
  ports: AdminPorts,
  onChanged?: () => void,
): ChannelWorkspaceController {
  const [channels, setChannels] = useState<AdminChannelRecord[]>([])
  const [models, setModels] = useState<AdminChannelModelRecord[]>([])
  const [channelHealth, setChannelHealth] = useState<Map<string, AdminChannelHealth>>(new Map())
  const [modelHealth, setModelHealth] = useState<Map<string, AdminChannelModelHealth>>(new Map())
  const [tiersByModel, setTiersByModel] = useState<Record<string, AdminPriceTierRecord[] | null>>({})
  const [protocols, setProtocols] = useState<ProtocolMetadataDTO[]>([])
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState('')
  const [healthError, setHealthError] = useState('')
  const [protocolError, setProtocolError] = useState('')
  const [protocolFailure, setProtocolFailure] = useState<ProtocolCatalogFailure | null>(null)
  const [busy, setBusy] = useState(false)
  const [pendingId, setPendingId] = useState<string | null>(null)
  const device = useDevice()
  const sequence = useRef(0)
  const onChangedRef = useRef(onChanged)
  onChangedRef.current = onChanged

  const reload = useCallback(async () => {
    const current = ++sequence.current
    setLoading(true)
    setLoadError('')
    try {
      const [channelPage, modelPage] = await Promise.all([
        ports.listChannels(),
        ports.listModels(),
      ])
      if (current !== sequence.current) return
      setChannels(channelPage.rows.map(channelFromRow))
      setModels(modelPage.rows.map(channelModelFromRow))
    } catch (err) {
      if (current === sequence.current) setLoadError(messageOf(err))
    } finally {
      if (current === sequence.current) setLoading(false)
    }

    // 健康与协议目录各自独立降级：不阻塞主列表，也不伪造空健康。
    void Promise.all([
      ports.listChannelHealth().catch(() => null),
      ports.listChannelModelHealth().catch(() => null),
    ]).then(([chHealth, mHealth]) => {
      if (current !== sequence.current) return
      if (chHealth === null || mHealth === null) {
        setHealthError('unavailable')
        setChannelHealth(new Map())
        setModelHealth(new Map())
        return
      }
      setHealthError('')
      setChannelHealth(new Map(chHealth.map((item) => [item.channelId, item])))
      setModelHealth(
        new Map(mHealth.map((item) => [channelModelHealthKey(item.channelId, item.modelKey), item])),
      )
    })

    void ports
      .listProtocols()
      .then((list) => {
        if (current !== sequence.current) return
        setProtocols(list)
        setProtocolError('')
        setProtocolFailure(null)
      })
      .catch((err) => {
        if (current !== sequence.current) return
        setProtocols([])
        setProtocolError(messageOf(err))
        setProtocolFailure({ kind: kindOf(err), message: messageOf(err) })
      })
  }, [ports])

  useEffect(() => {
    void reload()
    return () => {
      sequence.current += 1
    }
  }, [reload])

  const loadChannelModels = useCallback(
    async (channelId: string) => {
      if (!channelId) return
      try {
        const rows = await ports.listChannelModelsByChannel(channelId)
        setModels((current) => [
          ...current.filter((item) => item.channelId !== channelId),
          ...rows.map(channelModelFromRow),
        ])
      } catch {
        // 单渠道刷新失败时保留 run() 已完成的全量 reload 结果，不覆盖已有数据。
      }
    },
    [ports],
  )

  const loadTiers = useCallback(
    async (channelModelId: string) => {
      if (!channelModelId) return
      try {
        const tiers = await ports.listPriceTiers(channelModelId)
        setTiersByModel((current) => ({ ...current, [channelModelId]: tiers }))
      } catch {
        // 读取失败标记为不可用（null），不伪装成「无启用价格档」。
        setTiersByModel((current) => ({ ...current, [channelModelId]: null }))
      }
    },
    [ports],
  )

  const run = useCallback(
    async <T extends { ok: true } | { ok: false; kind: string; message: string }>(
      fn: () => Promise<T>,
    ): Promise<T> => {
      setBusy(true)
      try {
        const value = await fn()
        if (value.ok) {
          await reload()
          onChangedRef.current?.()
        }
        return value
      } catch (err) {
        return actionFailure(err) as T
      } finally {
        setBusy(false)
        setPendingId(null)
      }
    },
    [reload],
  )

  const createChannel = (input: ChannelWriteInput) => run(() => ports.createChannel(input))
  const updateChannel = (id: string, input: ChannelWriteInput) => run(() => ports.updateChannel(id, input))
  const toggleChannel = (channel: AdminChannelRecord, enabled: boolean) =>
    run(() => ports.toggleChannel(channel.id, enabled))
  const duplicateChannel = (id: string) => run(() => ports.duplicateChannel(id))
  const deleteChannel = (id: string) => run(() => ports.deleteChannel(id))
  const updateConcurrencyLimit = (id: string, limit: number) =>
    run(() => ports.updateConcurrencyLimit(id, limit))
  const reorderChannels = (ids: string[]) => run(() => ports.reorderChannels(ids))
  const reorderChannelModels = (channelId: string, ids: string[]) =>
    run(() => ports.reorderChannelModels(channelId, ids))

  const exportChannels = async (ids?: string[]): Promise<ChannelWorkspaceExportResult> => {
    setBusy(true)
    try {
      const blob = await ports.exportChannelsConfig(ids)
      if (blob === null) return { ok: false, kind: 'unavailable', message: '' }
      let count = 0
      try {
        const parsed = JSON.parse(await blob.text()) as { channels?: unknown[] }
        count = Array.isArray(parsed.channels) ? parsed.channels.length : 0
      } catch {
        return { ok: false, kind: 'invalid', message: '' }
      }
      return { ok: true, blob, count }
    } catch (err) {
      return { ok: false, kind: kindOf(err), message: messageOf(err) }
    } finally {
      setBusy(false)
    }
  }

  const downloadExport = useCallback(
    (blob: Blob, filename: string) => {
      const url = device.download.createObjectUrl(blob)
      try {
        device.download.triggerDownload(url, filename)
      } finally {
        device.download.revokeObjectUrl(url)
      }
    },
    [device],
  )

  const inspectImportFile = async (file: File) => {
    try {
      const parsed = JSON.parse(await file.text()) as { channels?: unknown }
      if (!parsed || !Array.isArray(parsed.channels)) {
        return { ok: false as const, kind: 'invalid', message: '' }
      }
      const names = parsed.channels
        .map((item) => (item && typeof item === 'object' ? String((item as { name?: unknown }).name ?? '') : ''))
        .filter(Boolean)
      return { ok: true as const, names, count: parsed.channels.length }
    } catch (err) {
      return { ok: false as const, kind: kindOf(err) === 'unknown' ? 'invalid' : kindOf(err), message: messageOf(err) }
    }
  }

  const importChannels = async (file: File): Promise<ChannelConfigImportResult> => {
    setBusy(true)
    try {
      const result = await ports.importChannelsConfig(file)
      if (result.ok) {
        await reload()
        onChangedRef.current?.()
      }
      return result
    } catch (err) {
      return { ok: false, kind: kindOf(err), message: messageOf(err) }
    } finally {
      setBusy(false)
    }
  }

  const saveChannelModel = (input: ChannelModelWriteInput, id?: string) =>
    run(() => (id ? ports.updateChannelModel(id, input) : ports.createChannelModel(input)))

  const deleteChannelModel = (id: string) => run(() => ports.deleteChannelModel(id))
  const toggleChannelModel = (id: string, enabled: boolean) =>
    run(() => ports.toggleChannelModel(id, enabled))

  const probeChannelModel = async (id: string): Promise<ChannelWorkspaceProbeResult> => {
    setPendingId(id)
    try {
      const result: ProbeRow | null = await ports.probeChannelModel(id)
      if (result === null) return { ok: false, kind: 'unavailable', message: '' }
      if (!result.ok) return { ok: false, kind: 'unknown', message: result.detail }
      return { ok: true, detail: result.detail }
    } catch (err) {
      return { ok: false, kind: kindOf(err), message: messageOf(err) }
    } finally {
      setPendingId(null)
    }
  }

  const fetchUpstreamModels = async (channelId: string): Promise<UpstreamCandidateRow[] | null> => {
    setBusy(true)
    try {
      return await ports.fetchUpstreamModels(channelId)
    } catch {
      return null
    } finally {
      setBusy(false)
    }
  }

  const importUpstreamModels = (channelId: string, candidates: UpstreamCandidateRow[]) =>
    run(() => ports.importUpstreamModels(channelId, candidates))

  const batchDeleteChannelModels = (ids: string[]) => run(() => ports.batchDeleteChannelModels(ids))
  const batchRepriceChannelModels = (ids: string[], patch: AdminChannelPricePatch) =>
    run(() => ports.batchRepriceChannelModels(ids, patch))
  const batchUpdateChannelModelProtocol = (ids: string[], protocol: string) =>
    run(() => ports.batchUpdateChannelModelProtocol(ids, protocol))

  const savePriceTier = (tier: AdminPriceTierRecord) => run(() => ports.savePriceTier(tier))
  const deletePriceTier = (id: string) => run(() => ports.deletePriceTier(id))

  return {
    channels,
    models,
    channelHealth,
    modelHealth,
    tiersByModel,
    protocols,
    loading,
    loadError,
    healthError,
    protocolError,
    protocolFailure,
    busy,
    pendingId,
    reload,
    loadChannelModels,
    loadTiers,
    createChannel,
    updateChannel,
    toggleChannel,
    duplicateChannel,
    deleteChannel,
    updateConcurrencyLimit,
    reorderChannels,
    reorderChannelModels,
    exportChannels,
    downloadExport,
    inspectImportFile,
    importChannels,
    saveChannelModel,
    deleteChannelModel,
    toggleChannelModel,
    probeChannelModel,
    fetchUpstreamModels,
    importUpstreamModels,
    batchDeleteChannelModels,
    batchRepriceChannelModels,
    batchUpdateChannelModelProtocol,
    savePriceTier,
    deletePriceTier,
  }
}
