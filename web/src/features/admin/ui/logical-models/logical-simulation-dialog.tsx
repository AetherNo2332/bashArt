import { useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { Select } from '@/shared/ui/select'
import { Tag } from '@/shared/ui/tag'
import type { LogicalSimulationIntent, LogicalSimulationResult } from '../../model/types'
import { parseCapabilitySpecValue, simulationInputRows, validateSimulationIntent } from '../../model/logical-model-form'
import { ResultFailureNotice, WorkspaceDialog } from '../channels/dialog'
import { labelKeyForInput, labelKeyForOperation } from './capability-labels'

function candidateConfigText(value: unknown): string {
  if (value === null || value === undefined) return ''
  if (typeof value === 'string') return value
  return JSON.stringify(value)
}

export function LogicalSimulationDialog(props: {
  modelId: string
  initialIntent: LogicalSimulationIntent
  spec: unknown
  busy: boolean
  onClose: () => void
  onSimulate: (intent: LogicalSimulationIntent) => Promise<LogicalSimulationResult>
}) {
  const t = useT()
  const spec = parseCapabilitySpecValue(props.spec)
  const [intent, setIntent] = useState<LogicalSimulationIntent>(() => {
    if (!spec) return props.initialIntent
    const input = { ...props.initialIntent.input }
    for (const row of simulationInputRows(spec)) {
      if (!(row.name in input)) input[row.name] = row.defaultValue
    }
    return { ...props.initialIntent, input }
  })
  const [result, setResult] = useState<LogicalSimulationResult | null>(null)
  const [error, setError] = useState<{ kind: string; message: string } | null>(null)
  const [running, setRunning] = useState(false)
  const validation = spec ? validateSimulationIntent(spec, intent) : 'spec'
  const describeValidation = (code: string): string => {
    if (code === 'spec') return t('admin.logicalModel.validation.specUnavailable')
    if (code === 'operation') {
      const opKey = labelKeyForOperation(intent.operation)
      return opKey ? `${t('admin.logicalModel.validation.invalidOperation')}: ${t(opKey)}` : t('admin.logicalModel.validation.invalidOperation')
    }
    if (code.startsWith('input.')) {
      const name = code.slice('input.'.length)
      const inputKey = labelKeyForInput(name)
      return t('admin.logicalModel.validation.invalidInput', { name: inputKey ? t(inputKey) : name })
    }
    return code
  }
  const run = async () => {
    setRunning(true); setError(null)
    try { setResult(await props.onSimulate(intent)) }
    catch (err) { const value = err as { kind?: string; message?: string }; setError({ kind: value.kind ?? 'unknown', message: value.message ?? '' }) }
    finally { setRunning(false) }
  }
  return <WorkspaceDialog open title={t('admin.logicalModel.simulationTitle')} wide busy={running} onClose={props.onClose} footer={<Button onClick={() => void run()} disabled={validation !== '' || running || props.busy}>{t('admin.logicalModel.runSimulation')}</Button>}>
    <div className="flex flex-col gap-3">
      <div className="grid gap-3 md:grid-cols-2">
        <label className="flex flex-col gap-1 text-caption text-muted"><span>{t('admin.logicalModel.operation')}</span><Select value={intent.operation} options={(spec?.operations ?? []).map((value) => ({ value, label: value }))} onValueChange={(operation) => setIntent({ ...intent, operation })} /></label>
        {(spec ? simulationInputRows(spec) : []).map((row) => {
          const count = intent.input[row.name] ?? row.defaultValue
          return <label key={row.name} className="flex flex-col gap-1 text-caption text-muted">
            <span>{row.name}</span>
            <Input type="number" min={row.min} max={row.max} step={row.step} value={String(count)} onChange={(e) => setIntent({ ...intent, input: { ...intent.input, [row.name]: Number(e.target.value) } })} />
            <span className="text-muted">{t('admin.logicalModel.inputRange', { min: String(row.min), max: String(row.max) })}</span>
          </label>
        })}
      </div>
      {validation ? <Notice tone="warning">{t('admin.logicalModel.simulationInvalid')}: {describeValidation(validation)}</Notice> : null}
      {error ? <ResultFailureNotice result={{ ok: false, ...error }} /> : null}
      {result ? <div className="flex flex-col gap-2">
        <div className="flex flex-wrap items-center gap-2"><Tag tone={result.productMatch ? 'success' : 'danger'}>{t(result.productMatch ? 'admin.logicalModel.productMatch' : 'admin.logicalModel.noProductMatch')}</Tag>{result.errorCategory ? <Tag tone="danger">{result.errorCategory}</Tag> : null}</div>
        {result.productMatchReasons.length > 0 ? <Notice tone={result.productMatch ? 'info' : 'warning'}>{result.productMatchReasons.join(', ')}</Notice> : null}
        <div className="overflow-x-auto rounded-md border border-line"><table className="w-full min-w-[900px] text-left text-caption"><thead className="bg-raised text-muted"><tr>{[t('admin.logicalModel.sim.route'), t('admin.logicalModel.sim.channelModel'), t('admin.logicalModel.sim.channel'), t('admin.logicalModel.sim.enabled'), t('admin.logicalModel.priority'), t('admin.logicalModel.weight'), t('admin.logicalModel.sim.pool'), t('admin.logicalModel.sim.matched'), t('admin.logicalModel.sim.selected'), t('admin.logicalModel.sim.reasons'), t('admin.logicalModel.sim.config')].map((label) => <th key={label} className="px-2 py-2 font-medium">{label}</th>)}</tr></thead><tbody>{result.candidates.map((candidate) => <tr key={candidate.routeId} className={candidate.selected ? 'bg-success-soft' : 'border-t border-line'}><td className="px-2 py-2 font-mono">{candidate.routeId}</td><td className="px-2 py-2 font-mono">{candidate.channelModelId}</td><td className="px-2 py-2 font-mono">{candidate.channelId}</td><td className="px-2 py-2">{candidate.enabled && candidate.channelEnabled && candidate.channelModelEnabled ? t('admin.common.yes') : t('admin.common.no')}</td><td className="px-2 py-2">{candidate.priority}</td><td className="px-2 py-2">{candidate.weight}</td><td className="px-2 py-2">{String(candidate.inPool)}</td><td className="px-2 py-2">{String(candidate.matched)}</td><td className="px-2 py-2">{String(candidate.selected)}</td><td className="max-w-64 px-2 py-2">{candidate.reasons.join(', ')}</td><td className="max-w-64 truncate px-2 py-2 font-mono" title={candidateConfigText(candidate.capabilityConfig)}>{candidateConfigText(candidate.capabilityConfig) || '--'}</td></tr>)}</tbody></table></div>
      </div> : null}
    </div>
  </WorkspaceDialog>
}
