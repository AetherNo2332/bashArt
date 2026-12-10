// Package capability 冻结一次 Agent 运行可以执行的工具集合、目录版本与体积预算。
//
// 它只读调用方注入的 Policy/Admission/Lookup，不持有工具注册表，不 import
// business_domain、repository 或 app；具体工具执行器与业务门控留在消费者。
package capability
