import { useMemo, useState } from 'react'
import { useT } from '@/i18n/react'
import { Check, RefreshCw, Search } from 'lucide-react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { Tag } from '@/shared/ui/tag'
import type { ProtocolMetadataDTO } from '@/capabilities/protocol'
import {
  protocolCatalogFailure,
  protocolFailureKey,
  protocolFieldCount,
  protocolSelectionIssue,
  selectProtocolCatalog,
} from '../../model/protocol-catalog'

/**
 * 协议选择器（受控、纯呈现、无 IO）：按当前能力过滤协议目录、按关键字搜索、按厂商分组展示。
 * 目录加载失败时按 `ProtocolError.kind` 给出分类化提示与重试入口；不伪造空目录为「无可用协议」。
 */
export function ProtocolPicker(props: {
  protocols: readonly ProtocolMetadataDTO[]
  capability: string
  value: string
  error?: unknown
  disabled?: boolean
  onRetry?: () => void
  onChange: (protocolId: string) => void
}) {
  const t = useT()
  const [keyword, setKeyword] = useState('')
  const failure = protocolCatalogFailure(props.error)
  const selectedIssue = protocolSelectionIssue(props.protocols, props.capability, props.value)
  const groups = useMemo(
    () => selectProtocolCatalog(props.protocols, { keyword, capability: props.capability }),
    [props.protocols, keyword, props.capability],
  )
  const catalogEmpty = props.protocols.length === 0

  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <label className="relative min-w-48 flex-1">
          <span className="sr-only">{t('admin.channelWorkspace.protocolPicker.search')}</span>
          <Search className="pointer-events-none absolute left-2 top-1/2 size-4 -translate-y-1/2 text-muted" />
          <Input
            className="pl-8"
            disabled={props.disabled}
            value={keyword}
            placeholder={t('admin.channelWorkspace.protocolPicker.searchPlaceholder')}
            onChange={(event) => setKeyword(event.target.value)}
          />
        </label>
        {props.onRetry ? (
          <Button variant="outline" size="sm" disabled={props.disabled} onClick={props.onRetry}>
            <RefreshCw className="size-3.5" />
            {t('admin.channelWorkspace.protocolPicker.retry')}
          </Button>
        ) : null}
      </div>

      {failure ? (
        <Notice tone="warning">
          <div className="flex flex-col gap-1">
            <span>{t(protocolFailureKey(failure.kind))}</span>
            {failure.message ? <span className="break-all opacity-80">{failure.message}</span> : null}
          </div>
        </Notice>
      ) : null}

      {selectedIssue === 'not_found' || selectedIssue === 'disabled' || selectedIssue === 'capability_mismatch' ? (
        <Notice tone="warning">
          {t(
            selectedIssue === 'not_found'
              ? 'admin.channelWorkspace.protocolPicker.selectedNotFound'
              : selectedIssue === 'disabled'
                ? 'admin.channelWorkspace.protocolPicker.selectedDisabled'
                : 'admin.channelWorkspace.protocolPicker.selectedCapabilityMismatch',
          )}
        </Notice>
      ) : null}

      {catalogEmpty && !failure ? (
        <Notice tone="info">{t('admin.channelWorkspace.protocolPicker.empty')}</Notice>
      ) : null}

      {!catalogEmpty && groups.length === 0 ? (
        <Notice tone="info">
          {keyword.trim() === ''
            ? t('admin.channelWorkspace.protocolPicker.emptyCapability')
            : t('admin.channelWorkspace.protocolPicker.emptySearch')}
        </Notice>
      ) : null}

      {groups.length > 0 ? (
        <div className="flex max-h-64 flex-col gap-2 overflow-y-auto rounded-md border border-line bg-surface p-2">
          {groups.map((group) => (
            <div key={group.vendor || '__unknown__'} className="flex flex-col gap-1">
              <div className="flex items-center justify-between gap-2 px-1 text-caption text-muted">
                <span className="font-medium">
                  {group.vendor || t('admin.channelWorkspace.protocolPicker.unknownVendor')}
                </span>
                <span className="tabular-nums">
                  {t('admin.channelWorkspace.protocolPicker.groupCount', {
                    count: String(group.items.length),
                  })}
                </span>
              </div>
              <div className="flex flex-col gap-1">
                {group.items.map((protocol) => {
                  const selected = protocol.id === props.value
                  const fields = protocolFieldCount(protocol)
                  return (
                    <button
                      key={protocol.id}
                      type="button"
                      aria-pressed={selected}
                      disabled={props.disabled}
                      onClick={() => props.onChange(protocol.id)}
                      className={
                        selected
                          ? 'flex w-full items-start gap-2 rounded-md bg-control-selected-bg px-2 py-1.5 text-left text-ui text-control-selected-fg'
                          : 'flex w-full items-start gap-2 rounded-md px-2 py-1.5 text-left text-ui text-fg hover:bg-raised disabled:cursor-not-allowed disabled:text-muted'
                      }
                    >
                      <span className="mt-0.5 inline-flex size-4 shrink-0 items-center justify-center">
                        {selected ? <Check className="size-4" /> : null}
                      </span>
                      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                        <span className="flex flex-wrap items-center gap-2">
                          <span className="font-medium">{protocol.name}</span>
                          <span className="text-caption text-muted">{protocol.id}</span>
                          {protocol.version ? (
                            <span className="text-caption text-muted">v{protocol.version}</span>
                          ) : null}
                          {fields > 0 ? (
                            <Tag tone="info">
                              {t('admin.channelWorkspace.protocolPicker.fieldCount', {
                                count: String(fields),
                              })}
                            </Tag>
                          ) : null}
                        </span>
                        {protocol.description ? (
                          <span className="truncate text-caption text-muted">{protocol.description}</span>
                        ) : null}
                      </span>
                    </button>
                  )
                })}
              </div>
            </div>
          ))}
        </div>
      ) : null}
    </div>
  )
}
