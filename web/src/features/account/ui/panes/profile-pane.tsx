import { useEffect, useRef, useState } from 'react'
import { Bot, Camera, Cat, Clapperboard, Rabbit, Rocket, Sparkles, type LucideIcon } from 'lucide-react'
import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { Avatar, AvatarFallback, AvatarImage } from '@/shared/ui/avatar'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Switch } from '@/shared/ui/switch'
import { FieldRow } from '@/shared/ui/field-row'
import { Notice } from '@/shared/ui/notice'
import { useDevice } from '@/shared/device/device-context'
import type { AccountProfile } from '../../model/types'
import { AVATAR_PRESET_OPERATIONS, type AvatarPreset } from '../../model/avatar-preset'
import { SettingsCard } from '../controls/settings-card'
import type { PaneProps } from './shared'

type BusyKind = 'none' | 'emailCode' | 'email' | 'password' | 'avatar' | 'rebind'

interface NoticeState {
  tone: 'info' | 'warning' | 'danger'
  text: string
}

/** 预设 → 图标（`person` 回落名字首字，不挂图标）；预设闭集来自生成物。 */
const PRESET_ICONS: Record<Exclude<AvatarPreset, 'person'>, LucideIcon> = {
  director: Clapperboard,
  camera: Camera,
  cat: Cat,
  rabbit: Rabbit,
  robot: Bot,
  rocket: Rocket,
  sparkles: Sparkles,
}

/** 预设 → 文案 key 映射（预设清单由生成物派生，不在此另写第二份枚举）。 */
const PRESET_LABEL_KEY: Record<AvatarPreset, MessageKey> = {
  person: 'account.profile.preset.person',
  director: 'account.profile.preset.director',
  camera: 'account.profile.preset.camera',
  cat: 'account.profile.preset.cat',
  rabbit: 'account.profile.preset.rabbit',
  robot: 'account.profile.preset.robot',
  rocket: 'account.profile.preset.rocket',
  sparkles: 'account.profile.preset.sparkles',
}

/**
 * 个人资料：头像 / 改邮箱 / 改密码 / 通知 / 第三方重绑定。
 * 写链路经 `AccountPorts` 注入 identity 凭据 / 验证码 / 头像 / 联邦轴；未接通端口
 * 由 fallback 返回不可用结果，面板不造本地假成功提交链路。
 */
export function ProfilePane({ ports, data }: PaneProps) {
  const t = useT()
  const device = useDevice()
  const [profile, setProfile] = useState<AccountProfile | null>(data.profile)
  const prefs = data.preferences

  const fileInputRef = useRef<HTMLInputElement>(null)
  const [email, setEmail] = useState('')
  const [emailCode, setEmailCode] = useState('')
  const [emailPassword, setEmailPassword] = useState('')
  const [currentPassword, setCurrentPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [busy, setBusy] = useState<BusyKind>('none')
  const [notice, setNotice] = useState<NoticeState | null>(null)
  const [avatarUrl, setAvatarUrl] = useState<string | null>(null)
  const avatarUrlRef = useRef<string | null>(null)

  const avatarMode = profile?.avatarMode ?? ''
  const avatarPreset = profile?.avatarPreset ?? ''
  const initial = (profile?.displayName ?? profile?.email ?? '?').trim().charAt(0).toUpperCase()

  // 上传模式才拉取头像字节；未存储 / 拉取失败（含非 upload 模式 404）回落预设或首字。
  useEffect(() => {
    let alive = true
    if (avatarMode !== 'upload') {
      setAvatarUrl(null)
      return
    }
    void ports.getAvatarBlob().then((bytes) => {
      if (!alive) return
      if (bytes && bytes.byteLength > 0) {
        const url = device.download.createObjectUrl(new Blob([bytes], { type: 'image/png' }))
        if (avatarUrlRef.current) device.download.revokeObjectUrl(avatarUrlRef.current)
        avatarUrlRef.current = url
        setAvatarUrl(url)
      } else {
        setAvatarUrl(null)
      }
    })
    return () => {
      alive = false
    }
  }, [avatarMode, avatarPreset, ports, device])

  useEffect(
    () => () => {
      if (avatarUrlRef.current) device.download.revokeObjectUrl(avatarUrlRef.current)
    },
    [device],
  )

  const setBusySafe = (kind: BusyKind) => setBusy(kind)

  async function sendEmailCode() {
    if (!email.trim() || !emailPassword) return
    setBusySafe('emailCode')
    const result = await ports.requestEmailCode(email.trim(), emailPassword)
    setBusySafe('none')
    if (result.ok) {
      setNotice({ tone: 'info', text: t('account.profile.emailCodeSent') })
    } else {
      setNotice({ tone: 'danger', text: result.message || t('account.profile.actionFailed') })
    }
  }

  async function submitEmail() {
    if (!email.trim() || !emailCode.trim() || !emailPassword) return
    setBusySafe('email')
    const result = await ports.changeEmail(email.trim(), emailCode.trim(), emailPassword)
    setBusySafe('none')
    if (result.ok) {
      setNotice({ tone: 'info', text: t('account.profile.actionDone') })
      setEmailCode('')
    } else {
      setNotice({ tone: 'danger', text: result.message || t('account.profile.actionFailed') })
    }
  }

  async function submitPassword() {
    if (!currentPassword || !newPassword) return
    if (newPassword !== confirmPassword) {
      setNotice({ tone: 'danger', text: t('account.profile.passwordMismatch') })
      return
    }
    setBusySafe('password')
    const result = await ports.changePassword(currentPassword, newPassword)
    setBusySafe('none')
    if (result.ok) {
      setNotice({ tone: 'info', text: t('account.profile.actionDone') })
      setCurrentPassword('')
      setNewPassword('')
      setConfirmPassword('')
    } else {
      setNotice({ tone: 'danger', text: result.message || t('account.profile.actionFailed') })
    }
  }

  async function uploadAvatar(file: File | undefined) {
    if (!file) return
    setBusySafe('avatar')
    const buffer = await file.arrayBuffer()
    const updated = await ports.updateAvatar(new Uint8Array(buffer))
    setBusySafe('none')
    if (updated) {
      setProfile(updated)
      setNotice({ tone: 'info', text: t('account.profile.avatarUploaded') })
    } else {
      setNotice({ tone: 'danger', text: t('account.profile.actionFailed') })
    }
  }

  async function choosePreset(preset: AvatarPreset) {
    setBusySafe('avatar')
    const updated = await ports.selectAvatarPreset(preset)
    setBusySafe('none')
    if (updated) {
      setProfile(updated)
      setNotice({ tone: 'info', text: t('account.profile.avatarUpdated') })
    } else {
      setNotice({ tone: 'danger', text: t('account.profile.actionFailed') })
    }
  }

  async function resetAvatar() {
    setBusySafe('avatar')
    const updated = await ports.resetAvatar()
    setBusySafe('none')
    if (updated) {
      setProfile(updated)
      setNotice({ tone: 'info', text: t('account.profile.avatarUpdated') })
    } else {
      setNotice({ tone: 'danger', text: t('account.profile.actionFailed') })
    }
  }

  async function rebind() {
    const provider = profile?.oauthProvider
    if (!provider) return
    setBusySafe('rebind')
    const result = await ports.beginOAuthRebind(provider)
    setBusySafe('none')
    if (result.ok) {
      setNotice({ tone: 'info', text: t('account.profile.oauthRebindStarted') })
    } else {
      setNotice({ tone: 'danger', text: result.message || t('account.profile.actionFailed') })
    }
  }

  const isPreset = avatarMode === 'preset'
  const PresetIcon = isPreset
    ? PRESET_ICONS[avatarPreset as Exclude<AvatarPreset, 'person'>]
    : undefined

  return (
    <div className="flex flex-col gap-4">
      {notice ? <Notice radius="lg" tone={notice.tone}>{notice.text}</Notice> : null}

      <SettingsCard title={t('account.profile.title')} description={t('account.profile.description')}>
        <div className="flex items-start gap-4">
          <Avatar size="lg" className="border-0 bg-control-surface">
            {avatarUrl ? (
              <AvatarImage src={avatarUrl} alt="" />
            ) : PresetIcon ? (
              <PresetIcon className="size-5 text-muted" aria-hidden />
            ) : (
              <AvatarFallback>{initial}</AvatarFallback>
            )}
          </Avatar>
          <div className="flex flex-col gap-2">
            <input
              ref={fileInputRef}
              type="file"
              accept="image/png"
              className="hidden"
              onChange={(event) => void uploadAvatar(event.target.files?.[0])}
            />
            <div className="flex flex-wrap items-center gap-2">
              <Button
                variant="outline"
                size="sm"
                disabled={busy === 'avatar'}
                onClick={() => fileInputRef.current?.click()}
              >
                {t('account.profile.avatarUpload')}
              </Button>
              <Button variant="ghost" size="sm" disabled={busy === 'avatar'} onClick={() => void resetAvatar()}>
                {t('account.profile.avatarReset')}
              </Button>
            </div>
            <p className="text-caption text-muted">{t('account.profile.avatarHint')}</p>
          </div>
        </div>

        <div className="mt-4 grid grid-cols-4 gap-2 sm:grid-cols-8">
          {AVATAR_PRESET_OPERATIONS.map((preset) => {
            const Icon = PRESET_ICONS[preset as Exclude<AvatarPreset, 'person'>]
            const selected = isPreset && avatarPreset === preset
            return (
              <button
                key={preset}
                type="button"
                aria-pressed={selected}
                disabled={busy === 'avatar'}
                onClick={() => void choosePreset(preset)}
                className={
                  'flex flex-col items-center gap-1 rounded-md border px-2 py-2 text-caption transition-colors ' +
                  (selected
                    ? 'border-accent bg-control-surface-active text-fg'
                    : 'border-line-subtle bg-control-surface text-muted hover:bg-control-surface-hover')
                }
              >
                {Icon ? <Icon className="size-5" aria-hidden /> : <span className="text-heading font-semibold">{initial}</span>}
                <span>{t(PRESET_LABEL_KEY[preset])}</span>
              </button>
            )
          })}
        </div>

        <div className="mt-4 flex flex-col gap-1.5">
          <span className="text-ui text-fg">{t('account.profile.email')}</span>
          <span className="text-ui text-muted">{profile?.email ?? '—'}</span>
        </div>
      </SettingsCard>

      <SettingsCard title={t('account.profile.changeEmail')}>
        <FieldRow label={t('account.profile.newEmail')} htmlFor="account-email">
          <Input
            id="account-email"
            value={email}
            placeholder={profile?.email ?? ''}
            onChange={(event) => setEmail(event.target.value)}
          />
        </FieldRow>
        <div className="grid gap-4 sm:grid-cols-2">
          <FieldRow label={t('account.profile.emailCode')} htmlFor="account-email-code">
            <Input
              id="account-email-code"
              value={emailCode}
              onChange={(event) => setEmailCode(event.target.value)}
            />
          </FieldRow>
          <FieldRow label={t('account.profile.currentPassword')} htmlFor="account-email-password">
            <Input
              id="account-email-password"
              type="password"
              value={emailPassword}
              onChange={(event) => setEmailPassword(event.target.value)}
            />
          </FieldRow>
        </div>
        <div className="flex justify-end gap-2">
          <Button
            variant="outline"
            size="sm"
            disabled={busy === 'emailCode'}
            onClick={() => void sendEmailCode()}
          >
            {t('account.profile.emailCodeSend')}
          </Button>
          <Button
            variant="default"
            size="sm"
            disabled={busy === 'email'}
            onClick={() => void submitEmail()}
          >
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
              onChange={(event) => setCurrentPassword(event.target.value)}
            />
          </FieldRow>
          <FieldRow label={t('account.profile.newPassword')} htmlFor="account-new-password">
            <Input
              id="account-new-password"
              type="password"
              value={newPassword}
              onChange={(event) => setNewPassword(event.target.value)}
            />
          </FieldRow>
          <FieldRow label={t('account.profile.confirmPassword')} htmlFor="account-confirm-password">
            <Input
              id="account-confirm-password"
              type="password"
              value={confirmPassword}
              onChange={(event) => setConfirmPassword(event.target.value)}
            />
          </FieldRow>
        </div>
        <div className="flex justify-end">
          <Button
            variant="default"
            size="sm"
            disabled={busy === 'password'}
            onClick={() => void submitPassword()}
          >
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
          <Button
            variant="outline"
            size="sm"
            disabled={!profile?.oauthProvider || busy === 'rebind'}
            onClick={() => void rebind()}
          >
            {t('account.profile.rebind')}
          </Button>
        </div>
        <Notice radius="lg" tone="warning">{t('account.profile.oauthRebindNote')}</Notice>
      </SettingsCard>
    </div>
  )
}
