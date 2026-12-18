/**
 * affiliate 能力包门面：只再导出合同类型、推广码纯规则、端口轴与适配器工厂，
 * 供 `features/*`（经 app 注入）与 `app/` 装配使用。
 *
 * 纪律（§7.12 / §7.13）：
 * - 不含 JSX / React；不 import features、app、services、shared 或其它能力包实现；
 * - 跨能力协作经 `app/` 装配注入；消费方只取本包自有类型。
 */

export * from './contracts'
export * from './ports'
export { createAffiliateAdapter, type AffiliateAdapter, type AffiliateAdapterDeps } from './adapter'