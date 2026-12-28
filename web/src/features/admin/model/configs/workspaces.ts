/**
 * 工作区声明（声明单一真源）：同一个「哪个配置对象挂在哪个工作区的哪个视图位置」的事实只在这里写一次。
 *
 * 只放组合关系——id 引用 + 视图顺序 + 分节；配置自身的 titleKey / descriptionKey / columns / fields
 * 仍归各域注册表文件（registry.ts 只做 import + 数组展开）。
 *
 * 硬约束：条目必须是对象字面量（守卫按静态字面量解析），不得用 map / filter / 工厂函数 / spread 生成，
 * 也不得复制配置自身字段的任何清单。
 */

export interface WorkspaceSection {
  readonly key: string
  readonly titleKey: string
}

export type WorkspaceMember =
  | { readonly configId: string; readonly sectionKey?: string }
  | { readonly paneKey: string; readonly sectionKey?: string }

export interface WorkspaceDecl {
  readonly id: string
  /** 承载该工作区的导航配置对象 id：必须存在于 ADMIN_CONFIGS 且带 route。 */
  readonly hostConfigId: string
  /** 视图有序清单：顺序即 Segmented / 左侧列表顺序，第一项即默认视图。 */
  readonly members: readonly WorkspaceMember[]
  /** 分节顺序与文案 key；缺省即单节。 */
  readonly sections?: readonly WorkspaceSection[]
}

export const WORKSPACES: readonly WorkspaceDecl[] = [
  {
    id: 'payments',
    hostConfigId: 'payments',
    members: [
      { configId: 'payment-channels' },
      { configId: 'payment-products' },
      { configId: 'payment-settings' },
      { configId: 'payments' },
      { configId: 'payment-reconciliations' },
    ],
  },
  {
    id: 'settings',
    hostConfigId: 'settings',
    members: [
      { configId: 'appearance', sectionKey: 'appearance' },
      { configId: 'drawing-engine', sectionKey: 'appearance' },
      { configId: 'features', sectionKey: 'appearance' },
      { configId: 'access', sectionKey: 'appearance' },
      { configId: 'task-policy', sectionKey: 'task-policy' },
      { configId: 'identity-policy', sectionKey: 'task-policy' },
      { configId: 'assets-policy', sectionKey: 'task-policy' },
      { configId: 'storage-quota', sectionKey: 'task-policy' },
      { configId: 'response-interception', sectionKey: 'task-policy' },
      { configId: 'billing-auto-refund', sectionKey: 'task-policy' },
      { configId: 'referral-settings', sectionKey: 'task-policy' },
      { configId: 'storage', sectionKey: 'storage' },
      { configId: 'storage-access', sectionKey: 'storage' },
      { configId: 'ark-private-assets', sectionKey: 'storage' },
      { configId: 'agent', sectionKey: 'skills' },
    ],
    sections: [
      { key: 'appearance', titleKey: 'admin.config.appearance.title' },
      { key: 'task-policy', titleKey: 'admin.taskPolicy.section.scalars' },
      { key: 'storage', titleKey: 'admin.config.storage.title' },
      { key: 'skills', titleKey: 'admin.group.skills' },
    ],
  },
  {
    id: 'channels',
    hostConfigId: 'channels',
    members: [
      { configId: 'channels' },
      { paneKey: 'models' },
      { paneKey: 'logical-models' },
    ],
  },
]
