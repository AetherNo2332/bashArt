// Package profiles 承载 Business Agent Profile（agent-profile/v1）的声明、
// 严格加载、fail-closed 校验与版本化注册表。
//
// 它不 import app/handler/service/repository：运行期工具目录与对象授权器留在
// 调用方，通过 Definition 的 meta/clone 投影接入。旧的 internal/agentprofiles
// 只是本包的兼容门面。
package profiles
