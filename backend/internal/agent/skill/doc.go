// Package skill 是 Agent 技能快照的纯规则包：版本钉住、文本文件筛选、Pi 原生
// 名称/描述归一化、入口摘要与分页读取。
//
// 技能仓库、用户安装状态和权限留在调用方；本包只接收已冻结的版本事实，不 import
// business_domain、repository 或 app。
package skill
