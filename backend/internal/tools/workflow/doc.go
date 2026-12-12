// Package workflow 拥有云端工作流（RunningHub）的纯规则：字段映射解析、取值换算、
// 严格校验、插件登记与前置校验、提交参数构建、产物与失败响应解析。
//
// Owner：规则与协议事实。Non-goals：不 import internal/app、handler、service、
// repository；不发起 HTTP、不读写任务状态、不落存储——这些由 app 组合根编排后
// 以参数注入。
package workflow
