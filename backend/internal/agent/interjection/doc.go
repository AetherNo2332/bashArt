// Package interjection 是 Agent 运行中插话的纯规则包：内容/标识校验、终态判定、
// 幂等记忆、来源与模型可见文案。
//
// 队列持久化、事件发射与权限/生成通知的来源常量留在 app；本包不 import
// business_domain、repository 或 app。
package interjection
