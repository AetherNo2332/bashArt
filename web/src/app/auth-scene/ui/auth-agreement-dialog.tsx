import { useT } from '@/i18n/react'
import { ConfirmDialog } from '@/shared/ui/dialog'

export interface AuthAgreementDialogProps {
  open: boolean
  title: string
  content: string
  onClose: () => void
}

/**
 * 服务协议标题与内容弹窗：文案来自后台配置快照；未配置时标题/内容为空，
 * 弹窗仍可关闭。协议勾选与校验留在表单层。
 */
export function AuthAgreementDialog({ open, title, content, onClose }: AuthAgreementDialogProps) {
  const t = useT()
  return (
    <ConfirmDialog
      open={open}
      title={title || t('auth.agreement.defaultTitle')}
      description={content || undefined}
      confirmLabel={t('auth.common.close')}
      cancelLabel={t('auth.common.close')}
      onConfirm={onClose}
      onCancel={onClose}
    />
  )
}
