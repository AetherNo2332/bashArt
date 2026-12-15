# `application/creation_route_rules.go`

> 域：task · 角色：路由类型显式校验与路由后配置回写 · 迁移判断：收敛合并 · 代码量：约 134 行

## 1. 角色（承担什么）

路由选择规则：根据 `routeKind`、`logicalModelId`、系统渠道/自定义渠道/工作流接口信号校验声明是否一致；并把 logicalmodel 解析结果回写到 input.config（去客户端供应字段、补齐协议/模型/价格档/能力参数）。

## 2. 业务逻辑（可验证的事实）

- ✅ 显式路由：无 routeKind 时，非系统渠道且 interface 是工作流则必须显式 `routeKind=workflow`（`creation_route_rules.go:22-37`）；四类声明各自的一致性矩阵（workflow 不能带 logicalModelId/systemChannel 且必须 workflow interface；logical_model 必须 logicalModelId 且不能 system/custom/workflow；system_channel 必须 systemChannel 且无 logicalModelId；custom_channel 对应；未知类型报错）（`:39-64`）。
- ✅ `applyRoutedProviderSelection`：从 `input.config` 删除客户端可伪造的供应字段：`channelId/channelModelKey/priceTierId/providerModelKey/apiFormat/interfaceType/baseUrl/apiKey/secretKey/headers/model/capabilityConfig`；用 `routed.Defaults` 补 provider 选项（仅空值）；`capabilityOptions` 覆盖同名字段；写回 `channelId/model/channelModelKey/interfaceType(唯一权威=协议)/priceTierId/providerModelKey`；图片 capability 时 `imageParameters=options` 并同步 `size/quality/imageResolution/transparentBackground/count`（`:66-119`）。
- ✅ `providerConfigOptionValue`：string/json.Number/其他 fmt.Sprint（`:121-130`）；`ApplyRoutedProviderSelection` 是 RawMessage 包装（`:132-141`）。

## 3. 连接（谁用它 / 它用什么）

上游：`application/creation_route.go:72-112`（prepareLogicalRoute）；下游：`logicalmodel.RoutedModel`、`generation.CanonicalModelOptionName/IsProviderCapabilityOption`。跨域边：task 内的路由逻辑实际属于 logicalmodel/generation 编排。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：**协议以服务端记录为唯一权威**、客户端供应字段全部丢弃、路由参数与真实请求共用同一组 canonical options（防“路由按 A 报价、请求按 B 生成”）。问题：这段属于 logicalmodel/generation 的职责却写在 task application；需要读 `generation` 大量内部函数，task 与模型域深度耦合。

## 5. 绿地重写落点（What if rewriting）

不迁入 task：归 `capability/logicalmodel` 的路由解析 + `capability/generation` 的规格/参数映射，由 `api.Preparer` 在 `Prepare` 内调用；`capability/task/intake` 只拿 `Prepared` 的冻结结果（routing/pricing/input），不再自己改 config。注意保留“客户端不可信 config 字段”的清理清单与协议权威规则。

## 6. 证据

`backend/internal/task/application/creation_route_rules.go:13-64,66-141`；调用 `application/creation_route.go:72-112`。
