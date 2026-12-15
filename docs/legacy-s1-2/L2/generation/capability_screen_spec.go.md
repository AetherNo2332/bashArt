# `capability_screen_spec.go`

> 域：generation · 角色：AutoDL 工作流清单 → 固定画面规格归一 · 迁移判断：改判修订 · 代码量：约 105 行（非空）

## 1. 角色（承担什么）

依据官方插件包的工作流清单（`protocol.ManifestWorkflow`）为 AutoDL 视频模型确定可选分辨率标签与默认值：优先精确匹配模型 ID，否则用通配 `*` 条目；要求清单声明有效默认；限制最多 32 个标签、每标签 ≤40 runes；自定义标签保留写法、预设标签恢复清单原拼写。

## 2. 业务逻辑（可验证的事实）

- ✅ 常量：通用工作流 ID `*`；最多 `32` 个分辨率值；标签最长 `40` runes（`capability_screen_spec.go:13-19`）。
- ✅ 先找 `ProviderID=="autodl-comfyui"` 且 `ID==modelName` 的条目；没有则用 `ID=="*"`；都没有或清单无 resolutions/默认值不在其中 → 报“插件未声明有效的默认分辨率预设，请更新插件”（`:23-46`）。
- ✅ 归一结果：清空 `Ratios/DefaultRatio`；保留管理员所选 `Resolutions`（去重、去空格），超出 32 个拒绝；`VQuality` 相对清单预设做大小写不敏感恢复；默认值必须在所选集合内；写入 `FixedScreenSpec`（`:47-61,79-99`）。
- ✅ 清单字段读取：参数 `Mapping=="resolution"` 或 `Name=="resolution"`；`Defaults[parameter.Name]` 字符串（`:64-76`）。
- ✅ `CleanVideoScreenSpecValues` 去空、大小写不敏感去重、保留首次写法（`:101-114`）。
- ✅ `selectVideoScreenSpecValues` 要求至少一个且默认在所选值内，否则报“请至少选择一个完整分辨率，并从所选值中设置默认值”（`:94-98`）。
- ❓ 注释说 `workflows` 由调用方从官方插件包读取，但 `capability_normalize.go:112-120` 的 `host.NormalizeScreenSpec` 由宿主注入；即清单读取在宿主侧，规则在生成侧，边界不清，绿地应由 provider manifest 显式提供。

## 3. 连接（谁用它 / 它用什么）

- 上游：`capability_normalize.go:112-121`（autodl-comfyui 分支，经宿主回调）。
- 下游：`protocol.ManifestWorkflow`、`kernel`、本包 `CleanVideoScreenSpecValues`/`ApplyAutoDLVideoScreenSpec`。
- 跨域边：`provider` 插件 manifest → generation 归一 → AutoDL 视频 profile；绿地把“读取 manifest”与“清单规则”都放到 provider/workflow 适配（或 manifest 规范化在 channeladmin），generation 不读插件。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：精确/通配选择、默认必须在所选值内、标签长度/数量上限、预设拼写恢复、“清单即事实”防客户端伪造（文件头注释）——这些是插件化线路的边界精度。
- 反例：generation 通过宿主回调间接依赖插件包读取；`protocol.ManifestWorkflow` 类型穿透到生成核心；协议特例（autodl-comfyui）硬编码字符串。
- 反例：`*` 通用条目与精确条目优先级只在函数里体现，缺少显式 profile 字段。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider`（workflow/AutoDL 适配器与 manifest 归一）或 `channeladmin`（模型能力保存期由 manifest 生成 profile）；generation 只接收 `FixedScreenSpec` 数据并做通用“自动值→默认/显式值校验”。
- 保留：精确优先、默认在集合内、数量/长度上限、预设拼写。
- 改变：不读插件/不依赖 `protocol` manifest 结构；不按协议名特例；规则函数纯化。
- 最小测试：精确优先于 `*`；默认不在预设→拒；33 个标签→拒；41 runes→拒；大小写恢复预设拼写；自定义标签保留。

## 6. 证据

- `backend/internal/generation/capability_screen_spec.go:13-62` — 选择与归一入口。
- `backend/internal/generation/capability_screen_spec.go:64-114` — manifest 读取与值清洗。
- 调用点：`backend/internal/generation/capability_normalize.go:112-121`。
