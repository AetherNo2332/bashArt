import * as Dialog from '@radix-ui/react-dialog'
import { useEffect, useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import type { AdminRow } from '../../model/types'
import { lockedRoleOptions, lockedStatusOptions } from '../../model/user-form-guards'

/** 表单统一草稿（新建 / 编辑共用；编辑表单不修改用户名 / 邮箱 / 手机号 / 密码）。 */
export interface UserFormDraft {
  username: string
  email: string
  phone: string
  password: string
  displayName: string
  role: string
  status: string
  userGroup: string
  isPromoter: boolean
}

/** 角色词汇表：普通用户 / 普通成员 / 管理员，视图只消费这一份策略表。 */
const ROLE_OPTIONS: ReadonlyArray<{ value: string; labelKey: MessageKey }> = [
  { value: 'user', labelKey: 'admin.filter.role.user' },
  { value: 'member', labelKey: 'admin.filter.role.member' },
  { value: 'admin', labelKey: 'admin.filter.role.admin' },
]

const STATUS_OPTIONS = [
  { value: 'active', label: 'active' },
  { value: 'disabled', label: 'disabled' },
]

function initialDraft(mode: 'create' | 'edit', row?: AdminRow): UserFormDraft {
  if (mode === 'edit' && row) {
    return {
      username: '',
      email: '',
      phone: '',
      password: '',
      displayName: String(row.name ?? ''),
      role: String(row.role ?? 'member'),
      status: String(row.status ?? 'active'),
      userGroup: String(row.group ?? ''),
      // 真实初值：行投影带出的 is_promoter；缺失才按非推广员处理，避免编辑把推广员清空。
      isPromoter: row.isPromoter === true,
    }
  }
  return {
    username: '',
    email: '',
    phone: '',
    password: '',
    displayName: '',
    role: 'member',
    status: 'active',
    userGroup: '',
    isPromoter: false,
  }
}

/**
 * 用户新建 / 编辑表单弹窗。字段只写目录允许的范围；新建凭据由后台创建，
 * 编辑不改密码 / 邮箱（改密改邮箱走账号自助链路）。校验只在视图侧拦空必填项。
 */
export function UsersFormDialog(props: {
  open: boolean
  mode: 'create' | 'edit'
  row?: AdminRow
  /** 当前会话管理员正在编辑自己（U2）：锁停用 / 降级选项。 */
  selfTarget?: boolean
  /** 编辑目标当前角色（自我降级判定用）。 */
  currentRole?: string
  /** 分组选项（来自 listUserGroups，含 default）。 */
  groupOptions?: AdminRow[]
  submitting: boolean
  onClose: () => void
  onSubmit: (draft: UserFormDraft) => void
}) {
  const t = useT()
  const { open, mode, row, selfTarget = false, currentRole = '', groupOptions = [], submitting, onClose, onSubmit } = props
  const [draft, setDraft] = useState<UserFormDraft>(() => initialDraft(mode, row))

  // 每次打开弹窗时按目标（新建 / 编辑）重置草稿，避免上一次输入残留。
  useEffect(() => {
    if (open) setDraft(initialDraft(mode, row))
  }, [open, mode, row])

  const patch = (next: Partial<UserFormDraft>) => setDraft((prev) => ({ ...prev, ...next }))

  const lockedStatuses = lockedStatusOptions(selfTarget)
  const lockedRoles = lockedRoleOptions(selfTarget, currentRole)

  const emailRequired = draft.email.trim() === ''
  const usernameRequired = draft.username.trim() === ''
  const passwordRequired = draft.password === ''
  const invalid =
    mode === 'create' && (emailRequired || usernameRequired || passwordRequired)

  return (
    <Dialog.Root open={open} onOpenChange={(next) => (next ? undefined : onClose())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content className="fixed left-1/2 top-1/2 z-modal w-[min(var(--modal-width-compact),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 rounded-2xl border border-line bg-elevated shadow-xl">
          <Dialog.Title className="px-4 pt-3 text-heading font-semibold text-fg">
            {mode === 'create' ? t('admin.users.createTitle') : t('admin.users.editTitle')}
          </Dialog.Title>

          <div className="flex max-h-[70vh] flex-col gap-3 overflow-y-auto px-4 py-3">
            <label className="flex flex-col gap-1.5">
              <span className="text-ui text-fg">{t('admin.users.field.username')}</span>
              <Input
                disabled={mode === 'edit'}
                value={draft.username}
                onChange={(event) => patch({ username: event.target.value })}
              />
            </label>

            <label className="flex flex-col gap-1.5">
              <span className="text-ui text-fg">{t('admin.users.field.email')}</span>
              <Input
                disabled={mode === 'edit'}
                value={draft.email}
                onChange={(event) => patch({ email: event.target.value })}
              />
            </label>

            <label className="flex flex-col gap-1.5">
              <span className="text-ui text-fg">{t('admin.users.field.phone')}</span>
              <Input
                disabled={mode === 'edit'}
                value={draft.phone}
                onChange={(event) => patch({ phone: event.target.value })}
              />
            </label>

            {mode === 'create' ? (
              <label className="flex flex-col gap-1.5">
                <span className="text-ui text-fg">{t('admin.users.field.password')}</span>
                <Input
                  type="password"
                  value={draft.password}
                  onChange={(event) => patch({ password: event.target.value })}
                />
              </label>
            ) : null}

            <label className="flex flex-col gap-1.5">
              <span className="text-ui text-fg">{t('admin.users.field.displayName')}</span>
              <Input
                value={draft.displayName}
                onChange={(event) => patch({ displayName: event.target.value })}
              />
            </label>

            <div className="grid gap-3 sm:grid-cols-2">
              <label className="flex flex-col gap-1.5">
                <span className="text-ui text-fg">{t('admin.users.field.role')}</span>
                <Select
                  options={ROLE_OPTIONS.map((option) => ({
                    value: option.value,
                    label: t(option.labelKey),
                    disabled: lockedRoles.has(option.value),
                  }))}
                  value={draft.role}
                  onValueChange={(value) => patch({ role: value })}
                />
              </label>

              <label className="flex flex-col gap-1.5">
                <span className="text-ui text-fg">{t('admin.users.field.status')}</span>
                <Select
                  options={STATUS_OPTIONS.map((option) => ({
                    value: option.value,
                    label: option.label,
                    disabled: lockedStatuses.has(option.value),
                  }))}
                  value={draft.status}
                  onValueChange={(value) => patch({ status: value })}
                />
              </label>

              <label className="flex flex-col gap-1.5">
                <span className="text-ui text-fg">{t('admin.users.field.group')}</span>
                <Select
                  options={[
                    ...(draft.userGroup !== '' &&
                    !groupOptions.some((group) => String(group.code ?? '') === draft.userGroup)
                      ? [{ value: draft.userGroup, label: draft.userGroup }]
                      : []),
                    ...groupOptions.map((group) => ({
                      value: String(group.code ?? ''),
                      label: String(group.name ?? group.code ?? ''),
                    })),
                  ]}
                  value={draft.userGroup}
                  onValueChange={(value) => patch({ userGroup: value })}
                />
              </label>
            </div>

            {selfTarget ? (
              <p className="text-caption text-muted">{t('admin.users.field.selfEditHint' as MessageKey)}</p>
            ) : null}

            <div className="flex items-center justify-between gap-4">
              <div className="flex flex-col gap-1">
                <span className="text-ui text-fg">{t('admin.users.field.promoter')}</span>
                <span className="text-caption text-muted">{t('admin.users.field.promoterHint')}</span>
              </div>
              <Switch
                checked={draft.isPromoter}
                onCheckedChange={(checked) => patch({ isPromoter: checked })}
              />
            </div>
          </div>

          <div className="flex justify-end gap-2 px-4 pb-3 pt-2">
            <Button variant="ghost" size="sm" onClick={onClose}>
              {t('admin.common.cancel')}
            </Button>
            <Button
              variant="default"
              size="sm"
              disabled={invalid || submitting}
              onClick={() => onSubmit(draft)}
            >
              {submitting ? t('admin.common.saving') : t('admin.common.save')}
            </Button>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
