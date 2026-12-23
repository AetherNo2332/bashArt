import { X } from 'lucide-react'
import { useT } from '@/i18n/react'
import { resolveFieldLabel } from '../model/panel-fields'
import { describeSettingNote } from '../model/setting-notes'
import { useCanvasStore } from '../model/store'

/**
 * 切模型归一提示：把权威变更事件里 `ChangeOp.notes` 标注呈现为可关闭提示。
 *
 * 后端在切换模型时按能力目录归一 A 类设定，并在同一个 revision 的变更里附带
 * `capability_reconcile` / `missing_required` 标注；字段本身已由 document 安装，
 * 本组件只负责让用户看见"哪些字段被自动调整"，不提供裁决动作。
 */
export function SettingNoticeBar() {
  const t = useT()
  const entries = useCanvasStore((state) => state.settingNotices)
  const dismiss = useCanvasStore((state) => state.dismissSettingNotice)

  if (entries.length === 0) return null

  return (
    <section
      aria-live="polite"
      className="pointer-events-none absolute top-[calc(var(--canvas-inset-y)+var(--space-12))] left-1/2 z-panel flex w-[420px] max-w-[calc(100%-2rem)] -translate-x-1/2 flex-col gap-2"
    >
      {entries.map((entry) => {
        const field = resolveFieldLabel(entry.note.field, t)
        const copy = describeSettingNote(entry.note)
        return (
          <article
            key={entry.id}
            role="status"
            className="pointer-events-auto flex items-start gap-2 rounded-lg border border-line bg-canvas-panel p-2.5 text-caption leading-[var(--lh-body)] text-fg shadow-[var(--canvas-panel-shadow)] backdrop-blur-[var(--canvas-dock-blur)]"
          >
            <p className="min-w-0 flex-1">
              {t(copy.messageKey, { field, ...copy.params })}
            </p>
            <button
              type="button"
              className="rounded p-0.5 text-faint transition-colors duration-[var(--motion-dur-fast)] hover:text-fg"
              aria-label={t('canvas.notice.dismiss')}
              onClick={() => dismiss(entry.id)}
            >
              <X size={12} aria-hidden />
            </button>
          </article>
        )
      })}
    </section>
  )
}