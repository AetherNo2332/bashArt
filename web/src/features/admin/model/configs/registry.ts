import type { AdminConfig, AdminNavConfig } from '../types'
import { ANALYTICS_CONFIGS } from './analytics'
import { AFFILIATE_EMBEDDED_CONFIGS, AFFILIATE_POLICY_CONFIGS } from './affiliate'
import { BILLING_CONFIGS, BILLING_EMBEDDED_CONFIGS } from './billing'
import { CHANNELS_CONFIGS } from './channels'
import { MAIL_CONFIGS } from './mail'
import { NOTICES_CONFIGS } from './notices'
import { SETTINGS_CONFIGS, SETTINGS_EMBEDDED_CONFIGS } from './settings'
import { SKILLS_CONFIGS } from './skills'
import { USERS_CONFIGS } from './users'

/**
 * 后台配置对象注册表（声明单一真源）。
 *
 * 每条声明：路由模板 / 所属组 / 文案 key / 页面形态 / 后端缺口 / 端口方法 / 字段 / 列 / 动作。
 * 路由解析、侧栏导航、表单与列表渲染器全部从本表派生；老地址重定向不迁（侦察报告 §7）。
 *
 * 缺口标注对齐侦察报告 §6；只有真实缺后端 / 断链的配置对象才声明 `gap` + `gapLabelKey`，
 * PageFrame 仅对它们渲染缺口 Notice。已接通读 / 写 / 导出轴的对象不声明 gap，
 * 避免误导性的“能力包已就位”占位提示常驻在可用页面上：
 *  - capability：现有能力包（identity/audit/billing/policysettings/assets）可接；
 *  - B-03：渠道 / 模型目录（provider/logicalmodel）缺；
 *  - B-04：任务（task）缺，明细恢复不可用；
 *  - B-05：技能 / 工具（skills/tools）缺；
 *  - B-06：对应业务 module / 专属 capability 缺，先占位。
 *
 * 注册域名白名单 `email_domain_whitelist` 并入 M 组 mail-settings 邮件设置页
 * （与老仓 `/admin/settings/email` 同页同保存动作），存储真源仍为 policysettings 同名键
 * （不再混在 F 组 access 表单）。
 */

export const ADMIN_CONFIGS: readonly AdminNavConfig[] = [
  ...ANALYTICS_CONFIGS,
  ...USERS_CONFIGS,
  ...CHANNELS_CONFIGS,
  ...BILLING_CONFIGS,
  ...SKILLS_CONFIGS,
  ...SETTINGS_CONFIGS,
  ...AFFILIATE_POLICY_CONFIGS,
  ...NOTICES_CONFIGS,
  ...MAIL_CONFIGS,
]

export const EMBEDDED_CONFIGS: readonly AdminConfig[] = [
  ...BILLING_EMBEDDED_CONFIGS,
  ...SETTINGS_EMBEDDED_CONFIGS,
  ...AFFILIATE_EMBEDDED_CONFIGS,
]
