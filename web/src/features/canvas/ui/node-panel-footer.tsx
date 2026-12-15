import type { JSX } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'

/**
 * 面板底部生成区（老 composer footer：模型选择器 + 参考工具 + 提交按钮）。
 *
 * 版式照 `.canvas-node-composer-footer`：`margin-top: --space-1`、`padding-top: --space-2`、
 * `gap: --space-1`、两端对齐，**没有上边框**（分隔靠间距，不自造 `border-t`）。
 *
 * - // D-B01 生成提交链路未接 task / generation：按钮保持 disabled，并把缺口原因可见地写在旁边；
 *   积分 / 预估文案不实现（计费归 billing 能力包）。
 * - // D-B02 模型 / 比例 / 尺寸候选未接 logicalmodel：只给缺口文案，不画假下拉。
 */
export function NodePanelFooter(props: { generatable: boolean }): JSX.Element | null {
  const t = useT()
  if (!props.generatable) return null

  return (
    <footer className="mt-1 flex shrink-0 flex-col gap-1 pt-2">
      {/* D-B02 候选目录缺口 */}
      <p className="text-caption leading-[var(--lh-body)] text-faint">
        {t('canvas.nodePanel.gap.catalog')}
      </p>
      <div className="flex items-center justify-between gap-1">
        {/* D-B01 提交链路缺口：disabled 按钮 + 可见原因 */}
        <p className="min-w-0 truncate text-caption leading-[var(--lh-body)] text-faint">
          {t('canvas.nodePanel.gap.generation')}
        </p>
        <Button variant="default" size="md" disabled>
          {t('canvas.nodePanel.generate')}
        </Button>
      </div>
    </footer>
  )
}