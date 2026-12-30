import { useEffect, useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { Select } from '@/shared/ui/select'
import { capabilityKey } from '../../model/channel-workspace-labels'
import {
  IMPORT_FILTER_ALL,
  deselectVisibleModels,
  existingImportKeys,
  filterImportCandidates,
  importCandidateStatus,
  importFacetOptions,
  importSelectionSummary,
  initialImportSelection,
  invertVisibleSelection,
  isExistingImportModel,
  selectVisibleModels,
  selectedImportCandidates,
} from '../../model/import-selection'
import type { ChannelConfigImportResult } from '../../model/types'
import type { UpstreamCandidateRow } from '../../model/axes/provider-probe'
import { ResultFailureNotice, WorkspaceDialog } from './dialog'

/** 导入前确认：展示逐渠道名单与合并语义，不使用含糊布尔回执。 */
export function ImportConfirmDialog(props: {
  file: File | null
  preview: { ok: true; names: string[]; count: number } | { ok: false; kind: string; message: string } | null
  busy: boolean
  onCancel: () => void
  onConfirm: () => void
}) {
  const t = useT()
  const preview = props.preview
  const failed = preview && !preview.ok
  return (
    <WorkspaceDialog
      open={props.file !== null}
      title={t('admin.channelWorkspace.import.confirmTitle')}
      description={props.file ? t('admin.channelWorkspace.import.fileName', { name: props.file.name }) : undefined}
      busy={props.busy}
      onClose={props.onCancel}
      footer={
        <>
          <Button variant="ghost" size="sm" disabled={props.busy} onClick={props.onCancel}>
            {t('admin.common.cancel')}
          </Button>
          <Button
            variant="default"
            size="sm"
            disabled={props.busy || !preview || !preview.ok || preview.count === 0}
            onClick={props.onConfirm}
          >
            {t('admin.channelWorkspace.import.start')}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        {failed ? <ResultFailureNotice result={preview} /> : null}
        {preview && preview.ok ? (
          <>
            <p className="text-ui text-fg">
              {t('admin.channelWorkspace.import.summary', { count: String(preview.count) })}
            </p>
            <ul className="max-h-40 list-disc space-y-1 overflow-y-auto pl-5 text-caption text-fg">
              {preview.names.slice(0, 20).map((name, index) => (
                <li key={`${name}-${index}`}>{name}</li>
              ))}
            </ul>
            {preview.count > 20 ? (
              <p className="text-caption text-muted">
                {t('admin.channelWorkspace.import.more', { count: String(preview.count - 20) })}
              </p>
            ) : null}
          </>
        ) : null}
        <Notice tone="info">{t('admin.channelWorkspace.import.mergeHint')}</Notice>
      </div>
    </WorkspaceDialog>
  )
}

/** 导入结果明细：逐渠道成败与计数如实展示，错误列表不折叠。 */
export function ImportResultDialog(props: {
  result: ChannelConfigImportResult | null
  onClose: () => void
}) {
  const t = useT()
  const result = props.result
  return (
    <WorkspaceDialog
      open={result !== null}
      title={t('admin.channelWorkspace.import.resultTitle')}
      onClose={props.onClose}
      footer={
        <Button variant="default" size="sm" onClick={props.onClose}>
          {t('admin.common.close')}
        </Button>
      }
    >
      {result && result.ok ? (
        <div className="flex flex-col gap-3">
          <p className="text-ui text-fg">
            {t('admin.channelWorkspace.import.resultSummary', {
              created: String(result.created.length),
              updated: String(result.updated.length),
              models: String(result.savedModels),
              tiers: String(result.savedTiers),
            })}
          </p>
          {result.created.length > 0 ? (
            <p className="text-caption text-success">
              {t('admin.channelWorkspace.import.created', { names: result.created.join(', ') })}
            </p>
          ) : null}
          {result.updated.length > 0 ? (
            <p className="text-caption text-fg">
              {t('admin.channelWorkspace.import.updated', { names: result.updated.join(', ') })}
            </p>
          ) : null}
          {result.errors.length > 0 ? (
            <div className="flex flex-col gap-1">
              <Notice tone="warning">{t('admin.channelWorkspace.import.partialFailure')}</Notice>
              <ul className="max-h-64 list-disc space-y-1 overflow-y-auto pl-5 text-caption text-danger">
                {result.errors.map((error, index) => (
                  <li key={`${error}-${index}`}>{error}</li>
                ))}
              </ul>
            </div>
          ) : null}
        </div>
      ) : result ? (
        <ResultFailureNotice result={result} />
      ) : null}
    </WorkspaceDialog>
  )
}

/**
 * 上游拉取候选勾选：默认勾选已存在模型，新模型由管理员主动勾选。
 * 支持关键词 / 能力 / 协议筛选，全选 / 取消 / 反选都只作用于当前可见候选；
 * 提交只回传选中的候选（空选择禁用提交）。
 */
export function UpstreamImportDialog(props: {
  open: boolean
  busy: boolean
  candidates: UpstreamCandidateRow[]
  existingKeys: string[]
  onCancel: () => void
  onImport: (selected: UpstreamCandidateRow[]) => void
}) {
  const t = useT()
  const [keyword, setKeyword] = useState('')
  const [capability, setCapability] = useState(IMPORT_FILTER_ALL)
  const [protocol, setProtocol] = useState(IMPORT_FILTER_ALL)
  const [selection, setSelection] = useState<string[] | null>(null)

  useEffect(() => {
    setKeyword('')
    setCapability(IMPORT_FILTER_ALL)
    setProtocol(IMPORT_FILTER_ALL)
    setSelection(null)
  }, [props.open, props.candidates])

  const selected = selection ?? initialImportSelection(props.candidates, props.existingKeys)
  const updateSelected = (next: string[]) => setSelection(next)

  const visible = filterImportCandidates(props.candidates, { keyword, capability, protocol })
  const visibleKeys = visible.map((item) => item.modelKey)
  const facets = importFacetOptions(props.candidates)
  const status = importCandidateStatus(props.candidates, visible)
  const summary = importSelectionSummary(visibleKeys, selected)
  const existing = existingImportKeys(props.existingKeys)
  const hasFilters = Boolean(keyword.trim() || capability !== IMPORT_FILTER_ALL || protocol !== IMPORT_FILTER_ALL)
  const capabilityLabel = (value: string) => {
    const key = capabilityKey(value)
    return key ? t(key) : value
  }
  const toggle = (key: string, checked: boolean) => {
    updateSelected(checked ? selectVisibleModels(selected, [key]) : deselectVisibleModels(selected, [key]))
  }

  return (
    <WorkspaceDialog
      open={props.open}
      title={t('admin.channelWorkspace.upstream.title')}
      description={t('admin.channelWorkspace.upstream.description', { count: String(props.candidates.length) })}
      wide
      busy={props.busy}
      onClose={props.onCancel}
      footer={
        <>
          <Button variant="ghost" size="sm" disabled={props.busy} onClick={props.onCancel}>
            {t('admin.common.cancel')}
          </Button>
          <Button
            variant="default"
            size="sm"
            disabled={props.busy || !summary.hasSelection}
            onClick={() => props.onImport(selectedImportCandidates(props.candidates, selected))}
          >
            {t('admin.channelWorkspace.upstream.import')}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-caption text-muted">{t('admin.channelWorkspace.upstream.hint')}</p>
        <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
          <Input
            type="search"
            className="min-w-0 flex-1"
            value={keyword}
            disabled={props.busy}
            placeholder={t('admin.channelWorkspace.upstream.searchPlaceholder')}
            aria-label={t('admin.channelWorkspace.upstream.searchPlaceholder')}
            onChange={(event) => setKeyword(event.target.value)}
          />
          <Select
            className="sm:w-36"
            value={capability}
            disabled={props.busy}
            aria-label={t('admin.channelWorkspace.upstream.filterCapability')}
            options={[
              { value: IMPORT_FILTER_ALL, label: t('admin.channelWorkspace.upstream.allCapabilities') },
              ...facets.capabilities.map((value) => ({ value, label: capabilityLabel(value) })),
            ]}
            onValueChange={setCapability}
          />
          <Select
            className="sm:w-40"
            value={protocol}
            disabled={props.busy}
            aria-label={t('admin.channelWorkspace.upstream.filterProtocol')}
            options={[
              { value: IMPORT_FILTER_ALL, label: t('admin.channelWorkspace.upstream.allProtocols') },
              ...facets.protocols.map((value) => ({ value, label: value })),
            ]}
            onValueChange={setProtocol}
          />
        </div>
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-line bg-surface px-3 py-2 text-caption text-fg">
          <span aria-live="polite">
            {t('admin.channelWorkspace.upstream.selected', {
              selected: String(summary.selectedCount),
              total: String(props.candidates.length),
            })}
            {hasFilters ? (
              <span className="ml-2 text-muted">
                {t('admin.channelWorkspace.upstream.filtered', { count: String(visible.length) })}
              </span>
            ) : null}
          </span>
          <div className="flex flex-wrap gap-2">
            <Button
              size="sm"
              disabled={props.busy || visible.length === 0 || summary.allVisibleSelected}
              onClick={() => updateSelected(selectVisibleModels(selected, visibleKeys))}
            >
              {t('admin.channelWorkspace.upstream.selectVisible')}
            </Button>
            <Button
              size="sm"
              disabled={props.busy || summary.selectedVisibleCount === 0}
              onClick={() => updateSelected(deselectVisibleModels(selected, visibleKeys))}
            >
              {t('admin.channelWorkspace.upstream.deselectVisible')}
            </Button>
            <Button
              size="sm"
              disabled={props.busy || visible.length === 0}
              onClick={() => updateSelected(invertVisibleSelection(selected, visibleKeys))}
            >
              {t('admin.channelWorkspace.upstream.invertVisible')}
            </Button>
          </div>
        </div>
        {!summary.hasSelection ? (
          <p className="text-caption text-muted">{t('admin.channelWorkspace.upstream.emptySelection')}</p>
        ) : null}
        <div className="flex max-h-[50vh] flex-col gap-2 overflow-y-auto rounded-md border border-line p-2">
          {status === 'no_candidates' ? (
            <p className="py-6 text-center text-caption text-muted">
              {t('admin.channelWorkspace.upstream.noCandidates')}
            </p>
          ) : status === 'no_match' ? (
            <p className="py-6 text-center text-caption text-muted">
              {t('admin.channelWorkspace.upstream.noMatch')}
            </p>
          ) : (
            visible.map((candidate) => {
              const key = candidate.modelKey
              const exists = isExistingImportModel(candidate, existing)
              return (
                <label
                  key={key}
                  className="flex flex-wrap items-center gap-2 rounded-md px-2 py-1.5 text-ui text-fg hover:bg-raised"
                >
                  <input
                    type="checkbox"
                    checked={selected.includes(key)}
                    disabled={props.busy}
                    onChange={(event) => toggle(key, event.target.checked)}
                  />
                  <span className="min-w-0 flex-1">
                    <span className="block break-all">{key}</span>
                    {candidate.displayName && candidate.displayName !== key ? (
                      <span className="block break-all text-caption text-muted">{candidate.displayName}</span>
                    ) : null}
                  </span>
                  <span className="flex shrink-0 flex-wrap items-center gap-1">
                    {exists ? (
                      <span className="rounded border border-line bg-raised px-1.5 py-0.5 text-caption text-muted">
                        {t('admin.channelWorkspace.upstream.existingBadge')}
                      </span>
                    ) : null}
                    {candidate.capability ? (
                      <span className="rounded border border-line bg-raised px-1.5 py-0.5 text-caption text-muted">
                        {capabilityLabel(candidate.capability)}
                      </span>
                    ) : null}
                    {candidate.protocol ? (
                      <span className="rounded border border-line bg-raised px-1.5 py-0.5 text-caption text-muted">
                        {candidate.protocol}
                      </span>
                    ) : null}
                  </span>
                </label>
              )
            })
          )}
        </div>
      </div>
    </WorkspaceDialog>
  )
}
