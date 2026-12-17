import { useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Switch } from '@/shared/ui/switch'
import { FieldRow } from '../controls/field-row'
import { Notice } from '../controls/notice'
import { SettingsCard } from '../controls/settings-card'
import type { PaneProps } from './shared'

/**
 * 个人资料：头像 / 改邮箱 / 改密码 / 通知 / 第三方重绑定。
 * 写链路（identity 凭据 / 验证码）合同未对齐前，表单控件与提交一律 disabled，
 * 只渲染外壳、当前快照投影与缺口说明。
 */
export function ProfilePane({ data }: PaneProps) {
  const t = useT()
  const profile = data.profile
  const prefs = data.preferences

  const [email, setEmail] = useState('')
  const [emailCode, setEmailCode] = useState('')
  const [currentPassword, setCurrentPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')

  const initial = (profile?.displayName ?? profile?.email ?? '?').trim().charAt(0).toUpperCase()

  return (
    <div className="flex flex-col gap-4">
      <SettingsCard title={t('account.profile.title')} description={t('account.profile.description')}>
        <div className="flex items-center gap-4">
          <div
            aria-hidden
            className="flex size-12 shrink-0 items-center justify-center rounded-full bg-control-surface text-heading font-medium text-muted"
          >
            {initial}
          </div>
          <div className="flex flex-col gap-1.5">
            <Button variant="outline" size="sm" disabled>
              {t('account.profile.avatarUpload')}
            </Button>
            <p className="text-caption text-muted">{t('account.profile.avatarHint')}</p>
          </div>
        </div>

        <div className="flex flex-col gap-1.5">
          <span className="text-ui text-fg">{t('account.profile.email')}</span>
          <span className="text-ui text-muted">{profile?.email ?? '—'}</span>
        </div>
      </SettingsCard>

      <SettingsCard title={t('account.profile.changeEmail')}>
        <FieldRow label={t('account.profile.newEmail')} htmlFor="account-email">
          <Input
            id="account-email"
            value={email}
            disabled
            placeholder={profile?.email ?? ''}
            onChange={(event) => setEmail(event.target.value)}
          />
        </FieldRow>
        <div className="grid gap-4 sm:grid-cols-2">
          <FieldRow label={t('account.profile.emailCode')} htmlFor="account-email-code">
            <Input
              id="account-email-code"
              value={emailCode}
              disabled
              onChange={(event) => setEmailCode(event.target.value)}
            />
          </FieldRow>
          <FieldRow label={t('account.profile.currentPassword')} htmlFor="account-email-password">
            <Input
              id="account-email-password"
              type="password"
              value={currentPassword}
              disabled
              onChange={(event) => setCurrentPassword(event.target.value)}
            />
          </FieldRow>
        </div>
        <div className="flex justify-end">
          <Button variant="default" size="sm" disabled>
            {t('account.profile.changeEmail')}
          </Button>
        </div>
      </SettingsCard>

      <SettingsCard title={t('account.profile.changePassword')}>
        <div className="grid gap-4 sm:grid-cols-3">
          <FieldRow label={t('account.profile.currentPassword')} htmlFor="account-current-password">
            <Input
              id="account-current-password"
              type="password"
              value={currentPassword}
              disabled
              onChange={(event) => setCurrentPassword(event.target.value)}
            />
          </FieldRow>
          <FieldRow label={t('account.profile.newPassword')} htmlFor="account-new-password">
            <Input
              id="account-new-password"
              type="password"
              value={newPassword}
              disabled
              onChange={(event) => setNewPassword(event.target.value)}
            />
          </FieldRow>
          <FieldRow label={t('account.profile.confirmPassword')} htmlFor="account-confirm-password">
            <Input
              id="account-confirm-password"
              type="password"
              value={confirmPassword}
              disabled
              onChange={(event) => setConfirmPassword(event.target.value)}
            />
          </FieldRow>
        </div>
        <div className="flex justify-end">
          <Button variant="default" size="sm" disabled>
            {t('account.profile.changePassword')}
          </Button>
        </div>
      </SettingsCard>

      <SettingsCard title={t('account.profile.notifications')}>
        <div className="flex items-center justify-between gap-4">
          <div className="flex flex-col gap-1">
            <span className="text-ui text-fg">{t('account.profile.notifyDone')}</span>
            <span className="text-caption text-muted">{t('account.profile.notifyDoneHint')}</span>
          </div>
          <Switch checked={prefs?.notifyOnGenerationDone ?? false} disabled />
        </div>
        <div className="flex items-center justify-between gap-4">
          <div className="flex flex-col gap-1">
            <span className="text-ui text-fg">{t('account.profile.notifySound')}</span>
            <span className="text-caption text-muted">{t('account.profile.notifySoundHint')}</span>
          </div>
          <Switch checked={prefs?.playNotificationSound ?? false} disabled />
        </div>
      </SettingsCard>

      <SettingsCard title={t('account.profile.oauth')}>
        <div className="flex items-center justify-between gap-4">
          <div className="flex flex-col gap-1">
            <span className="text-ui text-fg">{t('account.profile.oauthProvider')}</span>
            <span className="text-caption text-muted">
              {profile?.oauthProvider ?? t('account.profile.oauthNone')}
            </span>
          </div>
          <Button variant="outline" size="sm" disabled>
            {t('account.profile.rebind')}
          </Button>
        </div>
        <Notice tone="warning">{t('account.profile.unavailable')}</Notice>
      </SettingsCard>
    </div>
  )
}
