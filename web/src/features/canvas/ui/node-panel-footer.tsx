import type { JSX } from 'react'
import {
  ArrowUp,
  Camera,
  ChevronDown,
  FileText,
  SlidersHorizontal,
  Sparkles,
} from 'lucide-react'
import { useT } from '@/i18n/react'
import type { FieldDeclaration } from '../model/field-declarations'
import { descriptorFor } from '../model/registry'
import type { FieldValue, NodeType } from '../model/types'
import { NodePanelSettingsPopover } from './node-panel-settings-popover'

/**
 * 面板底部生成区 = 老 `canvas-node-composer-footer` 的新架构落点。
 *
 * 版式照老 footer：`mt-1 / flex / items-center / gap-1 / pt-2`、两端对齐、**无上边框**；
 * 底栏控件统一 32px 高（`h-8`）、8px 圆角（`--r-md`，styles.css 只有 `--r-md`，
 * 没有 `--button-radius` 投影），配色全走 token。从左到右：
 *
 * 1. 模型胶囊（`Sparkles`）：disabled 占位——模型 / 比例 / 画质等能力候选已由
 *    logicalmodel 目录经 `NodeFieldForm` 在设置浮层中渲染；本占位只提示去设置面板选择；
 * 2. 媒体节点：相机按钮（disabled 占位，挂 catalog 缺口 `title`）；
 *    文本节点（`editableContent`）：老文本 composer 的「文本」占位标签 + 份数 1 占位 +
 *    最右智能引用（`SlidersHorizontal`）占位；全部 disabled，不写未声明的 schema 字段；
 * 3. `NodePanelSettingsPopover`：**媒体节点唯一真正可交互的控件**——声明派生的 setting/params
 *    字段在额外浮层里由 `NodeFieldForm` 编辑（老 `canvas-settings-popover` 形态）；
 * 4. 提交圆钮（`ArrowUp`）：disabled 占位——生成提交归 generation / task 服务，未接；
 *    不显示具体积分数（billing 未接），credits 与缺口说明放进 `title`（D-B01）。
 *
 * 字段来自调用方按声明取好的 `fields`，本文件不判断字段名。
 */
export function NodePanelFooter(props: {
  nodeId: string
  nodeType: NodeType
  fields: readonly FieldDeclaration[]
  panelWidth?: number
  onCommitField(nodeId: string, path: string, value: FieldValue): void
  generatable: boolean
}): JSX.Element | null {
  const t = useT()
  if (!props.generatable) return null
  const composerText = descriptorFor(props.nodeType)?.editableContent === true

  return (
    <footer className="mt-1 flex shrink-0 items-center gap-1 pt-2">
      <button
        type="button"
        data-footer-model
        disabled
        title={t('canvas.nodePanel.gap.catalog')}
        className={
          composerText
            ? 'flex h-8 w-[196px] min-w-0 shrink items-center gap-1 rounded-[var(--r-md)] bg-line-subtle px-2 text-caption text-fg'
            : 'flex h-8 min-w-[148px] max-w-[220px] flex-1 items-center gap-1 rounded-[var(--r-md)] bg-line-subtle px-2 text-caption text-fg'
        }
      >
        <Sparkles size={12} aria-hidden className="shrink-0" />
        <span className="min-w-0 truncate">{t('canvas.nodePanel.model')}</span>
        {composerText ? (
          <ChevronDown size={12} aria-hidden className="ml-auto shrink-0 text-muted" />
        ) : null}
      </button>

      {composerText ? (
        <>
          <div
            role="group"
            data-footer-text-mode
            aria-label={t('canvas.nodePanel.text.mode')}
            className="inline-flex h-8 shrink-0 items-center rounded-[var(--r-md)] bg-line-subtle p-0.5"
          >
            <button
              type="button"
              disabled
              aria-pressed="true"
              title={t('canvas.nodePanel.gap.generation')}
              className="inline-flex h-7 items-center justify-center gap-1 rounded-[6px] bg-node px-2 text-label font-medium text-fg"
            >
              <FileText size={12} aria-hidden />
              {t('canvas.nodePanel.text.modeText')}
            </button>
          </div>
          <button
            type="button"
            data-footer-count
            disabled
            aria-label={t('canvas.nodePanel.text.count')}
            title={t('canvas.nodePanel.gap.generation')}
            className="flex h-8 w-14 shrink-0 items-center justify-center rounded-[var(--r-md)] bg-line-subtle text-caption tabular-nums text-fg"
          >
            1
          </button>
          <button
            type="button"
            data-footer-reference-tools
            disabled
            aria-label={t('canvas.nodePanel.text.referenceTools')}
            title={t('canvas.nodePanel.gap.tools')}
            className="ml-auto flex h-8 w-8 shrink-0 items-center justify-center rounded-[var(--r-md)] bg-line-subtle text-fg"
          >
            <SlidersHorizontal size={14} aria-hidden />
          </button>
        </>
      ) : (
        <>
          <button
            type="button"
            data-footer-camera
            disabled
            aria-label={t('canvas.nodePanel.gap.catalog')}
            title={t('canvas.nodePanel.gap.catalog')}
            className="ml-auto flex h-8 w-8 shrink-0 items-center justify-center rounded-[var(--r-md)] bg-line-subtle text-fg"
          >
            <Camera size={14} aria-hidden />
          </button>

          <NodePanelSettingsPopover
            nodeId={props.nodeId}
            nodeType={props.nodeType}
            fields={props.fields}
            panelWidth={props.panelWidth}
            onCommitField={props.onCommitField}
          />
        </>
      )}

      <button
        type="button"
        data-footer-submit
        disabled
        aria-label={t('canvas.nodePanel.generate')}
        title={`${t('canvas.nodePanel.credits')} · ${t('canvas.nodePanel.gap.generation')}`}
        className="flex h-8 min-w-8 shrink-0 items-center justify-center rounded-[var(--r-md)] bg-line-subtle text-fg"
      >
        <ArrowUp size={14} aria-hidden />
      </button>
    </footer>
  )
}
