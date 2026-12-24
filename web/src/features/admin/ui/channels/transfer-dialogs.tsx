import { useEffect, useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import {
  filterImportModels,
  normalizeFetchModelKey,
} from '../../model/channel-workspace'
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

/** 上游拉取候选勾选：默认勾选已存在模型，新模型由管理员主动勾选。 */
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
  const [selected, setSelected] = useState<string[]>([])

  useEffect(() => {
    if (!props.open) return
    setKeyword('')
    const existing = new Set(props.existingKeys.map(normalizeFetchModelKey))
    setSelected(props.candidates.filter((item) => existing.has(normalizeFetchModelKey(item.modelKey))).map((item) => item.modelKey))
  }, [props.open, props.candidates, props.existingKeys])

  const visible = filterImportModels(props.candidates.map((item) => item.modelKey), keyword)
  const visibleSet = new Set(visible)
  const selectedVisible = visible.filter((key) => selected.includes(key)).length
  const toggle = (key: string, checked: boolean) => {
    setSelected((current) =>
      checked ? Array.from(new Set([...current, key])) : current.filter((item) => item !== key),
    )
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
            disabled={props.busy || selected.length === 0}
            onClick={() =>
              props.onImport(props.candidates.filter((item) => selected.includes(item.modelKey)))
            }
          >
            {t('admin.channelWorkspace.upstream.import')}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-caption text-muted">{t('admin.channelWorkspace.upstream.hint')}</p>
        <Input
          type="search"
          value={keyword}
          placeholder={t('admin.channelWorkspace.upstream.searchPlaceholder')}
          aria-label={t('admin.channelWorkspace.upstream.searchPlaceholder')}
          onChange={(event) => setKeyword(event.target.value)}
        />
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-line bg-surface px-3 py-2 text-caption text-fg">
          <span>
            {t('admin.channelWorkspace.upstream.selected', {
              selected: String(selected.length),
              total: String(props.candidates.length),
            })}
          </span>
          <div className="flex gap-2">
            <Button
              size="sm"
              disabled={props.busy || visible.length === 0 || selectedVisible === visible.length}
              onClick={() => setSelected((current) => Array.from(new Set([...current, ...visible])))}
            >
              {t('admin.channelWorkspace.upstream.selectVisible')}
            </Button>
            <Button
              size="sm"
              disabled={props.busy || selectedVisible === 0}
              onClick={() =>
                setSelected((current) => current.filter((key) => !visibleSet.has(key)))
              }
            >
              {t('admin.channelWorkspace.upstream.deselectVisible')}
            </Button>
          </div>
        </div>
        <div className="flex max-h-[50vh] flex-col gap-2 overflow-y-auto rounded-md border border-line p-2">
          {visible.length === 0 ? (
            <p className="py-6 text-center text-caption text-muted">
              {t('admin.channelWorkspace.upstream.noMatch')}
            </p>
          ) : (
            visible.map((key) => {
              const candidate = props.candidates.find((item) => item.modelKey === key)
              return (
                <label key={key} className="flex items-center gap-2 rounded-md px-2 py-1.5 text-ui text-fg hover:bg-raised">
                  <input
                    type="checkbox"
                    checked={selected.includes(key)}
                    disabled={props.busy}
                    onChange={(event) => toggle(key, event.target.checked)}
                  />
                  <span className="min-w-0 flex-1 break-all">{key}</span>
                  {candidate?.displayName && candidate.displayName !== key ? (
                    <span className="text-caption text-muted">{candidate.displayName}</span>
                  ) : null}
                  {candidate?.capability ? <span className="text-caption text-muted">{candidate.capability}</span> : null}
                </label>
              )
            })
          )}
        </div>
      </div>
    </WorkspaceDialog>
  )
}
