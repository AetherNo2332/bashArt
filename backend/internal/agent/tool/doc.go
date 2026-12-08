// Package tool 是云端 Agent 通用工具协议的纯规则包：工具名合同、Schema 预检、
// 描述文本目录与分派骨架。
//
// 本包不持有具体业务工具：执行器、业务门控与画布节点语义留在 app 或业务域，
// 调用方只注入名称、Schema 与处理函数。这里不 import business_domain、
// repository 或 app，也不出现 canvas/drama/shortplay/ecommerce 业务类型。
package tool
