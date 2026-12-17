import { Image as ImageIcon, Mic } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Tag } from '@/shared/ui/tag'
import { castKinds, groupCast } from '../../model/rules'
import type { CastItem, CastKind } from '../../model/types'

const CAST_KEYS: Record<CastKind, MessageKey> = {
  character: 'drama.studio.settings.character',
  prop: 'drama.studio.settings.prop',
  scene: 'drama.studio.settings.scene',
  look: 'drama.studio.settings.look',
  voice: 'drama.studio.settings.voice',
}

interface SettingsPanelProps {
  cast: CastItem[]
}

/** 设定面板：角色 / 道具 / 场景 / 造型 / 音色分组，参考图与锁定态占位。 */
export function SettingsPanel({ cast }: SettingsPanelProps) {
  const t = useT()
  const groups = groupCast(cast)

  return (
    <div className="grid min-h-0 flex-1 gap-4 overflow-y-auto p-4 sm:grid-cols-2">
      {castKinds().map((kind: CastKind) => {
        const items = groups[kind]
        const isVoice = kind === 'voice'
        return (
          <section
            key={kind}
            className="flex flex-col gap-3 rounded-lg border border-line bg-surface p-4 shadow-xs"
          >
            <header className="flex items-center justify-between">
              <h2 className="text-heading font-medium text-fg">
                {t(CAST_KEYS[kind])}
              </h2>
              <span className="text-caption text-muted">{items.length}</span>
            </header>

            {items.length === 0 ? (
              <p className="text-caption text-muted">{t('drama.studio.settings.empty')}</p>
            ) : (
              <ul className="flex flex-col gap-2">
                {items.map((item) => (
                  <li
                    key={item.id}
                    className="flex items-center justify-between gap-2 rounded-md border border-line-subtle bg-control-surface px-3 py-2"
                  >
                    <span className="flex min-w-0 items-center gap-2">
                      {isVoice ? <Mic className="shrink-0 text-faint" /> : <ImageIcon className="shrink-0 text-faint" />}
                      <span className="truncate text-label font-semibold text-fg">{item.label}</span>
                    </span>
                    {item.locked ? <Tag tone="warning">{t('drama.studio.settings.locked')}</Tag> : null}
                  </li>
                ))}
              </ul>
            )}

          </section>
        )
      })}
    </div>
  )
}
