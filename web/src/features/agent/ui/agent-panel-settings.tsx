import { Check, ExternalLink, ListOrdered, MessageSquare, ShieldCheck, Sparkles } from 'lucide-react'
import { formatNumber } from '@/i18n'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import {
  buildSkillPromptBudget,
  effectiveSkillIds,
  type SkillPromptBudgetEntry,
  type SkillPromptBudgetInput,
} from '@/lib/skill-prompt-budget'
import { Select } from '@/shared/ui/select'
import { Tag } from '@/shared/ui/tag'
import { Button } from '@/shared/ui/button'
import { cn } from '@/shared/ui/cn'
import { controlEnabled } from '../model/panel-config'
import { reasoningOptionsForModel } from '../model/reasoning-options'
import type {
  AgentCapabilities,
  AgentPanelBindings,
  AgentPanelConfig,
  AgentPermissionMode,
  ModelOption,
  PanelControls,
  SendMode,
  SkillSummary,
} from '../model/types'
import { AgentViewHeader } from './agent-view-header'

/**
 * 设置视图：默认发送方式卡片、推理 / 模型 / 权限控件、技能段、能力只读明细、域扩展槽。
 * 间距 / 圆角 / 底色对齐老 `AgentPanelSettings`：卡片底 bg-sunken，分区 space-y-6。
 */

const CONTROL_LABEL_KEY: Record<keyof PanelControls, string> = {
  sendMode: 'agent.settings.defaultSendMode',
  reasoning: 'agent.control.reasoning',
  modelPicker: 'agent.control.model',
  permissions: 'agent.control.permission',
  skills: 'agent.control.skills',
  approvalAccessory: 'agent.approval.badge',
}

const SEND_MODE_META: readonly { value: SendMode; icon: typeof ListOrdered; descKey: MessageKey }[] = [
  { value: 'queue', icon: ListOrdered, descKey: 'agent.settings.sendModeQueue.desc' },
  { value: 'interject', icon: MessageSquare, descKey: 'agent.settings.sendModeInterject.desc' },
]


function SectionLabel({ label, hint }: { label: string; hint?: string }) {
  return (
    <div className="mb-2 flex items-center justify-between text-ui font-semibold text-fg">
      <span>{label}</span>
      {hint ? <span className="text-label font-normal text-muted">{hint}</span> : null}
    </div>
  )
}

export interface AgentPanelSettingsProps {
  config: AgentPanelConfig | null
  capabilities: AgentCapabilities
  bindings: AgentPanelBindings
  sendMode: SendMode
  onSendModeChange: (mode: SendMode) => void
  reasoningLevel: string
  onReasoningChange: (level: string) => void
  permissionMode: AgentPermissionMode
  onPermissionChange: (mode: AgentPermissionMode) => void
  skillIds: string[]
  skills: SkillSummary[]
  models: readonly ModelOption[]
  modelId: string | undefined
  onModelChange: (id: string) => void
  onToggleSkill: (id: string) => void
  onBack: () => void
  onOpenSkills: () => void
  /** app 注入的 `/skills` 管理动作；与 onNavigate 二选一。 */
  onManageSkills?: () => void
  /** app 注入的导航回调；未提供 onManageSkills 时以 `/skills` 调用。 */
  onNavigate?: (to: string) => void
  showSkills?: boolean
  showPermissions?: boolean
}

function isLockedSkill(skill: SkillSummary): boolean {
  return skill.locked || skill.source === 'default'
}

function toBudgetInput(skill: SkillSummary): SkillPromptBudgetInput {
  return {
    id: skill.id,
    name: skill.label,
    ...(skill.version ? { version: skill.version } : {}),
    ...(typeof skill.instructions === 'string' ? { instructions: skill.instructions } : {}),
    ...(typeof skill.estimatedTokens === 'number' ? { estimatedTokens: skill.estimatedTokens } : {}),
  }
}

export function AgentPanelSettings(props: AgentPanelSettingsProps) {
  const t = useT()
  const showSkills = props.showSkills ?? true
  const showPermissions = props.showPermissions ?? props.capabilities.permissionModes.length > 0
  const selectedModel = props.models.find((model) => model.id === props.modelId)
  const reasoningOptions = reasoningOptionsForModel(selectedModel?.reasoning).map((option) => ({
    value: option.value,
    label: t(option.labelKey),
  }))
  const enabledControls = (Object.keys(CONTROL_LABEL_KEY) as (keyof PanelControls)[]).filter((key) => {
    if (!showSkills && key === 'skills') return false
    if (!showPermissions && key === 'permissions') return false
    return props.config ? controlEnabled(props.config, key) : false
  })

  const extensionSlots = [
    ...(props.config?.extensions ?? []),
    ...props.bindings.extensions.map((slot) => slot.id),
  ]

  const defaultSkills = props.skills.filter(isLockedSkill)
  const selectableSkills = props.skills.filter((skill) => !isLockedSkill(skill))
  const effectiveIds = effectiveSkillIds(defaultSkills, props.skillIds)
  const effectiveIdSet = new Set(effectiveIds)
  const budgetInputs: SkillPromptBudgetInput[] = effectiveIds.map((id) => {
    const skill = props.skills.find((item) => item.id === id)
    return skill ? toBudgetInput(skill) : { id }
  })
  const budget = buildSkillPromptBudget(budgetInputs)
  const catalogEntries = new Map<string, SkillPromptBudgetEntry>(
    buildSkillPromptBudget(props.skills.map(toBudgetInput)).entries.map((entry) => [entry.id, entry]),
  )
  const limitLabel = formatNumber(budget.limitChars)

  const budgetTextFor = (entry: SkillPromptBudgetEntry | undefined): string => {
    if (!entry || entry.missingInstructions) return t('agent.skills.budget.itemMissing')
    return t('agent.skills.budget.item', {
      chars: formatNumber(entry.chars),
      tokens: formatNumber(entry.tokens),
    })
  }

  const canManageSkills = props.onManageSkills !== undefined || props.onNavigate !== undefined
  const handleManageSkills = () => {
    if (props.onManageSkills) {
      props.onManageSkills()
      return
    }
    props.onNavigate?.('/skills')
  }

  // 默认 / 锁定技能始终自动生效：行内无开关入口，命中默认 id 也不外抛 toggle。
  const handleToggleSkill = (skill: SkillSummary) => {
    if (isLockedSkill(skill)) return
    props.onToggleSkill(skill.id)
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col bg-transparent">
      <AgentViewHeader
        titleKey="agent.settings.title"
        subtitleKey="agent.settings.subtitle"
        onBack={props.onBack}
        trailing={showSkills ? <Tag tone="default">{t('agent.settings.enabledCount', { n: effectiveIds.length })}</Tag> : undefined}
      />

      <div className="thin-scrollbar min-h-0 flex-1 overflow-y-auto px-6 py-6 lg:px-10">
        <div className="mx-auto flex w-full max-w-[960px] flex-col gap-6">
          <section>
            <SectionLabel label={t('agent.settings.defaultSendMode')} hint={t('agent.settings.sendModeHint')} />
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              {SEND_MODE_META.map((meta) => {
                const Icon = meta.icon
                const selected = props.sendMode === meta.value
                return (
                  <button
                    key={meta.value}
                    type="button"
                    aria-pressed={selected}
                    onClick={() => props.onSendModeChange(meta.value)}
                    className={cn(
                      'rounded-xl border bg-sunken p-4 text-left transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
                      selected ? 'border-accent' : 'border-line-subtle hover:border-line hover:bg-line-subtle/40',
                    )}
                  >
                    <span className="flex items-center gap-2 text-ui font-semibold text-fg">
                      <Icon className="size-4 text-muted" />
                      {meta.value === 'queue' ? t('agent.composer.queue') : t('agent.composer.interject')}
                    </span>
                    <span className="mt-2 block text-caption leading-5 text-muted">{t(meta.descKey)}</span>
                  </button>
                )
              })}
            </div>
            <p className="mt-2.5 text-caption leading-5 text-muted">{t('agent.settings.sendModeFootnote')}</p>
          </section>

          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <section className="min-w-0">
              <SectionLabel label={t('agent.control.reasoning')} hint={t('agent.settings.reasoningHint')} />
              <Select
                value={props.reasoningLevel}
                options={reasoningOptions}
                onValueChange={props.onReasoningChange}
                aria-label={t('agent.control.reasoning')}
                className="h-10 rounded-xl border-line-subtle bg-sunken px-3.5 shadow-none"
              />
            </section>

            <section className="min-w-0">
              <SectionLabel label={t('agent.control.model')} hint={t('agent.settings.modelHint')} />
              {props.models.length > 0 ? (
                <Select
                  value={props.modelId}
                  options={props.models.map((model) => ({ value: model.id, label: model.label }))}
                  onValueChange={props.onModelChange}
                  aria-label={t('agent.control.model')}
                  className="h-10 rounded-xl border-line-subtle bg-sunken px-3.5 shadow-none"
                />
              ) : (
                <div className="flex h-10 items-center rounded-xl border border-line-subtle bg-sunken px-3.5">
                  <Tag tone="warning">{t('agent.control.modelUnavailable')}</Tag>
                </div>
              )}
            </section>
          </div>

          {showPermissions ? (
            <section>
              <SectionLabel label={t('agent.control.permission')} hint={t('agent.settings.permissionHint')} />
              <div className="flex items-center gap-3 rounded-xl border border-line-subtle bg-sunken p-4">
                <ShieldCheck className="size-4 shrink-0 text-muted" />
                <div className="min-w-0 flex-1">
                  <div className="text-caption font-medium text-fg">
                    {props.permissionMode === 'auto' ? t('agent.control.permission.auto') : t('agent.control.permission.requestApproval')}
                  </div>
                  <div className="mt-0.5 text-label text-muted">
                    {props.capabilities.permissionModes.map((mode) => (mode === 'auto' ? t('agent.control.permission.auto') : t('agent.control.permission.requestApproval'))).join(' / ')}
                  </div>
                </div>
                <div className="flex shrink-0 gap-1">
                  {props.capabilities.permissionModes.map((mode) =>
                    mode === props.permissionMode ? null : (
                      <Button key={mode} size="sm" variant="outline" onClick={() => props.onPermissionChange(mode)}>
                        {mode === 'auto' ? t('agent.control.permission.auto') : t('agent.control.permission.requestApproval')}
                      </Button>
                    ),
                  )}
                </div>
              </div>
            </section>
          ) : null}

          {showSkills ? (
            <section>
              <SectionLabel label={t('agent.control.skills')} hint={t('agent.settings.skillsHint.selectable')} />
              <div className="space-y-1.5">
                {defaultSkills.map((skill) => (
                  <div
                    key={skill.id}
                    data-skill-id={skill.id}
                    data-skill-locked={skill.id}
                    className="flex items-start gap-3 rounded-xl border border-line-subtle bg-sunken p-3"
                  >
                    <Check className="mt-0.5 size-4 shrink-0 text-muted" />
                    <div className="min-w-0 flex-1">
                      <div className="text-ui font-medium text-fg">{skill.label}</div>
                      <div className="mt-1 text-caption text-muted">{t('agent.settings.defaultSkillNote')}</div>
                      <div className="mt-1 text-caption tabular-nums text-muted" data-skill-budget={skill.id}>
                        {budgetTextFor(catalogEntries.get(skill.id))}
                      </div>
                    </div>
                  </div>
                ))}
                {selectableSkills.map((skill) => {
                  const checked = effectiveIdSet.has(skill.id)
                  return (
                    <button
                      key={skill.id}
                      type="button"
                      role="checkbox"
                      aria-checked={checked}
                      data-skill-id={skill.id}
                      onClick={() => handleToggleSkill(skill)}
                      className="flex w-full items-start gap-3 rounded-xl border border-line-subtle bg-sunken p-3 text-left transition-colors duration-[var(--motion-dur-fast)] ease-out-soft hover:bg-line-subtle"
                    >
                      <span className={cn('mt-0.5 grid size-4 shrink-0 place-items-center rounded-full border', checked ? 'border-accent bg-accent text-accent-fg' : 'border-line-strong')}>
                        {checked ? <Check className="size-3" /> : null}
                      </span>
                      <span className="min-w-0 flex-1">
                        <span className="block text-ui font-medium text-fg">{skill.label}</span>
                        <span className="mt-1 line-clamp-2 block text-caption text-muted">{skill.description || t('agent.settings.skillEmptyDesc')}</span>
                        <span className="mt-1 block text-caption tabular-nums text-muted" data-skill-budget={skill.id}>
                          {budgetTextFor(catalogEntries.get(skill.id))}
                        </span>
                      </span>
                    </button>
                  )
                })}
              </div>
              <div
                data-agent-skill-budget
                className="mt-2 rounded-xl border border-line-subtle bg-sunken p-3"
              >
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="text-caption font-semibold text-fg">{t('agent.settings.budgetTitle')}</span>
                  <span className="text-caption tabular-nums text-muted" data-agent-skill-budget-total>
                    {t('agent.skills.budget.total', {
                      chars: formatNumber(budget.totalChars),
                      limit: limitLabel,
                      tokens: formatNumber(budget.totalTokens),
                    })}
                  </span>
                </div>
                {budget.exceeded ? (
                  <p role="alert" className="mt-1.5 text-caption text-warning" data-agent-skill-budget-over>
                    {t('agent.skills.budget.over', { limit: limitLabel, over: formatNumber(budget.overBy) })}
                  </p>
                ) : (
                  <p className="mt-1.5 text-caption text-muted" data-agent-skill-budget-note>
                    {t('agent.skills.budget.note', { limit: limitLabel })}
                  </p>
                )}
                {budget.missingInstructions > 0 ? (
                  <p className="mt-1 text-caption text-muted" data-agent-skill-budget-missing>
                    {t('agent.skills.budget.missing', { n: budget.missingInstructions })}
                  </p>
                ) : null}
                <details className="mt-2 text-caption text-muted">
                  <summary className="cursor-pointer select-none text-label font-medium text-fg" data-agent-skill-budget-preview-toggle>
                    {t('agent.skills.budget.previewToggle')}
                  </summary>
                  <p className="mt-1.5 leading-5">{t('agent.skills.budget.previewHint', { limit: limitLabel })}</p>
                  {budget.previewTruncated ? (
                    <p className="mt-1 text-warning" data-agent-skill-budget-preview-truncated>
                      {t('agent.skills.budget.previewTruncated', { limit: limitLabel })}
                    </p>
                  ) : null}
                  {budget.preview !== '' ? (
                    <pre
                      aria-label={t('agent.skills.budget.previewLabel')}
                      data-agent-skill-budget-preview
                      className="thin-scrollbar mt-2 max-h-64 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-app/60 p-2 font-mono text-label leading-5 text-fg"
                    >
                      {budget.preview}
                    </pre>
                  ) : (
                    <p className="mt-2 text-caption text-muted" data-agent-skill-budget-preview-empty>
                      {t('agent.skills.budget.previewEmpty')}
                    </p>
                  )}
                </details>
              </div>
              <div className="mt-2 flex flex-col gap-2">
                <Button variant="outline" size="sm" className="w-full" onClick={props.onOpenSkills} disabled={props.skills.length === 0}>
                  <Sparkles className="size-3.5" />
                  {t('agent.settings.openLibrary')}
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  className="w-full"
                  onClick={handleManageSkills}
                  disabled={!canManageSkills}
                  aria-label={t('agent.skills.manage')}
                  data-agent-skills-manage
                >
                  <ExternalLink className="size-3.5" />
                  {t('agent.skills.manage')}
                </Button>
              </div>
            </section>
          ) : null}

          <section>
            <SectionLabel label={t('agent.settings.capabilitiesTitle')} />
            <div className="space-y-1.5 rounded-xl border border-line-subtle bg-sunken/60 p-4 text-caption text-muted">
              <p>
                {t('agent.settings.req.text')}：{props.capabilities.available ? t('agent.settings.req.text') : t('agent.settings.req.undeclared')}
              </p>
              <p>
                {t('agent.settings.userSkills.allow')}：{props.capabilities.skills.length > 0 ? t('agent.settings.userSkills.allow') : t('agent.settings.userSkills.deny')}
              </p>
              <p>
                {t('agent.settings.writeTools.granted')}：{props.capabilities.writeTools.length > 0 ? t('agent.settings.writeTools.granted') : t('agent.settings.writeTools.readonly')}
              </p>
            </div>
          </section>

          {enabledControls.length > 0 ? (
            <section>
              <SectionLabel label={t('agent.settings.controls')} />
              <div className="flex flex-wrap gap-2">
                {enabledControls.map((key) => (
                  <Tag key={key} tone="default">
                    {t(CONTROL_LABEL_KEY[key] as MessageKey)}
                  </Tag>
                ))}
              </div>
            </section>
          ) : null}

          <section>
            <SectionLabel label={t('agent.settings.extensions')} />
            {extensionSlots.length === 0 ? (
              <span className="text-caption text-muted">{t('agent.settings.controlsEmpty')}</span>
            ) : (
              <div className="flex flex-wrap gap-2">
                {extensionSlots.map((slot) => (
                  <Tag key={slot} tone="default">
                    {t('agent.settings.extensionSlot' as MessageKey, { slot })}
                  </Tag>
                ))}
              </div>
            )}
          </section>
        </div>
      </div>
    </div>
  )
}
