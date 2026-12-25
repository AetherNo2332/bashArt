import { useEffect, useMemo, useState } from 'react'
import type { MessageKey } from '@/i18n/generated/registry'
import { useT } from '@/i18n/react'
import { FlaskConical, Pencil, Plus, Power, Search, Trash2 } from 'lucide-react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { Tag, type TagTone } from '@/shared/ui/tag'
import { useLogicalModels } from '../../hooks/use-logical-models'
import {
  availableRouteCount,
  filterLogicalModels,
  logicalModelDraftFromDetail,
  newLogicalModelDraft,
  logicalModelStatus,
  pageLogicalModels,
  simulationIntentFromDetail,
  type LogicalModelFormDraft,
  type LogicalModelStatusKey,
} from '../../model/logical-model-form'
import { capabilitySpecFromJson } from '../../model/logical-capability-view'
import { availabilityReasonLabelKey } from '../../model/logical-model-labels'
import type { AdminActionResult, AdminPorts } from '../../model/ports'
import type { AdminRow, LogicalModelDetailView, LogicalSimulationIntent } from '../../model/types'
import { WorkspacePagination } from '../channels/pagination'
import { ResultFailureNotice, WorkspaceConfirm } from '../channels/dialog'
import { CapabilityTag, ModelIconBox } from '../channels/shared-cells'
import { LogicalModelEditor } from './logical-model-editor'
import { LogicalSimulationDialog } from './logical-simulation-dialog'
import { CapabilitySummary } from './capability-summary'

const STATUS_LABEL_KEYS: Record<LogicalModelStatusKey, MessageKey> = {
  disabled: 'admin.logicalModel.status.disabled',
  capabilitySource: 'admin.logicalModel.status.capabilitySource',
  routeError: 'admin.logicalModel.status.routeError',
  noRoute: 'admin.logicalModel.status.noRoute',
  available: 'admin.logicalModel.status.available',
}

const STATUS_TONES: Record<LogicalModelStatusKey, TagTone> = {
  disabled: 'default',
  capabilitySource: 'warning',
  routeError: 'warning',
  noRoute: 'warning',
  available: 'success',
}

export function LogicalModelsPane(props: { ports: AdminPorts }) {
  const t = useT()
  const ctrl = useLogicalModels(props.ports)
  const [keyword, setKeyword] = useState('')
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const [editor, setEditor] = useState<{ id: string | null; draft: LogicalModelFormDraft; routeFacts: LogicalModelDetailView['routes'] } | null>(null)
  const [simulation, setSimulation] = useState<{ id: string; intent: LogicalSimulationIntent; specJson: string } | null>(null)
  const [archiveRow, setArchiveRow] = useState<AdminRow | null>(null)
  const [notice, setNotice] = useState<AdminActionResult | null>(null)
  const [simulationUnavailable, setSimulationUnavailable] = useState(false)
  const [opening, setOpening] = useState(false)

  const filtered = useMemo(() => filterLogicalModels(ctrl.rows, keyword), [ctrl.rows, keyword])
  const visible = useMemo(() => pageLogicalModels(filtered, page, pageSize), [filtered, page, pageSize])
  useEffect(() => { setPage(1) }, [keyword, pageSize])
  useEffect(() => {
    const pages = Math.max(1, Math.ceil(filtered.length / pageSize))
    if (page > pages) setPage(pages)
  }, [filtered.length, page, pageSize])

  const openEditor = async (row?: AdminRow) => {
    setOpening(true)
    const detail = row ? await ctrl.loadDetail(String(row.id)) : null
    setOpening(false)
    if (!row) {
      setEditor({ id: null, draft: newLogicalModelDraft(ctrl.rows.length), routeFacts: [] })
      return
    }
    // 旧详情读取失败时 ctrl.error 已落显式错误态；不用行数据伪造草稿，也不静默假装成功。
    if (!detail) return
    setEditor({ id: String(row.id), draft: logicalModelDraftFromDetail(detail), routeFacts: detail.routes })
  }
  const openCreate = () => setEditor({ id: null, draft: newLogicalModelDraft(ctrl.rows.length), routeFacts: [] })
  const openSimulation = async (row: AdminRow) => {
    setSimulationUnavailable(false)
    const detail = await ctrl.loadDetail(String(row.id))
    if (!detail) return
    const intent = simulationIntentFromDetail(detail)
    if (!intent) {
      // 规格不足以派生模拟意图：显式提示，不静默无反应。
      setSimulationUnavailable(true)
      return
    }
    setSimulation({ id: String(row.id), intent, specJson: detail.revision!.capabilitySpecJson })
  }
  const toggle = async (row: AdminRow) => {
    const result = await ctrl.toggle(row)
    setNotice(result)
    if (result.ok) await ctrl.reload()
  }
  const confirmArchive = async () => {
    if (!archiveRow) return
    const result = await ctrl.archive(String(archiveRow.id))
    setNotice(result)
    setArchiveRow(null)
    if (result.ok) await ctrl.reload()
  }

  return <div className="flex flex-col gap-3">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <div className="relative min-w-64 flex-1">
        <Search className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-muted" />
        <Input className="pl-8" value={keyword} onChange={(e) => setKeyword(e.target.value)} placeholder={t('admin.logicalModel.search')} aria-label={t('admin.logicalModel.search')} />
      </div>
      <Button onClick={openCreate} disabled={ctrl.busy || opening}><Plus className="size-4" />{t('admin.logicalModel.create')}</Button>
    </div>
    {notice && !notice.ok ? <ResultFailureNotice result={notice} /> : null}
    {simulationUnavailable ? <Notice tone="danger">{t('admin.logicalModel.simulationUnavailable')}</Notice> : null}
    {ctrl.error ? <ResultFailureNotice result={{ ok: false, kind: ctrl.error.kind, message: ctrl.error.message }} /> : null}
    <div className="overflow-x-auto rounded-md border border-line bg-surface">
      <table className="w-full min-w-[1100px] text-left text-ui">
        <thead className="border-b border-line bg-raised text-caption text-muted"><tr>
          {[t('admin.logicalModel.columns.model'), t('admin.logicalModel.columns.capability'), t('admin.logicalModel.columns.creation'), t('admin.logicalModel.columns.routes'), t('admin.logicalModel.columns.price'), t('admin.logicalModel.columns.status'), t('admin.column.actions')].map((label) => <th key={label} className="px-3 py-2 font-medium">{label}</th>)}
        </tr></thead>
        <tbody>{visible.map((row) => {
          const routes = Array.isArray(row.routeViews) ? (row.routeViews as Record<string, unknown>[]) : []
          const available = availableRouteCount(row)
          const statusKey = logicalModelStatus(row, available)
          const statusReason = String(row.capabilitySourceError ?? '') || String(row.routeError ?? '')
          const statusReasonLabel = availabilityReasonLabelKey(statusReason)
          const activeRevisionId = String(row.activeRevisionId ?? '')
          const spec = activeRevisionId ? capabilitySpecFromJson(String(row.capabilitySpecJson ?? '')) : null
          const specInvalid = activeRevisionId !== '' && spec === null
          return <tr key={String(row.id)} className="border-b border-line last:border-0 hover:bg-raised">
            <td className="px-3 py-2"><div className="flex items-center gap-2"><ModelIconBox token={String(row.icon ?? '')} label={String(row.name ?? '')} /><div><div className="font-medium">{String(row.name)}</div><div className="font-mono text-caption text-muted">{String(row.code)}</div></div></div></td>
            <td className="px-3 py-2"><CapabilityTag capability={String(row.capability)} /></td>
            <td className="max-w-64 px-3 py-2">
              <CapabilitySummary spec={spec} invalid={specInvalid} />
              <div className="text-caption text-muted">{row.activeRevisionId ? t('admin.logicalModel.revisionCount', { count: String(row.revision) }) : t('admin.logicalModel.noRevision')}</div>
            </td>
            <td className="px-3 py-2">{t('admin.logicalModel.routeCount', { available: String(available), total: String(routes.length) })}{statusReason ? <div className="text-caption text-danger">{statusReasonLabel ? t(statusReasonLabel) : statusReason}</div> : null}</td>
            <td className="px-3 py-2 text-caption"><div>{String(row.pricePolicy || '--')} / {String(row.billingMode || '--')}</div><div className="text-muted">{t('admin.logicalModel.unitPrice', { price: String(row.unitPriceMicrocredits) })}</div></td>
            <td className="px-3 py-2"><Tag tone={STATUS_TONES[statusKey]}>{t(STATUS_LABEL_KEYS[statusKey])}</Tag></td>
            <td className="px-3 py-2"><div className="flex flex-wrap gap-1">
              <Button size="sm" variant="ghost" disabled={ctrl.busy || opening} onClick={() => void openEditor(row)}><Pencil className="size-3.5" />{t('admin.common.edit')}</Button>
              <Button size="sm" variant="ghost" disabled={ctrl.busy} onClick={() => void openSimulation(row)}><FlaskConical className="size-3.5" />{t('admin.logicalModel.simulate')}</Button>
              <Button size="sm" variant="ghost" disabled={ctrl.busy} onClick={() => void toggle(row)}><Power className="size-3.5" />{t(statusKey === 'disabled' ? 'admin.channelWorkspace.toggleEnable' : 'admin.channelWorkspace.toggleDisable')}</Button>
              <Button size="sm" variant="ghost" disabled={ctrl.busy} onClick={() => setArchiveRow(row)}><Trash2 className="size-3.5" />{t('admin.common.delete')}</Button>
            </div></td>
          </tr>
        })}</tbody>
      </table>
      {visible.length === 0 ? <p className="p-6 text-center text-caption text-muted">{t(ctrl.loading ? 'admin.channelWorkspace.loading' : 'admin.common.emptyTitle')}</p> : null}
      <WorkspacePagination page={page} pageSize={pageSize} total={filtered.length} onPageChange={setPage} onPageSizeChange={setPageSize} />
    </div>
    {editor ? <LogicalModelEditor id={editor.id} initial={editor.draft} channelModels={ctrl.channelModels} routeFacts={editor.routeFacts} busy={ctrl.busy} onClose={() => setEditor(null)} onSubmit={(draft) => ctrl.save(editor.id, draft)} /> : null}
    {simulation ? <LogicalSimulationDialog modelId={simulation.id} initialIntent={simulation.intent} specJson={simulation.specJson} busy={ctrl.busy} onClose={() => setSimulation(null)} onSimulate={(intent) => ctrl.simulate(simulation.id, intent)} /> : null}
    <WorkspaceConfirm open={archiveRow !== null} title={t('admin.logicalModel.archiveTitle')} description={t('admin.logicalModel.archiveBody')} confirmLabel={t('admin.common.delete')} danger busy={ctrl.busy} onCancel={() => setArchiveRow(null)} onConfirm={() => void confirmArchive()} />
  </div>
}
