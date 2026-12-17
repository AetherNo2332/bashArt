import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Segmented } from '@/shared/ui/segmented'
import { Tag } from '@/shared/ui/tag'
import { controlEnabled } from '../model/panel-config'
import type {
  AgentCapabilities,
  AgentPanelBindings,
  AgentPanelConfig,
  AgentPermissionMode,
  PanelControls,
  SendMode,
} from '../model/types'

/**
 * 设置视图：默认发送方式、控件与范围、能力说明、域扩展槽。
 * 只读说明不写第二份能力表；扩展槽只展示声明，业务域不往这里塞 JSX。
 */

const CONTROL_LABEL_KEY: Record<keyof PanelControls, string> = {
  sendMode: 'agent.settings.defaultSendMode',
  reasoning: 'agent.control.reasoning',
  modelPicker: 'agent.control.model',
  permissions: 'agent.control.permission',
  skills: 'agent.control.skills',
  approvalAccessory: 'agent.approval.badge',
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
}

export function AgentPanelSettings(props: AgentPanelSettingsProps) {
  const t = useT()
  const enabledControls = (Object.keys(CONTROL_LABEL_KEY) as (keyof PanelControls)[]).filter((key) =>
    props.config ? controlEnabled(props.config, key) : false,
  )

  const extensionSlots = [
    ...(props.config?.extensions ?? []),
    ...props.bindings.extensions.map((slot) => slot.id),
  ]

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-3 py-3">
      <section className="flex flex-col gap-2">
        <h3 className="text-caption font-medium text-fg">{t('agent.settings.defaultSendMode')}</h3>
        <Segmented
          value={props.sendMode}
          options={[
            { value: 'queue', label: t('agent.composer.queue') },
            { value: 'interject', label: t('agent.composer.interject') },
          ]}
          onValueChange={props.onSendModeChange}
          aria-label={t('agent.settings.defaultSendMode')}
        />
        <Segmented
          value={props.reasoningLevel}
          options={[
            { value: 'low', label: t('agent.reasoning.low') },
            { value: 'balanced', label: t('agent.reasoning.balanced') },
            { value: 'high', label: t('agent.reasoning.high') },
          ]}
          onValueChange={props.onReasoningChange}
          aria-label={t('agent.control.reasoning')}
        />
        <Segmented
          value={props.permissionMode}
          options={[
            { value: 'request_approval', label: t('agent.control.permission.requestApproval') },
            { value: 'auto', label: t('agent.control.permission.auto') },
          ]}
          onValueChange={props.onPermissionChange}
          aria-label={t('agent.control.permission')}
        />
      </section>

      <section className="flex flex-col gap-2">
        <h3 className="text-caption font-medium text-fg">{t('agent.settings.controls')}</h3>
        {enabledControls.length === 0 ? (
          <span className="text-caption text-muted">{t('agent.settings.controlsEmpty')}</span>
        ) : (
          <div className="flex flex-wrap gap-1.5">
            {enabledControls.map((key) => (
              <Tag key={key} tone="default">
                {t(CONTROL_LABEL_KEY[key] as MessageKey)}
              </Tag>
            ))}
          </div>
        )}
      </section>

      <section className="flex flex-col gap-2">
        <h3 className="text-caption font-medium text-fg">{t('agent.settings.capabilities')}</h3>
        <div className="flex flex-wrap gap-1.5">
          <Tag tone={props.capabilities.available ? 'success' : 'warning'}>
            {props.capabilities.available ? t('agent.ring.phase.ok') : t('agent.gap.capabilities')}
          </Tag>
          {props.capabilities.permissionModes.map((mode) => (
            <Tag key={mode} tone="default">
              {mode === 'auto' ? t('agent.control.permission.auto') : t('agent.control.permission.requestApproval')}
            </Tag>
          ))}
          {props.capabilities.skills.map((skill) => (
            <Tag key={skill} tone="info">
              {skill}
            </Tag>
          ))}
        </div>
      </section>

      <section className="flex flex-col gap-2">
        <h3 className="text-caption font-medium text-fg">{t('agent.settings.extensions')}</h3>
        {extensionSlots.length === 0 ? (
          <span className="text-caption text-muted">{t('agent.settings.controlsEmpty')}</span>
        ) : (
          <div className="flex flex-wrap gap-1.5">
            {extensionSlots.map((slot) => (
              <Tag key={slot} tone="default">
                {t('agent.settings.extensionSlot' as MessageKey, { slot })}
              </Tag>
            ))}
          </div>
        )}
      </section>
    </div>
  )
}
