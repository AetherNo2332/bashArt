import { useT } from '@/i18n/react'
import { Tag } from '@/shared/ui/tag'

export interface IdeStatusBarProps {
  dirtyCount: number
  readonly: boolean
  language: string
}

/** 底部状态栏：未保存计数 / 干净态、只读标记、编码 / 缩进 / 当前文件语言。 */
export function IdeStatusBar(props: IdeStatusBarProps) {
  const t = useT()
  const { dirtyCount, readonly, language } = props

  return (
    <footer className="flex h-6 items-center gap-3 border-t border-line bg-sunken px-3 text-label text-muted">
      {readonly ? (
        <Tag tone="warning">{t('skills.ide.status.readonly')}</Tag>
      ) : dirtyCount > 0 ? (
        <span className="text-warning">{t('skills.ide.status.unsaved', { count: dirtyCount })}</span>
      ) : (
        <span>{t('skills.ide.status.clean')}</span>
      )}
      <div className="ml-auto flex items-center gap-3">
        <span>{t('skills.ide.status.encoding')}</span>
        <span>{t('skills.ide.status.indent')}</span>
        <span>{language || t('skills.ide.status.language')}</span>
      </div>
    </footer>
  )
}
