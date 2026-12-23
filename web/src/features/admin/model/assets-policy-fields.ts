/**
 * `assets.policy` 字段元数据入口（key / wire 名 / 允许区间 / 内置默认值 / 是否可空）。
 *
 * 唯一真源在 assets 能力包（`@/capabilities/assets` 的 `ASSETS_POLICY_FIELDS`）：产生它的能力包
 * 才知道策略文档有哪些叶子。前端守卫 G31 只允许 `features/**` 以 `import type` 引用能力包（实现经
 * `app/` 装配注入），故这里以再导出（非值导入）把同一份元数据交给同层 model 与 ui 消费，
 * 不在框架层复制第二份字段清单。
 */

export {
  ASSETS_POLICY_FIELDS,
  type AssetsPolicyFieldKey,
  type AssetsPolicyFieldSpec,
} from '@/capabilities/assets'
