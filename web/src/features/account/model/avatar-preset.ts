/**
 * 头像预设闭集的本域再导出（唯一真源 identity 能力包 `@/capabilities/identity`）。
 *
 * G31 只允许 features 以 `import type` 引用能力包合同；闭集常量经本域 model 再导出
 * 交给端口与 ui 消费，不在 account 域复制第二份枚举清单。
 */
export { AVATAR_PRESET_OPERATIONS, type AvatarPreset } from '@/capabilities/identity'
