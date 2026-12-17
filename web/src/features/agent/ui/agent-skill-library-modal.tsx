import { useState } from 'react'
import { Blocks, Search } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { Tag } from '@/shared/ui/tag'
import { useAgentStore } from '../model/store'

/**
 * 技能库弹窗壳：搜索 / 分类 / 安装。技能目录缺口 B-05；未接入时列表空 + 安装 disabled。
 */

export interface AgentSkillLibraryModalProps {
  open: boolean
  onClose: () => void
}

export function AgentSkillLibraryModal({ open, onClose }: AgentSkillLibraryModalProps) {
  const t = useT()
  const skills = useAgentStore((state) => state.skills)
  const [query, setQuery] = useState('')

  const filtered = skills.filter((skill) =>
    skill.label.toLowerCase().includes(query.trim().toLowerCase()),
  )

  return (
    <ConfirmDialog
      open={open}
      title={t('agent.skills.title')}
      confirmLabel={t('agent.skills.install')}
      cancelLabel={t('agent.header.close')}
      onConfirm={onClose}
      onCancel={onClose}
    >
      <div className="flex flex-col gap-3 px-4 pb-2 pt-2">
        <div className="relative">
          <Search className="absolute left-3 top-1/2 size-4 -translate-y-1/2 text-faint" />
          <Input
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder={t('agent.skills.search')}
            aria-label={t('agent.skills.search')}
            className="pl-9"
          />
        </div>

        {filtered.length === 0 ? (
          <div className="flex flex-col items-center gap-2 py-6 text-center">
            <Blocks className="size-5 text-faint" />
            <span className="text-caption text-muted">{t('agent.skills.empty')}</span>
          </div>
        ) : (
          <div className="flex flex-col gap-2">
            {filtered.map((skill) => (
              <div key={skill.id} className="flex items-center gap-2 rounded-md bg-sunken px-3 py-2">
                <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                  <span className="truncate text-ui text-fg">{skill.label}</span>
                  <span className="truncate text-caption text-muted">{skill.description}</span>
                </div>
                {skill.locked ? <Tag tone="warning">{t('agent.control.skillsLocked')}</Tag> : null}
                <Button variant="outline" size="sm" disabled>
                  {t('agent.skills.install')}
                </Button>
              </div>
            ))}
          </div>
        )}
      </div>
    </ConfirmDialog>
  )
}
