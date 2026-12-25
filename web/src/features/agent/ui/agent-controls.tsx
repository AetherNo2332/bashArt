import { Check, ShieldCheck, Sparkles } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Dropdown, DropdownItem } from '@/shared/ui/dropdown'
import { Select } from '@/shared/ui/select'
import { controlEnabled } from '../model/panel-config'
import { reasoningOptionsForModel } from '../model/reasoning-options'
import type {
  AgentPanelConfig,
  AgentPermissionMode,
  ModelOption,
} from '../model/types'

/**
 * 对话控件：模型选择 / 推理强度 / 执行权限（对齐老 `AgentComposerControls` 的槽位，不复刻其滑杆）。
 * 嵌在输入器工具栏左组「+」之后：单行不换行、模型占剩余宽度、推理强度为下拉选项、权限为彩色图标钮 + 菜单。
 * 控件可见性由静态 config 的 controls 决定；目录缺口时选项空 + disabled。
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

  const modelOptions = props.models.map((model) => ({ value: model.id, label: model.label }))
  const selectedModel = props.models.find((model) => model.id === props.modelId)
  const reasoningOptions = reasoningOptionsForModel(selectedModel?.reasoning).map((option) => ({
    value: option.value,
    label: t(option.labelKey),
  }))
  const availablePermissions = PERMISSION_OPTIONS.filter((option) =>
    props.capabilities.permissionModes.includes(option.value),
  )
  const permissionFallback = PERMISSION_OPTIONS[0] as (typeof PERMISSION_OPTIONS)[number]
  const permissionActive =
    availablePermissions.find((option) => option.value === props.permissionMode) ??
    permissionFallback
  const PermissionIcon = permissionActive.icon

  return (
    <div className="flex min-w-0 flex-1 flex-nowrap items-center gap-0.5">
      {enabled('modelPicker') ? (
        <Select
          value={props.modelId}
          options={modelOptions}
          disabled={modelOptions.length === 0}
          placeholder={
            modelOptions.length === 0
              ? t('agent.control.modelUnavailable')
              : t('agent.control.modelPlaceholder')
          }
          onValueChange={props.onModelChange}
          aria-label={t('agent.control.model')}
          className="h-7! w-auto! min-w-0! max-w-56! flex-none! gap-1! rounded-full! border-0! bg-transparent! px-2! text-caption! font-medium! shadow-none! hover:bg-control-surface-hover! [&>svg]:size-3.5!"
        />
      ) : null}

      {enabled('reasoning') ? (
        <Select
          value={props.reasoningLevel}
          options={reasoningOptions}
          onValueChange={props.onReasoningChange}
          aria-label={t('agent.control.reasoning')}
          // 新项目裁决：推理强度固定为下拉选项（对齐老 `.agent-thinking-trigger` 的 28px 胶囊外观，不搬滑杆）。
          className="h-7! w-auto! min-w-0! shrink-0! gap-1! whitespace-nowrap rounded-full! border-0! bg-control-surface! px-2.5! text-label! text-muted! shadow-none! hover:bg-control-surface-hover! hover:text-fg! [&>svg]:size-3!"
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
