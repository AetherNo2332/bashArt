import { ShieldAlert, ShieldCheck } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Segmented } from '@/shared/ui/segmented'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import { Tag } from '@/shared/ui/tag'
import { controlEnabled } from '../model/panel-config'
import type {
  AgentPanelConfig,
  AgentPermissionMode,
  ModelOption,
  SkillSummary,
} from '../model/types'

/**
 * 对话控件行：模型选择 / 推理强度 / 执行权限 / 技能勾选。
 * 控件可见性由静态 config 的 controls 决定；目录缺口时选项空 + disabled。
 */

const REASONING_LEVELS = [
  { value: 'low', labelKey: 'agent.reasoning.low' },
  { value: 'balanced', labelKey: 'agent.reasoning.balanced' },
  { value: 'high', labelKey: 'agent.reasoning.high' },
] as const

const PERMISSION_MODES: readonly { value: AgentPermissionMode; labelKey: string }[] = [
  { value: 'request_approval', labelKey: 'agent.control.permission.requestApproval' },
  { value: 'auto', labelKey: 'agent.control.permission.auto' },
]

export interface AgentControlsProps {
  config: AgentPanelConfig | null
  capabilities: { permissionModes: readonly AgentPermissionMode[]; skills: readonly string[] }
  models: readonly ModelOption[]
  skills: readonly SkillSummary[]
  modelId: string | undefined
  reasoningLevel: string
  permissionMode: AgentPermissionMode
  skillIds: readonly string[]
  onModelChange: (id: string) => void
  onReasoningChange: (level: string) => void
  onPermissionChange: (mode: AgentPermissionMode) => void
  onToggleSkill: (id: string) => void
}

export function AgentControls(props: AgentControlsProps) {
  const t = useT()
  const enabled = (key: 'modelPicker' | 'reasoning' | 'permissions' | 'skills') =>
    props.config ? controlEnabled(props.config, key) : false

  const modelOptions = props.models.map((model) => ({ value: model.id, label: model.label }))
  const availablePermissions = PERMISSION_MODES.filter((option) =>
    props.capabilities.permissionModes.includes(option.value),
  )

  return (
    <div className="flex flex-col gap-2">
      {enabled('modelPicker') ? (
        <div className="flex items-center gap-2">
          <span className="w-20 shrink-0 text-caption text-muted">{t('agent.control.model')}</span>
          <Select
            value={props.modelId}
            options={modelOptions}
            disabled={modelOptions.length === 0}
            placeholder={t('agent.control.modelUnavailable')}
            onValueChange={props.onModelChange}
            aria-label={t('agent.control.model')}
          />
        </div>
      ) : null}

      {enabled('reasoning') ? (
        <div className="flex items-center gap-2">
          <span className="w-20 shrink-0 text-caption text-muted">{t('agent.control.reasoning')}</span>
          <Segmented
            value={props.reasoningLevel}
            options={REASONING_LEVELS.map((level) => ({
              value: level.value,
              label: t(level.labelKey as MessageKey),
            }))}
            onValueChange={props.onReasoningChange}
            aria-label={t('agent.control.reasoning')}
          />
        </div>
      ) : null}

      {enabled('permissions') ? (
        <div className="flex items-center gap-2">
          <span className="w-20 shrink-0 text-caption text-muted">{t('agent.control.permission')}</span>
          <Segmented
            value={props.permissionMode}
            options={
              availablePermissions.length > 0
                ? availablePermissions.map((option) => ({
                    value: option.value,
                    label: t(option.labelKey as MessageKey),
                  }))
                : PERMISSION_MODES.map((option) => ({
                    value: option.value,
                    label: t(option.labelKey as MessageKey),
                    disabled: true,
                  }))
            }
            onValueChange={props.onPermissionChange}
            aria-label={t('agent.control.permission')}
          />
          {props.permissionMode === 'auto' ? (
            <ShieldCheck className="size-4 text-success" />
          ) : (
            <ShieldAlert className="size-4 text-warning" />
          )}
        </div>
      ) : null}

      {enabled('skills') ? (
        <div className="flex flex-wrap items-center gap-2">
          <span className="w-20 shrink-0 text-caption text-muted">{t('agent.control.skills')}</span>
          {props.skills.length === 0 ? (
            <Tag tone="warning">{t('agent.skills.empty')}</Tag>
          ) : (
            props.skills.map((skill) => {
              const checked = props.skillIds.includes(skill.id)
              return (
                <label
                  key={skill.id}
                  className="inline-flex items-center gap-2 rounded-md bg-sunken px-2 py-1"
                >
                  <Switch
                    size="sm"
                    checked={checked}
                    disabled={skill.locked}
                    onCheckedChange={() => props.onToggleSkill(skill.id)}
                    aria-label={skill.label}
                  />
                  <span className="text-caption text-fg">{skill.label}</span>
                  {skill.locked ? <Tag tone="default">{t('agent.control.skillsLocked')}</Tag> : null}
                </label>
              )
            })
          )}
        </div>
      ) : null}
    </div>
  )
}
