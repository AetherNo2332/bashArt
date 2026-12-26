import { Check, ShieldCheck, Sparkles } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Dropdown, DropdownItem } from '@/shared/ui/dropdown'
import { ModelReasoningPicker } from '@/shared/ui/model-reasoning-picker'
import { controlEnabled } from '../model/panel-config'
import type {
  AgentPanelConfig,
  AgentPermissionMode,
  ModelOption,
} from '../model/types'

/**
 * 对话控件：模型选择 + 推理强度（Codex 风格一体化分段滑块气泡）/ 执行权限。
 * 嵌在输入器工具栏左组「+」之后；控件可见性由静态 config 的 controls 决定。
 */

const PERMISSION_OPTIONS: readonly {
  value: AgentPermissionMode
  labelKey: string
  descriptionKey: string
  icon: typeof ShieldCheck
  tone: 'warning' | 'success'
}[] = [
  {
    value: 'request_approval',
    labelKey: 'agent.control.permission.requestApproval',
    descriptionKey: 'agent.permission.description.requestApproval',
    icon: ShieldCheck,
    tone: 'warning',
  },
  {
    value: 'auto',
    labelKey: 'agent.control.permission.auto',
    descriptionKey: 'agent.permission.description.auto',
    icon: Sparkles,
    tone: 'success',
  },
]

const PERMISSION_TONE_CLASS: Record<AgentPermissionMode, string> = {
  request_approval: 'text-warning',
  auto: 'text-success',
}

export interface AgentControlsProps {
  config: AgentPanelConfig | null
  capabilities: { permissionModes: readonly AgentPermissionMode[] }
  models: readonly ModelOption[]
  modelId: string | undefined
  reasoningLevel: string
  permissionMode: AgentPermissionMode
  onModelChange: (id: string) => void
  onReasoningChange: (level: string) => void
  onPermissionChange: (mode: AgentPermissionMode) => void
}

export function AgentControls(props: AgentControlsProps) {
  const t = useT()
  const enabled = (key: 'modelPicker' | 'reasoning' | 'permissions') =>
    props.config ? controlEnabled(props.config, key) : false

  const availablePermissions = PERMISSION_OPTIONS.filter((option) =>
    props.capabilities.permissionModes.includes(option.value),
  )
  const permissionFallback = PERMISSION_OPTIONS[0] as (typeof PERMISSION_OPTIONS)[number]
  const permissionActive =
    availablePermissions.find((option) => option.value === props.permissionMode) ??
    permissionFallback
  const PermissionIcon = permissionActive.icon
  const showModel = enabled('modelPicker')
  const showReasoning = enabled('reasoning')

  return (
    <div className="flex min-w-0 flex-1 flex-nowrap items-center gap-0.5">
      {showModel || showReasoning ? (
        <ModelReasoningPicker
          models={props.models}
          modelId={props.modelId}
          reasoningLevel={props.reasoningLevel}
          onModelChange={props.onModelChange}
          onReasoningChange={props.onReasoningChange}
          showModelPicker={showModel}
          showReasoning={showReasoning}
          modelPlaceholder={t('agent.control.modelPlaceholder')}
          modelUnavailableLabel={t('agent.control.modelUnavailable')}
          modelAriaLabel={t('agent.control.model')}
          reasoningAriaLabel={t('agent.control.reasoning')}
        />
      ) : null}

      {enabled('permissions') && availablePermissions.length > 0 ? (
        <Dropdown
          align="end"
          trigger={
            <button
              type="button"
              aria-label={`${t('agent.control.permission')}：${t(permissionActive.labelKey as MessageKey)}`}
              title={`${t('agent.control.permission')}：${t(permissionActive.labelKey as MessageKey)}`}
              className="grid size-8 shrink-0 place-items-center rounded-md border-0 bg-transparent p-0 text-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-current/25"
            >
              <PermissionIcon className={`size-3.5 ${PERMISSION_TONE_CLASS[permissionActive.value]}`} />
            </button>
          }
        >
          {PERMISSION_OPTIONS.map((option) => {
            const disabled = !props.capabilities.permissionModes.includes(option.value)
            const active = option.value === props.permissionMode
            const OptionIcon = option.icon
            return (
              <DropdownItem
                key={option.value}
                selected={active}
                disabled={disabled}
                onSelect={() => props.onPermissionChange(option.value)}
              >
                <OptionIcon
                  className={option.tone === 'warning' ? 'size-3.5 text-warning' : 'size-3.5 text-success'}
                />
                <span className="flex min-w-0 flex-col">
                  <span>{t(option.labelKey as MessageKey)}</span>
                  <span className="text-label text-faint">
                    {t(option.descriptionKey as MessageKey)}
                  </span>
                </span>
                {active ? <Check className="size-3.5" /> : null}
              </DropdownItem>
            )
          })}
        </Dropdown>
      ) : null}
    </div>
  )
}
