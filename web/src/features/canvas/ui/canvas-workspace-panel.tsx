import { useState } from 'react'
import { AnimatePresence, m } from 'motion/react'
import {
  Boxes,
  History,
  Images,
  ListTodo,
  PanelLeftClose,
  PanelLeftOpen,
  Plus,
  type LucideIcon,
} from 'lucide-react'
import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { Tooltip } from '@/shared/ui/tooltip'
import { cn } from '@/shared/ui/cn'
import { labelKeyFor } from '../model/registry'
import { selectNodeOutline, type NodeOutline } from '../model/selectors'
import { useCanvasStore } from '../model/store'
import type { KnownNodeType } from '../model/types'

type TabId = 'nodes' | 'assets' | 'tasks' | 'history'

// 老项目左轨四项都可点；新架构只实现了 nodes 列表，assets / history 保留入口与禁用外观，不接线。
const TABS: ReadonlyArray<{ id: TabId; icon: LucideIcon; labelKey: MessageKey; disabled?: boolean }> = [
  { id: 'nodes', icon: Boxes, labelKey: 'canvas.panel.tab.nodes' },
  { id: 'assets', icon: Images, labelKey: 'canvas.panel.tab.assets', disabled: true },
  { id: 'tasks', icon: ListTodo, labelKey: 'canvas.panel.tab.tasks' },
  { id: 'history', icon: History, labelKey: 'canvas.panel.tab.history', disabled: true },
]

const GAP_KEY: Record<Exclude<TabId, 'nodes'>, MessageKey> = {
  assets: 'canvas.panel.gap.assets',
  tasks: 'canvas.panel.gap.tasks',
  history: 'canvas.panel.gap.history',
}

/**
 * 左工作区轨 + 展开面板。折叠/展开与当前 tab 都是本组件的本地 UI 投影：
 * 不入库、不进 store；节点列表只读 selectNodeList，点击回写 selection。
 * `onCreate` 是节点创建的第二个入口（第一个在 dock 的添加菜单），只转发类型，位置由页面决定。
 */
export function CanvasWorkspacePanel(props: { onCreate?: (type: KnownNodeType) => void }) {
  const t = useT()
  const [collapsed, setCollapsed] = useState(true)
  const [tab, setTab] = useState<TabId>('nodes')
  const nodes = useCanvasStore((state) => selectNodeOutline(state))
  const selection = useCanvasStore((state) => state.selection)
  const setSelection = useCanvasStore((state) => state.setSelection)

  const activeTab = TABS.find((entry) => entry.id === tab) ?? TABS[0]!

  const onSelectTab = (next: TabId) => {
    setTab(next)
    setCollapsed(false)
  }

  return (
    <m.aside
      initial={false}
      animate={{ opacity: 1 }}
      className={cn(
        'surface-float absolute left-inset-x top-topbar-offset bottom-inset-y z-panel',
        'flex flex-col overflow-hidden rounded-2xl',
        'transition-[width] duration-[var(--motion-dur-fast)] ease-out-soft',
        collapsed ? 'w-rail' : 'w-workspace-panel',
      )}
      aria-label={t('canvas.panel.rail')}
    >
      {collapsed ? (
        <div className="flex w-rail flex-1 flex-col items-center gap-1 py-2">
          {TABS.map((entry) => (
            <Tooltip key={entry.id} label={t(entry.labelKey)} side="right">
              <button
                type="button"
                aria-label={t(entry.labelKey)}
                aria-pressed={tab === entry.id}
                disabled={entry.disabled}
                onClick={() => onSelectTab(entry.id)}
                className={cn(
                  'flex h-8 w-8 items-center justify-center rounded-md disabled:cursor-not-allowed disabled:bg-control-surface-disabled disabled:text-muted',
                  entry.disabled
                    ? 'text-muted'
                    : tab === entry.id
                      ? 'bg-canvas-toolbar-active-bg text-canvas-toolbar-active-fg'
                      : 'text-muted hover:bg-canvas-toolbar-item-hover hover:text-fg',
                )}
              >
                <entry.icon size={16} aria-hidden />
              </button>
            </Tooltip>
          ))}
          <div className="mt-auto">
            <Tooltip label={t('canvas.panel.expand')} side="right">
              <button
                type="button"
                aria-label={t('canvas.panel.expand')}
                onClick={() => setCollapsed(false)}
                className="flex h-8 w-8 items-center justify-center rounded-md text-muted hover:bg-canvas-toolbar-item-hover hover:text-fg"
              >
                <PanelLeftOpen size={16} aria-hidden />
              </button>
            </Tooltip>
          </div>
        </div>
      ) : (
        <>
          <header className="flex h-8 shrink-0 items-center gap-2 px-2">
            <span className="min-w-0 flex-1 truncate px-1 text-ui font-medium text-fg">
              {t(activeTab.labelKey)}
            </span>
            {tab === 'nodes' && props.onCreate ? (
              <Tooltip label={t('canvas.create.menu')} side="right">
                <button
                  type="button"
                  aria-label={t('canvas.create.menu')}
                  onClick={() => props.onCreate?.('text')}
                  className="flex h-7 w-7 items-center justify-center rounded-md text-muted hover:bg-canvas-toolbar-item-hover hover:text-fg"
                >
                  <Plus size={16} aria-hidden />
                </button>
              </Tooltip>
            ) : null}
            <Tooltip label={t('canvas.panel.collapse')} side="right">
              <button
                type="button"
                aria-label={t('canvas.panel.collapse')}
                onClick={() => setCollapsed(true)}
                className="flex h-7 w-7 items-center justify-center rounded-md text-muted hover:bg-canvas-toolbar-item-hover hover:text-fg"
              >
                <PanelLeftClose size={16} aria-hidden />
              </button>
            </Tooltip>
          </header>
          <div className="min-h-0 flex-1 overflow-y-auto px-2 pb-2">
            <AnimatePresence mode="wait" initial={false}>
              <m.div
                key={tab}
                initial={{ opacity: 0, y: 4 }}
                animate={{ opacity: 1, y: 0 }}
                exit={{ opacity: 0, y: -4 }}
                transition={{ duration: 0.15, ease: 'easeOut' }}
                className="flex min-h-full flex-col"
              >
                {tab === 'nodes' ? (
                  <NodeList
                    nodes={nodes}
                    selection={selection}
                    onSelect={(nodeId) => setSelection([nodeId])}
                  />
                ) : (
                  <div className="flex h-full flex-col items-center justify-center gap-2 p-4 text-center">
                    <p className="text-ui text-muted">{t(GAP_KEY[tab])}</p>
                  </div>
                )}
              </m.div>
            </AnimatePresence>
          </div>
        </>
      )}
    </m.aside>
  )
}

function NodeList(props: {
  nodes: NodeOutline[]
  selection: string[]
  onSelect: (nodeId: string) => void
}) {
  const t = useT()

  if (props.nodes.length === 0) {
    return (
      <div className="flex h-full flex-col items-center justify-center gap-2 p-4 text-center">
        <p className="text-ui text-muted">{t('canvas.panel.nodes.empty')}</p>
        <p className="text-caption text-faint">{t('canvas.panel.nodes.hint')}</p>
      </div>
    )
  }

  return (
    <ul className="flex flex-col gap-1">
      {props.nodes.map((node) => {
        const active = props.selection.includes(node.id)
        return (
          <li key={node.id}>
            <button
              type="button"
              aria-pressed={active}
              onClick={() => props.onSelect(node.id)}
              className={cn(
                'flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left',
                active ? 'bg-control-selected-bg text-control-selected-fg' : 'text-muted hover:bg-line-subtle hover:text-fg',
              )}
            >
              <span className="min-w-0 flex-1 truncate text-ui">
                {t(labelKeyFor(node.type))}
              </span>
              <span className="shrink-0 font-mono text-caption text-faint">{node.id}</span>
            </button>
          </li>
        )
      })}
    </ul>
  )
}
