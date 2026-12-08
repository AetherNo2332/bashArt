// Package preset 是 Agent 技能配方（presets.json）的纯规则包：文件版本、按名
// 解析、工具声明归一化/越界校验、预读工具覆盖与去向文案。
//
// 技能包读取、画布命令展开与执行器留在调用方；本包不 import business_domain、
// repository 或 app。
package preset
