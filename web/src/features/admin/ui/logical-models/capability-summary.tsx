import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { Tag } from '@/shared/ui/tag'
import { normalizeSpecScalar, type CapabilitySpec } from '../../model/capability-specs'
import { summarizeCapabilitySpec, type SummaryToken } from '../../model/logical-capability-view'
import {
  labelKeyForInput,
  labelKeyForOption,
  labelKeyForOperation,
  scalarKey,
  scalarLabelKey,
  unitKeyForInput,
  unitKeyForOption,
} from './capability-labels'

/** 单枚摘要标签的文案：已知名称取译文，未登记回退原始键名。 */
function formatToken(t: ReturnType<typeof useT>, token: SummaryToken): string {
  switch (token.kind) {
    case 'operation': {
      const labelKey = labelKeyForOperation(token.name)
      return labelKey ? t(labelKey) : token.name
    }
    case 'input': {
      const label = labelKeyForInput(token.name) ? t(labelKeyForInput(token.name)!) : token.name
      const unitKey = unitKeyForInput(token.name)
      const unit = unitKey ? t(unitKey) : ''
      return `${label} ${token.min}-${token.max}${unit}`
    }
    case 'optionValues': {
      const label = labelKeyForOption(token.name) ? t(labelKeyForOption(token.name)!) : token.name
      const values = token.values.map((value) => scalarLabel(t, value)).join('/')
      return `${label} ${values}`
    }
    case 'optionRange': {
      const label = labelKeyForOption(token.name) ? t(labelKeyForOption(token.name)!) : token.name
      const unitKey = unitKeyForOption(token.name)
      const unit = unitKey ? t(unitKey) : ''
      return `${label} ${token.min}-${token.max}${unit}`
    }
  }
}

function scalarLabel(t: ReturnType<typeof useT>, value: unknown): string {
  const key = scalarLabelKey(value)
  return key ? t(key) : String(normalizeSpecScalar(value))
}

function tokenKey(token: SummaryToken): string {
  if (token.kind === 'optionValues') return `${token.kind}:${token.name}:${token.values.map(scalarKey).join(',')}`
  if (token.kind === 'optionRange') return `${token.kind}:${token.name}:${token.min}-${token.max}:${token.step ?? ''}`
  return `${token.kind}:${token.name}`
}

/**
 * 列表「创作端能力」摘要：operations + 参考素材区间 + 参数值域 / 范围。
 * - 无规格载荷（无 active revision）→ 基础能力；
 * - 有 active revision 但规格载荷非法 / 形状不符（`invalid`）→ 显式「规格不可用」，不回退基础能力；
 * - 有效规格 → 派生标签（空 tokens 仍展示基础能力）。
 */
export function CapabilitySummary(props: { spec: CapabilitySpec | null | undefined; invalid?: boolean }) {
  const t = useT()
  if (props.invalid) {
    return <span className="text-caption text-danger">{t('admin.logicalModel.summary.invalid')}</span>
  }
  const tokens = summarizeCapabilitySpec(props.spec)
  if (tokens.length === 0) {
    return <span className="text-caption text-muted">{t('admin.logicalModel.summary.basic')}</span>
  }
  const visible = tokens.slice(0, 4)
  return (
    <div className="flex min-w-0 max-w-full flex-wrap gap-1">
      {visible.map((token) => (
        <Tag key={tokenKey(token)} className="max-w-full whitespace-normal break-all text-left leading-5">
          {formatToken(t, token)}
        </Tag>
      ))}
      {tokens.length > 4 ? <Tag>+{tokens.length - 4}</Tag> : null}
    </div>
  )
}
