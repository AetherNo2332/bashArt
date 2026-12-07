// Package agent 是后端 Agent 运行时的第三个根包：它只放跨子包共享的端口与
// 最小身份类型，具体规则落在子包。
//
//   - context：语义检查点与持久化事件窗口契约。
//   - memory：用户长期记忆条目的纯规则。
//   - profiles：Business Agent Profile 的声明、校验与注册表。
//   - receipt：工具回执的模型视界契约。
//
// 根包不得 import 任何 business_domain 包（canvas、drama、shortplay、
// ecommerce*、platform、creationplatform）；业务适配器通过子包注册投影或在
// 调用方实现端口接入，业务实体不回落到这里。
package agent
