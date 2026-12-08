// Package read 是 Agent 通用只读协议的纯规则包：授权 fail-closed、目录披露、
// 同参缓存键与分页边界。
//
// 具体只读工具（画布、模型目录、任务等）留在 app/业务域；本包只接收已冻结的
// 目录事实，不 import business_domain、repository 或 app。
package read
