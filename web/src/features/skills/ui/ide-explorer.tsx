import { useEffect, useRef, useState } from 'react'
import { ChevronRight, FileText, Folder, Pencil, Plus, Trash2 } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { cn } from '@/shared/ui/cn'
import { buildFileTree, filterFileTree, type FileTreeNode } from '../model/file-tree'
import type { SkillPackageFile } from '../model/types'

export interface IdeExplorerProps {
  files: SkillPackageFile[]
  activePath: string | null
  width: number
  quickOpenSignal: number
  disabled: boolean
  onOpen: (path: string) => void
  onNewFile: () => void
  onRename: () => void
  onDelete: () => void
}

function Branch(props: {
  node: FileTreeNode
  activePath: string | null
  onOpen: (path: string) => void
}) {
  const { node, activePath, onOpen } = props
  const selected = node.path === activePath
  const [expanded, setExpanded] = useState(true)

  return (
    <div>
      <div
        className={cn(
          'flex h-7 items-center gap-1.5 rounded-md px-2 text-label text-muted',
          'transition-colors duration-[var(--motion-dur-fast)] hover:text-fg',
          selected && 'bg-control-selected-bg text-control-selected-fg',
        )}
      >
        {node.children.length > 0 ? (
          <button
            type="button"
            aria-label="toggle"
            className="inline-flex items-center text-faint"
            onClick={() => setExpanded((value) => !value)}
          >
            <ChevronRight className={cn('size-3 transition-transform', expanded && 'rotate-90')} />
          </button>
        ) : (
          <span className="inline-flex w-4 items-center">
            <FileText className="size-3.5" />
          </span>
        )}
        <button
          type="button"
          className="min-w-0 flex-1 truncate text-left"
          onClick={() => (node.isDir ? setExpanded((value) => !value) : onOpen(node.path))}
        >
          {node.name}
        </button>
      </div>
      {node.children.length > 0 && expanded ? (
        <div className="pl-3">
          {node.children.map((child) => (
            <Branch key={child.path} node={child} activePath={activePath} onOpen={onOpen} />
          ))}
        </div>
      ) : null}
    </div>
  )
}

/** 资源管理器：文件树 + 快速打开过滤 + 新建/重命名/删除草稿入口。 */
export function IdeExplorer(props: IdeExplorerProps) {
  const t = useT()
  const { files, activePath, width, quickOpenSignal, disabled, onOpen } = props
  const [query, setQuery] = useState('')
  const searchRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (quickOpenSignal > 0) searchRef.current?.focus()
  }, [quickOpenSignal])

  const tree = filterFileTree(buildFileTree(files.map((file) => file.path)), query)

  return (
    <aside className="flex h-full shrink-0 flex-col gap-2 border-r border-line bg-sunken p-2" style={{ width }}>
      <div className="flex items-center justify-between px-1">
        <span className="text-label uppercase tracking-[var(--ls-caps)] text-muted">
          {t('skills.ide.explorer.title')}
        </span>
        <div className="flex items-center gap-1">
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label={t('skills.ide.file.new')}
            disabled={disabled}
            onClick={props.onNewFile}
          >
            <Plus />
          </Button>
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label={t('skills.ide.file.rename')}
            disabled={disabled || !activePath}
            onClick={props.onRename}
          >
            <Pencil />
          </Button>
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label={t('skills.ide.file.delete')}
            disabled={disabled || !activePath || files.length <= 1}
            onClick={props.onDelete}
          >
            <Trash2 />
          </Button>
        </div>
      </div>
      <Input
        ref={searchRef}
        placeholder={t('skills.ide.shortcut.quickOpen')}
        value={query}
        onChange={(event) => setQuery(event.target.value)}
      />
      <div className="min-h-0 flex-1 overflow-y-auto">
        {tree.length === 0 ? (
          <p className="px-2 py-3 text-caption text-muted">{t('skills.ide.empty.files')}</p>
        ) : (
          tree.map((node) => <Branch key={node.path} node={node} activePath={activePath} onOpen={onOpen} />)
        )}
      </div>
      <div className="flex items-center gap-1 px-1 text-muted">
        <Folder className="size-3.5" />
        <span className="text-caption">{files.length}</span>
      </div>
    </aside>
  )
}
