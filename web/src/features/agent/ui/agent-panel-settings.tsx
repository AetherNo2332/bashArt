import { Check, ListOrdered, MessageSquare, ShieldCheck, Sparkles } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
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
  showSkills?: boolean
  showPermissions?: boolean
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

  const defaultSkills = props.skills.filter((skill) => skill.source === 'default' || skill.locked)
  const selectableSkills = props.skills.filter((skill) => skill.source !== 'default' && !skill.locked)

  return (
    <div className="flex min-h-0 flex-1 flex-col bg-transparent">
      <AgentViewHeader
        titleKey="agent.settings.title"
        subtitleKey="agent.settings.subtitle"
        onBack={props.onBack}
        trailing={showSkills ? <Tag tone="default">{t('agent.settings.enabledCount', { n: props.skillIds.length })}</Tag> : undefined}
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
                  <div key={skill.id} className="flex items-start gap-3 rounded-xl border border-line-subtle bg-sunken p-3">
                    <Check className="mt-0.5 size-4 shrink-0 text-muted" />
                    <div className="min-w-0 flex-1">
                      <div className="text-ui font-medium text-fg">{skill.label}</div>
                      <div className="mt-1 text-caption text-muted">{t('agent.settings.defaultSkillNote')}</div>
                    </div>
                  </div>
                ))}
                {selectableSkills.map((skill) => {
                  const checked = props.skillIds.includes(skill.id)
                  return (
                    <button
                      key={skill.id}
                      type="button"
                      role="checkbox"
                      aria-checked={checked}
                      onClick={() => props.onToggleSkill(skill.id)}
                      className="flex w-full items-start gap-3 rounded-xl border border-line-subtle bg-sunken p-3 text-left transition-colors duration-[var(--motion-dur-fast)] ease-out-soft hover:bg-line-subtle"
                    >
                      <span className={cn('mt-0.5 grid size-4 shrink-0 place-items-center rounded-full border', checked ? 'border-accent bg-accent text-accent-fg' : 'border-line-strong')}>
                        {checked ? <Check className="size-3" /> : null}
                      </span>
                      <span className="min-w-0 flex-1">
                        <span className="block text-ui font-medium text-fg">{skill.label}</span>
                        <span className="mt-1 line-clamp-2 block text-caption text-muted">{skill.description || t('agent.settings.skillEmptyDesc')}</span>
                      </span>
                    </button>
                  )
                })}
              </div>
              <Button variant="outline" size="sm" className="mt-2 w-full" onClick={props.onOpenSkills} disabled={props.skills.length === 0}>
                <Sparkles className="size-3.5" />
                {t('agent.settings.openLibrary')}
              </Button>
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
