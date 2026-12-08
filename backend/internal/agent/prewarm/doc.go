// Package prewarm 是 Agent 预执行（prewarm）的通用协议规则：wire 形态归一化、
// 挂载增量、程序结果判定与工具条目去重。
//
// 命令语法、画布只读校验与执行器留在调用方；本包不 import business_domain、
// repository 或 app。
package prewarm
