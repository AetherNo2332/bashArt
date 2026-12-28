import type { AdminNavConfig, ConfigField } from '../types'
import { COL_DESC, COL_KIND, COL_NAME, COL_STATUS, COL_TIME } from './columns'

/** D 组（技能 / 扩展）：工作台工具、技能目录、编辑页、分类策展。 */

// ── 表单字段定义 ────────────────────────────────────────────────────────────

const SKILL_EDIT_FIELDS: readonly ConfigField[] = [
  { key: 'name', labelKey: 'admin.field.name', kind: 'text', required: true, placeholderKey: 'admin.field.name.placeholder' },
  { key: 'summary', labelKey: 'admin.field.summary', kind: 'textarea', placeholderKey: 'admin.field.summary.placeholder' },
  { key: 'category', labelKey: 'admin.field.category', kind: 'select', options: [] },
  { key: 'instructions', labelKey: 'admin.field.instructions', kind: 'textarea', placeholderKey: 'admin.field.instructions.placeholder' },
]

export const SKILLS_CONFIGS: readonly AdminNavConfig[] = [
  // ── D 技能 / 扩展 ─────────────────────────────────────────────────────────
  {
    id: 'workbench-tools',
    group: 'D',
    route: '/admin/workbench-tools',
    titleKey: 'admin.config.workbench-tools.title',
    descriptionKey: 'admin.config.workbench-tools.description',
    kind: 'list',
    // 管理员全量工具目录（含 disabled）经 workbench 能力包 `/api/workbench/admin/tools` 接通。
    port: 'listWorkbenchTools',
    columns: [COL_NAME, COL_KIND, COL_STATUS],
  },
  {
    id: 'skills',
    group: 'D',
    route: '/admin/skills',
    titleKey: 'admin.config.skills.title',
    descriptionKey: 'admin.config.skills.description',
    kind: 'list',
    gap: 'B-05',
    gapLabelKey: 'admin.gap.B-05',
    port: 'listSkills',
    columns: [COL_NAME, COL_KIND, COL_STATUS, COL_TIME],
  },
  {
    id: 'skill-edit',
    group: 'D',
    route: '/admin/skills/:skillId/edit',
    titleKey: 'admin.config.skill-edit.title',
    descriptionKey: 'admin.config.skill-edit.description',
    kind: 'form',
    gap: 'B-05',
    gapLabelKey: 'admin.gap.B-05',
    port: 'listSkills',
    fields: SKILL_EDIT_FIELDS,
    actions: [
      { key: 'save', labelKey: 'admin.common.save', variant: 'default', disabled: true },
      { key: 'delete', labelKey: 'admin.common.delete', variant: 'danger', disabled: true },
    ],
  },
  {
    id: 'skill-curation',
    group: 'D',
    route: '/admin/skill-curation',
    titleKey: 'admin.config.skill-curation.title',
    descriptionKey: 'admin.config.skill-curation.description',
    kind: 'list',
    gap: 'B-05',
    gapLabelKey: 'admin.gap.B-05',
    port: 'listSkillCategories',
    columns: [COL_NAME, COL_KIND, COL_DESC],
  },
]
