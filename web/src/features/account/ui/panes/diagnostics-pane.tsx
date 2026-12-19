import { useState } from 'react'
import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Segmented } from '@/shared/ui/segmented'
import { Textarea } from '@/shared/ui/textarea'
import {
  DIAGNOSTIC_WINDOWS,
  MAX_DIAGNOSTIC_DESCRIPTION,
  MAX_DIAGNOSTIC_EVENTS,
  diagnoseDescription,
  type DiagnosticWindow,
} from '../../model/diagnostics'
import { FieldRow } from '@/shared/ui/field-row'
import { Notice } from '@/shared/ui/notice'
import { SettingsCard } from '../controls/settings-card'
import type { PaneProps } from './shared'

const WINDOW_LABELS: Record<DiagnosticWindow, MessageKey> = {
  '15m': 'account.diagnostics.window.15m',
  '30m': 'account.diagnostics.window.30m',
  '1h': 'account.diagnostics.window.1h',
  '24h': 'account.diagnostics.window.24h',
}

/**
 * 诊断：时间窗、事件上限、任务 / API 计数预览、问题描述、导出诊断包。
 * 任务 / 审计明细合同未对齐（B-04），计数预览与导出 disabled，脱敏说明常驻。
 */
export function DiagnosticsPane({ ports }: PaneProps) {
  const t = useT()
  const [window, setWindow] = useState<DiagnosticWindow>('15m')
  const [description, setDescription] = useState('')
  const [bundleId, setBundleId] = useState<string | null>(null)

  const diag = diagnoseDescription(description)
  const windowOptions = DIAGNOSTIC_WINDOWS.map((item) => ({
    value: item,
    label: t(WINDOW_LABELS[item]),
  }))

  const onExport = async () => {
    const result = await ports.exportDiagnostics(description, window)
    if (result) setBundleId(result.bundleId)
  }

  return (
    <div className="flex flex-col gap-4">
      <SettingsCard title={t('account.diagnostics.title')} description={t('account.diagnostics.description')}>
        <FieldRow label={t('account.diagnostics.window')}>
          <Segmented
            value={window}
            options={windowOptions}
            onValueChange={setWindow}
            aria-label={t('account.diagnostics.window')}
          />
        </FieldRow>

        <div className="grid gap-4 sm:grid-cols-2">
          <div className="rounded-md bg-control-surface px-3 py-2">
            <p className="text-caption text-muted">{t('account.diagnostics.eventsCap')}</p>
            <p className="mt-1 text-body font-semibold text-fg">{MAX_DIAGNOSTIC_EVENTS}</p>
          </div>
          <div className="rounded-md bg-control-surface px-3 py-2">
            <p className="text-caption text-muted">{t('account.diagnostics.taskApiCount')}</p>
            <p className="mt-1 text-body font-semibold text-fg">—</p>
          </div>
        </div>

        <FieldRow
          label={t('account.diagnostics.descriptionLabel')}
          hint={t('account.diagnostics.descriptionHint', { max: MAX_DIAGNOSTIC_DESCRIPTION })}
        >
          <Textarea
            rows={5}
            value={description}
            maxLength={MAX_DIAGNOSTIC_DESCRIPTION}
            onChange={(event) => setDescription(event.target.value)}
            placeholder={t('account.diagnostics.descriptionPlaceholder')}
          />
          <p className={diag.ok ? 'text-caption text-muted' : 'text-caption text-danger'}>
            {t('account.diagnostics.remaining', { count: Math.max(0, diag.remaining) })}
          </p>
        </FieldRow>

        <Notice radius="lg" tone="info">{t('account.diagnostics.desensitizeHint')}</Notice>

        <div className="flex items-center justify-between gap-2">
          {bundleId ? (
            <span className="text-caption text-muted">
              {t('account.diagnostics.exported', { id: bundleId })}
            </span>
          ) : (
            <span />
          )}
          <div className="flex shrink-0 items-center gap-2">
            <Button variant="default" size="sm" disabled onClick={() => void onExport()}>
              {t('account.diagnostics.export')}
            </Button>
          </div>
        </div>
        <Notice radius="lg" tone="warning">{t('account.diagnostics.unavailable')}</Notice>
      </SettingsCard>
    </div>
  )
}
