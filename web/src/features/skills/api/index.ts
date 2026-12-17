/**
 * skills 域端口适配层：缺省回退实现对外出口。
 * 真实 wire 适配由 app 装配层注入；本层不接触业务规则（守卫 G16）。
 */

export { createUnavailableSkillsPorts, UnavailableSkillsPortError } from './unavailable'
