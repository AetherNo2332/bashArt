import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Select } from '@/shared/ui/select'
import type { ProtocolMetadataDTO } from '@/capabilities/protocol'

/**
 * 协议选择器：选项完全从传入的协议目录派生，不按 id / name 硬编码分组或文案映射。
 * 纯展示 + 回调；不 fetch、不碰 hooks 之外的状态，数据由集成者经 props 注入。
 *
 * `i18nKey` 只把 key 字符串提升为 MessageKey（新 key 由集成者 i18n:gen 补齐），
 * 不做任何翻译求值；译文一律在 JSX 内经 t() 渲染期取。
 */
const i18nKey = (value: string): MessageKey => value as MessageKey

export function ProtocolSelect(props: {
  protocols: readonly ProtocolMetadataDTO[]
  value: string
  onChange: (value: string) => void
  /** 按协议 categories 过滤；空值表示不过滤。 */
  capability?: string
  disabled?: boolean
}) {
  const t = useT()
  const capability = props.capability
  const filtered = capability
    ? props.protocols.filter((protocol) => protocol.categories.includes(capability))
    : props.protocols
  const options = filtered.map((protocol) => ({
    value: protocol.id,
    label: protocol.name || protocol.id,
  }))
  const empty = options.length === 0

  return (
    <div className="flex flex-col gap-1">
      <Select
        value={props.value}
        options={options}
        placeholder={t('admin.field.protocol.placeholder')}
        disabled={props.disabled || empty}
        onValueChange={props.onChange}
      />
      {empty ? <p className="text-caption text-muted">{t(i18nKey('admin.protocolSelect.empty'))}</p> : null}
    </div>
  )
}
