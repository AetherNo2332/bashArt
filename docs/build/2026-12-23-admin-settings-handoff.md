# 管理员设置面迁移 — 交接与后续待办（2026-12-23）

> 分支：feat/admin-settings-gap-integration；交接基线 HEAD：7febabf14。
> 权威裁定：docs/design/gen2/admin-settings-capability-policy-2026-12-23.md、docs/design/gen2/open-decisions-2026-12-23.md（OD-2026-12-23-13）。本文只登记「当前事实 + 后续待办 + 接手入口」，不复制裁定全文；行号以 7febabf14 实读为准，改动前请重新实读。
> 老项目只读取证见 gen2 文档（取证仓 open-ai-canvas-pr3，HEAD ac650b6e6）。

## 0. 当前状态（接手先看）

- 工作区：工作树干净（仅未跟踪 .codegraph/、.mcode-src-probe/）。§10 第二轮、§11 第三轮、§12 第四轮改动均已按包分批提交；**第四轮结束时管理员面 gap 占位由 12 降至 6**（余 agent/skills 4 条 + ark-private-assets + agent-lessons）。
- 第三轮验证（集成者复跑）：`go build ./...` → 0；`go run ./scripts/arch --quiet` → `arch: OK (0 findings, no baseline, no exemptions)`；`go test ./... -count=1` 全绿（assembly 166s、cmd/server 8.7s）；`cd web && bun run i18n:gen && bun run verify` 由子 agent 复跑 → 3490 keys × 2 locales、1820 tests、`bun test scripts/guard.test.ts` 44 pass。
- 已通过：
  - cd backend && go build ./...
  - cd backend && go test ./assembly/... -count=1（64s 级）
  - cd backend && go test ./capability/provider/... ./capability/task/... ./capability/identity/... ./capability/assets/... ./capability/policysettings/... ./capability/storagequota/... -count=1
  - cd backend && go run ./scripts/arch --quiet → arch: OK (0 findings, no baseline, no exemptions)
  - cd web && bun run i18n:gen && bun run verify（3408 keys × 2 locales；1756 tests）；bun test scripts/guard.test.ts → 44 pass
- **P0 已收口（上一轮红灯已消）**：提交 `47093e4ae` 补齐 identity/assets/task 三处 `Policy` 注入、挂载 task 两条 `/admin/policy*` 路由、接入 `provider.policy`（`providerPolicyStore` + `UpstreamRequestTimeout`），并把 `runtime-policy-allowlist.txt` 中的 `assembly/workbench.go` 删除。原文所述 `identity/http: Deps.Policy is required for the admin policy endpoints` 装配红灯已不再复现。
- 前端：最后一次完整验证在 a0bc94c7a（bun run i18n:gen && bun run verify 退出 0；i18n 3376 keys × 2 locales；bun test scripts/guard.test.ts 44 pass）。其后只有后端提交，前端未再改动。
- 7febabf14（provider）是在子 agent 连续无效工具调用失败后，由集成者修复 module_policy_test.go 中 4 处非法字面量 []byte({}) → []byte(反引号包裹的 {}) 后手工提交；provider 测试、go vet、架构守卫均已复跑通过。

## 1. 已完成批次（按提交）

| 批次 / 内容 | 提交 | 要点 |
| --- | --- | --- |
| 设计裁定 OD-2026-12-23-13 | 64a618d51 | 五条裁定、52 字段 owner 映射、GAP 登记、B1~B6 批次 |
| B1 只读 key 目录 | 8ac0acefe | GET /admin/settings/catalog；KeyDescriptor；目录路径优先、真实 key catalog 回落；PUT 405 |
| B2 storage-quota 策略页 | 6bd04457c、cc5a2d050 | StorageQuotaPolicyAdminPort + /admin/settings/storage-quota 专用面板与测试 |
| 文档回填 B1/B2 | 21186d212 | gen2 文档与 OD-13 |
| 前端守卫 G43/G44 | bc5a02517 | 该提交因共享暂存区混入 identity 10 个文件（identity.policy 即在此提交内） |
| B3 assets | afacae859 | assets.policy + policy 子包；仅注入端口，未切换运行时消费 |
| B3 task | c7f0cf703 | task.policy + policy 子包；worker_concurrency 与按任务类型 ExecutionTimeout |
| B3 identity | bc5a02517 内 | identity.policy + policy 子包；注册/登录预算已接 |
| 后端守卫 A/B/C | c26d158fa | G5-PS-API-FREEZE / G5-PS-KEY-SOURCE / G5-PS-RUNTIME-FREEZE（rule.go:79-81） |
| 文档回填 B3 / 守卫 | c97a12233、c2746d975 | |
| assembly 第一轮接线 | 045ad4591 | 三包 KeySpec（assembly/policy_document_adapter.go:23-29）、三个 PolicyStore 适配器、slice1/workbench 注入、worker 切 task.policy |
| 文档回填 assembly | 19d7a00c2 | |
| B4 前端退场 | a0bc94c7a | 删 runtime-policy 页与 RUNTIME_POLICY_MAPPER / mapperFor 的 runtime_policy 分支、4 个已退役 ecommerce 占位与空 E 组；G44 legacy 收缩（ENTRY 已空，MAPPER 余 5 key）；夹具/测试同步；web/src 已无 runtime_policy 残留 |
| assets 策略端点 | e4f7a315b | GET/PUT /assets/admin/policy、POST /assets/admin/policy/reset；400 assets.invalid_policy / 409 assets.revision_conflict；未注入 Policy 时 503 assets.unavailable |
| identity 策略端点 | c32f24406 | GET/PUT /identity/admin/policy、POST /identity/admin/policy/reset；Deps.Policy 必填；400 identity.invalid / 409 identity.conflict |
| task 策略端点 | a3ac89edb | GET/PUT /admin/policy、POST /admin/policy/reset（task handler 常量 handler.go:50-51）；400 task.invalid_policy / 409 task.revision_conflict |
| provider 策略 | 7febabf14 | provider.policy（upstream_request_timeout_seconds 默认 300、[10,600]）；GetProviderPolicy/SaveProviderPolicy/ResetProviderPolicy 与 UpstreamRequestTimeout；无 HTTP 端点 |
| P0 assembly 收口 | 47093e4ae | identity/assets/task 三处 Policy 注入 + task 两条 `/admin/policy*` 路由 + provider.policy KeySpec/适配器 + `UpstreamRequestTimeout` 替换 runtime_policy 读取；allowlist 删 workbench.go |
| policysettings 退场 | 7ce653664 | 删 runtime_policy 聚合键（键/类型/视图/默认/校验/解码）与两个旧 task 键常量；runtime-policy-allowlist 归零 |
| storage.quota_policy 退场 | bbebd9324 | storagequota 自持 `KeyStorageQuotaPolicy`；assembly 通用 json KeySpec + storageQuotaPolicyStore；删 quota_policy_adapter 与 policysettings 同形 DTO |
| 前端 task 策略页 | 81e8069ca | `web/src/capabilities/task/policy.ts` 字段元数据 + 端口/适配器/表单/面板；registry kind `task-policy`；i18n 3408 keys；verify 绿 |
| 前端 identity 策略页 | 64d7aefcc | 同构页（4 个频控字段）；端口面 23 轴 / 131 方法；i18n 3437 keys；verify 1769 tests 绿 |
| 前端 assets 策略页 | c06daab68 | 同构页（6 个存储策略字段，`recycle_bin_retention_days` 可空：留空下发 null、显式 0 保留）；端口面 24 轴 / 134 方法；i18n 3470 keys；verify 1789 tests 绿 |
| 前端测试去竞态 | cf26062f4 | `use-drama-studio.test.tsx` 固定 sleep 改为等待派生门（全量并发下的既有 flake） |

新增策略键与端点现状：

| 键 | Owner | 能力包端点 | assembly 挂载 / 注入状态 |
| --- | --- | --- | --- |
| task.policy | task | task handler：GET/PUT /admin/policy、POST /admin/policy/reset | 已注入 `Policy: taskModule`、两条精确路由已挂载（workbench.go:331-338、361-366） |
| identity.policy | identity | GET/PUT /identity/admin/policy、POST /identity/admin/policy/reset | 已注入 `Policy: module`（slice1.go:723-726，必填）；/identity/ 已挂载（slice1.go:358） |
| assets.policy | assets | GET/PUT /assets/admin/policy、POST /assets/admin/policy/reset | 已注入 `Policy: module`（slice1.go:785-797）；/assets/admin/ 已挂载（slice1.go:470） |
| provider.policy | provider | 无 HTTP 端点 | KeySpec 已注册、`providerPolicyStore` 已注入、RequestTimeout 改读 `UpstreamRequestTimeout`（workbench.go:211-226） |
| storage.quota_policy | storagequota | GET/PUT /storage-quota/admin/policy、POST .../reset | 已改为通用 json KeySpec + `storageQuotaPolicyStore`（bbebd9324），policysettings 不再持同形 DTO |

说明：identity 真实装配下 CAS 冲突由 identityPolicyStore 透传 policysettings.ErrRevisionConflict，经 writeClassified 兜底为 409 policysettings.conflict（与 storagequota 现有行为一致）。

## 2. P0 — assembly 收口（已完成，提交 47093e4ae）

> 本节清单已全部落地：三处 `Policy` 注入、task 两条 `/admin/policy*` 路由、provider KeySpec + `providerPolicyStore` + `UpstreamRequestTimeout` 闭包替换、allowlist 删除 `assembly/workbench.go`；`go test ./assembly/...` 全绿，`arch: OK`。

写域：backend/assembly/**。完成后应让 go test ./assembly/... 全绿，并让 runtime-policy-allowlist.txt 收缩。

1. identity 注入（修复当前红）：backend/assembly/slice1.go:723-726 的 identitysurface.New(identitysurface.Deps{...}) 增加 Policy: module（module 已实现 identity api.PolicyAdmin）。
2. assets 注入：backend/assembly/slice1.go:785-797 的 assetssurface.New(assetssurface.Deps{...}) 增加 Policy: module（module 已实现 assets api.PolicyAdmin；不加则 /assets/admin/policy 运行期 503 assets.unavailable）。
3. task 注入与挂载：
   - backend/assembly/workbench.go:326-332 的 taskhttp.Deps 增加 Policy: taskModule。
   - 在 workbench.go:355 附近为 taskHandler 增加两条路由：out.Routes.Handle("/admin/policy", taskHandler) 与 out.Routes.Handle("/admin/policy/reset", taskHandler)（task handler 在 ServeHTTP 内精确匹配这两个路径，见 task/surface/http/handler.go:50-51、127-132）。
   - 风险：task 策略端点目前是不带 capability 前缀的 /admin/policy*，挂载前确认 ServeMux 无冲突，并评估是否让 task owner 改名为 /admin/tasks/policy*（需同批改 task handler 与测试）。
4. provider 接入：
   - backend/assembly/policy_document_adapter.go：新增 providerPolicyStore（Load/Save/Reset 走 loadPolicyDocument/savePolicyDocument，键 providerapi.KeyProviderPolicy，Reset 用 provider 的 DefaultPolicy），编译期断言 providerapi.PolicyStore；在 capabilityPolicySettingSpecs()（:23-29）加 {Key: providerapi.KeyProviderPolicy, Kind: "json", Owner: "provider"}（G5-PS-KEY-SOURCE 要求 KeySpec 键对应唯一 Key* 常量，KeyProviderPolicy 已存在）。
   - backend/assembly/workbench.go:211-222：删除读取 slice1.Policy.RuntimePolicy 的 providerRequestTimeout 闭包；向 provider.New 传 Policy: &providerPolicyStore{policy: slice1.Policy}，RequestTimeout 闭包改为调用 providerModule.UpstreamRequestTimeout(context.Background())（该函数已 fail-closed 到 300s，不用 ctx 传播错误）。注意构造顺序：可先声明 var providerModule *provider.Module，再用闭包捕获；transport 每次 Execute 调 RequestTimeout。
   - 完成后从 backend/scripts/arch/runtime-policy-allowlist.txt 删除 assembly/workbench.go（只剩 policysettings 三文件）。
5. 验证：cd backend && go test ./assembly/... -count=1 && go test ./capability/provider/... -count=1 && go run ./scripts/arch --quiet。

## 3. P1 — policysettings 退场清理（已完成：7ce653664、bbebd9324）

> 实际落地：`7ce653664` 删除 `KeyRuntimePolicy` / `RuntimePolicy` / `RuntimePolicyView` / 两个旧 task 键常量与其校验/解码/默认，`runtime-policy-allowlist.txt` 归零（保留文件与头注释）；`bbebd9324` 删除 `storage.quota_policy` 同形 DTO 与第二套默认/校验，真源归 storagequota（新增 `storagequota/api` 的 `KeyStorageQuotaPolicy`），assembly 改注册通用 json KeySpec + `storageQuotaPolicyStore`，删除 `assembly/quota_policy_adapter.go` 及其测试。`policysettings` 生产代码已无 `Quota`/`quota_policy`/`RuntimePolicy` 引用；两份 legacy 台账同步收缩。

前置：P0 的 provider 接入完成，assembly 不再读 RuntimePolicy。写域：backend/capability/policysettings/** 与守卫台账；以下行号来自 045ad4591 实读，改动前复核。

1. 删除 runtime_policy 聚合键：
   - api/contract.go:116-121 KeyRuntimePolicy；module.go:120 KeySpec；module.go:519-534 Module.RuntimePolicy。
   - policy/policy.go:103-112（RuntimePolicy）、114-127（边界常量）、129-134（RuntimePolicyView）、153-181（默认/超时换算）、217-229（DefaultRuntimePolicy）、281-305（校验）、323-337（DecodeRuntimePolicy）。
   - 测试：policy/policy_test.go:86-145、196-229；module_test.go:917、931、1058-1087、1253-1301；store/module_sqlite_test.go:474-480；surface/http/handler_test.go:587、616。
   - 台账：policysettings-consumer-legacy.txt:36 删 KeyRuntimePolicy；runtime-policy-allowlist.txt 应归零（保留文件与头注释，规则仍生效）；完成后 runtime_policy 全仓生产代码应零引用（守卫 G5-PS-RUNTIME-FREEZE 仍会拦住新增）。
2. 删除两个旧 task 键常量：
   - api/contract.go:108-115（KeyTaskMaxConcurrency、KeyTaskExecutionTimeoutSeconds）；生产代码已无引用。
   - 测试：key_catalogue_test.go:22-54（externallyInjectedKeySpecs）、module_test.go:376-377、420-427、452-501。
   - 台账：policysettings-consumer-legacy.txt:34-35。
3. 删除 storage.quota_policy 同形副本（按 OD-13 裁定 1：真源归 storagequota）：
   - policysettings api/contract.go:156-160（KeyStorageQuotaPolicy）、360-392（QuotaPlanCapacity / QuotaUserOverride / StorageQuotaPolicy）；module.go:129（KeySpec，ValidateQuotaPolicyRaw）、537-669（Get/Save/ResetStorageQuotaPolicy）；policy/policy.go:138-151、341-455（第二套默认/归一化/校验）。
   - 消费：assembly/quota_policy_adapter.go:15-101（quotaPolicyStore 与 DTO 映射）、slice1.go:431；测试 assembly/quota_policy_adapter_test.go、policysettings/store/module_sqlite_test.go:616-700、surface/http/handler_test.go:590、625。
   - 台账：policysettings-consumer-legacy.txt:23-24、26、48；policysettings-key-legacy.txt:24（builtin storage.quota_policy）。
   - 方向：storagequota 侧已有自持 DTO/校验（capability/storagequota/policy），清理前先复核 storagequota 的键常量与 PolicyStore 适配方式；policysettings 只保留通用 kind 校验或由 owner 提供 Validate；assembly quota 适配器收窄为原始 JSON 透传或改为直接落 storagequota 自有键。同步收缩上述台账。
4. 验证：cd backend && go test ./capability/policysettings/... ./capability/storagequota/... ./assembly/... -count=1 && go run ./scripts/arch --quiet。

## 4. P1 — 前端后续（策略页接线 + 占位清理）

> 进度（2026-12-23 本轮）：`task.policy`（`81e8069ca`）、`identity.policy`（`64d7aefcc`）、`assets.policy`（`c06daab68`）三张管理员策略页均已落地，均把字段元数据放 `web/src/capabilities/<pkg>/policy.ts`、`mapperFor` 零改动；端口面 24 轴 / 134 方法；i18n 3376 → 3470 keys；`bun run verify` 1789 tests 全绿。全量并发下 `use-drama-studio` 用例的固定 sleep 竞态已修（提交 `cf26062f4`）。
>
> 第二轮（执行点接线 + B5 首批，工作区改动、待集成提交）：`assets` 签名 TTL/回收站回收、`task.active_task_limit`、identity 两项频控已接生产调用点；G44 的 5 个 legacy mapper key 已下沉到能力包（白名单清空）；`payment-products` 前后端已接通。事实见 §5 与 §10。

1. 三包策略页接线（仿 storage-quota 先例，OD-13 裁定 4 三层结构）：
   - 先例文件：web/src/capabilities/storage-quota/{ports,adapter}.ts（StorageQuotaPolicyAdminPort）；features/admin/model/axes/storage-quota-policy.ts、hooks/use-storage-quota-policy.ts、ui/storage-quota-policy-pane.tsx、model/storage-quota-policy-form.ts；registry 条目 storage-quota（kind storage-quota-policy）；admin-shell.tsx:70-72 分派。
   - 端点 contract（响应统一 {"policy": 归一化策略对象, "revision": N}；PUT body {"policy":{...},"expected_revision":N}；reset body {"expected_revision":N} 可空）：
     - task：挂载后的 /admin/policy 与 /admin/policy/reset；
     - identity：/identity/admin/policy 与 /identity/admin/policy/reset；
     - assets：/assets/admin/policy 与 /assets/admin/policy/reset。
   - 字段元数据放能力包（避免再写 key→形状硬编码）；G44 会拦截 mapperFor 新增分支。
   - provider 暂无 HTTP 端点，若要管理页需先在 provider 增加 surface/http 策略端点并挂载。
2. G44 legacy 已收缩完成：5 个 key（`storage.system`、`allow_user_s3`、`auto_refund_enabled`、`response_interception`、`site_appearance`）的形状元数据下沉到 `web/src/capabilities/policysettings/policy.ts` 与 `web/src/capabilities/billing/policy.ts`，`mapperFor`/5 个 mapper 常量已删除，adapter 改走 `POLICY_SHAPE_BY_SCOPE` 查表；`ADMIN_POLICY_MAPPER_LEGACY` 与 `ADMIN_POLICY_ENTRY_LEGACY` 现均为空集，规则判据未放宽（`guard.mjs:1311,1319,1560-1583`），夹具改为「legacy key 分支也判红」。
3. 文档措辞：web/DEPENDENCIES.md:142 仍写「B4 删除后须同步移除 ADMIN_POLICY_ENTRY_LEGACY 与 ADMIN_POLICY_MAPPER_LEGACY」，已过时，改为记录 ENTRY 已空、MAPPER 余 5 key。
4. 剩余 12 个 gap 占位（registry.ts，E 组 4 个 ecommerce 已删，`payment-products` 已接通）：feedbacks、plugins、pose-library、skills、skill-edit、skill-curation、prompt-templates、agent、ark-private-assets、system-update、system-performance、agent-lessons。逐条归属与动作见 gen2 文档 §4.2（GAP-10~26）；其中 agent/skills 相关（skills、skill-edit、skill-curation、agent、agent-lessons）已交外部协作者，不在本仓派工。
5. 当前分组：7 组（E 组已删除）；配置对象 45 → 48 条（新增 task/identity/assets 三张策略页）；i18n 3470 keys × 2 locales。
6. 验证：cd web && bun run i18n:gen && bun run verify；bun test scripts/guard.test.ts。

## 5. 已知行为变更与未接执行点（不阻塞上面的批次，但需逐项收口）

- task：`active_task_limit` 已接执行点——`intake.Submit` 在幂等 replay 之后、计费之前检查；计数 `user_id + status ∈ (queued,running) + billing_kind <> 'none'`（排除控制租约），超限 `api.ErrActiveTaskLimitExceeded` → task HTTP 409 `task.active_task_limit_exceeded`，canvas 提交与 workbench 适配层映射为 409 conflict。已知差异：计数与提交不同事务（TOCTOU），并发极限下可能多放行 1 个。
- identity：`email_code_per_hour`（`RequestCode`/`RequestAccountCode`，key `email_code:<peerIP>`，1h）与 `login_ip_per_ten_minutes`（`Login`/`LoginWithCode`，key `login_ip:<peerIP>`，10m）已接执行点；api 签名增加 `RequestFingerprint`，HTTP surface 传 `RemoteAddr`。**风险**：`peerIP` 只取 `RemoteAddr`，反代部署下全站共享出口 IP 预算（默认 60 发码/h、50 登录/10m），需另裁受信代理头解析。`register_per_hour` 仍为 per 提交标识（未改），登录窗口 10m 不变。
- assets：签名 URL 生命周期已切策略——`SignedURLTTL` 常量删除，`ResolveURL` 走 `access_url_ttl_seconds`、新增 `ResolveProviderURL` 走 `provider_access_url_ttl_seconds`，签名窗口仍 `ttl/4`；assembly 的 `workbench_worker.go:407`（任务输入引用）与 `agent_billing.go:568`（model-step 素材）已改调 `ResolveProviderURL`，策略读取失败按 `api.Default*`（4h）回落。回收站：`Module.ReclaimTrash` 按 `recycle_bin_retention_days` 扫描 `delete_sealed_at`（显式 0 跳过、nil/负数按 30），已注册维护任务 `assets_reclaim_trash`（`assembly/maintenance.go`，1h 间隔、5m 超时、租约 6m），失败条目转既有 `failed` deletion job 由 `assets_retry_deletions` 重试。
- assets 仍开（infra 驱动层，`backend/cmd/server/infra/**`）：`http.Client{}` 未设超时（`aliyun.go:67`、`qiniu.go:215`、`tencent.go:70`）未消费 `transfer_timeout_seconds`；64KB 错误体上限（`aliyun.go:30`、`qiniu.go:31`）未消费 `error_body_kb`；`s3.go` 的 `DefaultS3MaxBufferedUploadSize` 未消费 `non_seekable_buffer_mb`；`qiniu.go:39` 的 `qiniuDefaultPresignTTL` 为无引用死常量。
- assembly worker 行为变更：RunOnce 中超时策略读取失败/非正数时，原「claim 前返回错误」改为 r.fail 结束任务（045ad4591；如需恢复旧路径需评估租约占住问题）。
- provider：策略模块已接入 assembly（47093e4ae），出站超时逐次从 `provider.policy` 解析；仍无管理员 HTTP 端点。
- 守卫/口径遗留：
  - drama.enabled 的声明已正名为 `KeyDramaEnabled`（键值 `drama.enabled` 不变），`policysettings-key-legacy.txt` 的 `custom drama.enabled` 冻结行同步删除；该 key 现由 G5-PS-KEY-SOURCE 自动发现，不再依赖台账豁免。
  - 新增 `G5-PS-CONSUMER-INDEX`：从 AST 计算 `(策略 key, 消费域)` 边并与 `scripts/arch/policysettings-consumers.txt` 双向校验（新增消费须显式改台账，死账即红）。当前基线 17 条，其中 14 条消费域为 `assembly` —— 反映 B3 迁移未收口时跨包消费仍集中在组合根，该索引现测的是**接线点**而非影响面；`allow_user_s3` 因零消费方仍不出现，需另立「孤儿键」判据才能显式化。
  - PublicAppearance 仍列在 policysettings-consumer-legacy.txt，复核是否保留。
  - G44 只静态识别 mapperFor 内 case '<key>': 形态；access / referral-settings 这类 scope === 特判（admin-capability-ports.ts 约 2401-2438，readAccess/saveAccess、readReferralSettings/saveReferralSettings）不在扫描面，考虑补守卫。
  - 裁定 5 原文「catalog 列为保留键」与实现（目录路径优先、注册真实 key catalog 时回落普通键）不一致，保留实现并订正措辞。
  - G5-PS-KEY-SOURCE 的裸字面量扫描只覆盖已知策略键集合；全新裸键未注册前不会命中（已记录风险）。
  - G5-PS-RUNTIME-FREEZE 是文件级 allowlist；退场已收口（7ce653664 后 allowlist 为空，仅保留文件与头注释），新增引用即红，不得再登记文件。

## 6. P2 — B5 缺口批次（按包派发）

详细清单见 docs/design/gen2/admin-settings-capability-policy-2026-12-14-工作... 见：docs/design/gen2/admin-settings-capability-policy-2026-12-23.md §4 与 docs/build/2026-12-19-admin-settings-gap-landing.md：

- §4.1 GAP-01~09（老项目他域缺口：公告/邮件模板与订阅、payment 等，按包补）。
- §4.2 GAP-10~26 及登记表：其中 GAP-18~21（ecommerce 4 项）已随 B4 退役删除，不再迁；GAP-11（`payment-products`）已接通（后端 `GET /payment/admin/products` + 前端端口/页/去 gap）；其余 12 个对应前端占位。
- §4.3 GAP-30~33：GAP-32（storage-quota 页）已由 B2 落地；其余 third-party/LibTV、AgentScheduler、logicalmodel model-defaults 管理员页待做。
- §4.4 GAP-40~41：welcome 内容/贡献者、inspirations 灵感页（先裁归属）。
- §4.5 GAP-50：重复 route 核对为非缺陷，无需处理。
- 另：payment 前端 adapter 仍有 fallback（admin-capability-ports.ts 约 2325-2350），需复核是未注入还是未接；welcome-page.tsx:21 注释与 creation-route.tsx:63-70 现状不一致待订正。

## 7. B6 文档待回填

- 把 a0bc94c7a、e4f7a315b、c32f24406、a3ac89edb、7febabf14 回填到 docs/design/gen2/admin-settings-capability-policy-2026-12-23.md（§5 B4 行、新 §5.3 策略端点与 provider 策略、§8 关联提交）与 open-decisions-2026-12-23.md（OD-13 的 B4/B5/B6 状态与关联提交）。
- docs/design/gen2/declaration-ledger.md §2：补登 catalog 与各策略键的跨端声明行（唯一真源 / 生成命令 / 陈旧检查+禁手写守卫），并登记 DEBT-DECL-01（CI 执行者缺位）。
- 订正 web/DEPENDENCIES.md:142 的 G44 收口措辞。
- B6 验收标准中的「G12 自检落库口径 / G14 文档债」在本仓 docs/design/gen2 与 docs/build 实读找不到定义，需集成者给出出处或删除该口径。

## 8. 关键文件与命令

- 设计与台账：docs/design/gen2/admin-settings-capability-policy-2026-12-23.md、docs/design/gen2/open-decisions-2026-12-23.md、docs/design/gen2/declaration-ledger.md、web/DEPENDENCIES.md、docs/build/2026-12-19-admin-settings-gap-landing.md。
- 后端 policysettings：capability/policysettings/{api/contract.go,api/keycatalog.go,module.go,policy/policy.go,surface/http/handler.go}。
- 后端能力包策略：capability/{task,identity,assets,provider}/api/policy.go 与 policy/ 子包；storagequota 自带策略。
- 装配：assembly/policy_document_adapter.go、assembly/slice1.go（identitysurface.New :723、assetssurface.New :785、路由 :358/:470）、assembly/workbench.go（provider :211-222、taskhttp :326-332、/admin/tasks :355）、assembly/quota_policy_adapter.go。
- 后端守卫：scripts/arch/rule.go（rules() :79-81）、g5_policysettings.go、g5_subpackage_props_test.go、policysettings-consumer-legacy.txt、policysettings-key-legacy.txt、runtime-policy-allowlist.txt。
- 前端：features/admin/model/configs/registry.ts（45 条配置、groups.ts 7 组）、app/adapters/admin-capability-ports.ts（mapperFor 与 axisPolicySetting 约 :2400-2438）、features/admin/ui/admin-shell.tsx（ConfigBody 分派 :30-76）、scripts/guard.mjs（G43/G44 :1505-1587）、scripts/guard.test.ts、scripts/fixtures/violations/**。
- 验证命令：
  - 后端：cd backend && go test ./...；go build ./...；go run ./scripts/arch --quiet（期望 arch: OK (0 findings, no baseline, no exemptions)）。
  - 前端：cd web && bun run i18n:gen && bun run verify；bun test scripts/guard.test.ts。
  - 涉 SQL/迁移需补 PG live（BASHART_TEST_PG_DSN）；本批策略键复用 policysettings 现有 KV 表，未新增迁移。

## 9. 协作与工具注意

- 共享文件写域纪律：AGENTS.md、docs/**、go.mod、cmd/server/**、assembly/**、守卫脚本与白名单、根配置由集成者或专门 agent 改；子 agent 只 git add 显式列出自己的路径并 commit，提交前 git diff --cached --name-only 核对，严禁 rebase/reset/checkout/restore 还原他人文件。此前 bc5a02517 曾因共享暂存区混入 identity 文件。
- 后台子 agent 工具偶发连续无效调用（run_mcp / run_code）导致失败；派发时提示使用普通读写工具、先查 git status 残留，完成后核对提交与测试再汇报。
- 环境为 Windows PowerShell：Select-String 正则需转义括号，避免在双引号字符串内嵌复杂引号。

## 10. 第二轮：执行点接线与 B5 首批（2026-12-23，工作区改动）

> 六个子 agent 按包并行施工（互不写同一文件），集成者完成 assembly/infra 侧接线、测试同步与文档回填。提交：assets `cd71b1b4d`、task `e0ffed945`、identity `e744aadb4`、payment 后端 `b65c9eeb9`、G44 前端 `5fa6e99d5`、payment 前端 `b928ba76b`。

| 批次 | 内容 | 写域 | 关键事实 |
| --- | --- | --- | --- |
| A1 assets 签名 TTL | 策略驱动的访问 URL 生命周期 | `backend/capability/assets/{access,facade,module}.go` | `SignedURLTTL` 删除；`access.Deps.TTL/ProviderTTL` 改为调用期解析；新增 `Module.ResolveProviderURL`；策略读取失败回落 `api.Default*`（4h）；签名窗口 `ttl/4` 不变 |
| A2 assets 回收站 worker | `ReclaimTrash` + 维护任务 | `assets/{store,deletion,api,module}` + `assembly/maintenance.go` | 候选 `delete_sealed_at <= cutoff` 且未被 deletion job 占用；显式 0 跳过、nil/负数按 30；任务 `assets_reclaim_trash` 1h/5m/租约 6m；失败转 `assets_retry_deletions` |
| A3 task 限额 | `active_task_limit` 执行点 | `backend/capability/task/**` + canvas/workbench 映射 | 检查在幂等 replay 后、计费前；计数排除 `billing_kind='none'`；新错误 `ErrActiveTaskLimitExceeded` → 409；TOCTOU 差异已登记 |
| A4 identity 频控 | 发码与登录 IP 预算 | `backend/capability/identity/**` | `email_code:<peerIP>` 1h、`login_ip:<peerIP>` 10m；api 增 `RequestFingerprint`；`peerIP` 仅 `RemoteAddr`，反代风险已登记；`register_per_hour` 不变 |
| A5 G44 收缩 | 5 个 legacy key 下沉 | `web/src/capabilities/{policysettings,billing}` + `admin-capability-ports.ts` + `guard.mjs` | `mapperFor` 与 5 个 mapper 删除；`POLICY_SHAPE_BY_SCOPE` 查表；两套 legacy 白名单均为空集；wire 形状/字段顺序/CAS 语义零变化 |
| A6 payment 商品读面 | GAP-11 前后端接通 | `backend/capability/payment/**` + `web/src/capabilities/payment/**`、registry、adapter | `GET /payment/admin/products`（page/page_size/active/keyword）；前端列表 + 行内编辑/上下架；时间列无数据来源 → 换 price/stock/status 列 |

**验证证据（集成者复跑）**：
- `cd backend && go build ./...` → 0；`go run ./scripts/arch --quiet` → `arch: OK (0 findings, no baseline, no exemptions)`。
- `cd backend && go test ./assembly/... ./modules/canvas/... -count=1` → 全绿（含维护任务表由 9→11 条的断言同步）。
- 各包窄测：`./capability/assets/...`、`./capability/task/...`、`./capability/identity/...`、`./capability/payment/...` 全绿（子 agent 报告 + 集成复跑）。
- `cd web && bun run i18n:gen && bun run verify` → 1803 tests 全绿；`bun test scripts/guard.test.ts` → 44 pass。
- 集成修正：`assembly/assets_http_test.go` 的「篡改 token」改为翻转 token **中部** 字符（末位 base64 字符可能只承载填充位，翻转后解码字节不变，属测试脆弱假设）。

**仍未接（下一批次）**：
- infra 驱动层四项 → **已在第三轮落地（见 §11）**。
- B5 其余 12 个占位（agent/skills 相关已交外部协作者）；归属裁定建议见 gen2 文档 §4 与本次研究结论，需先出 OD 裁定再派工。
- 守卫补强（G44 的 `scope ===` 特判盲区、G5-PS-KEY-SOURCE 裸键覆盖）与 DEBT-DECL-01 在仓流水线。
- observability / feedback 的前端页（后端面已就绪：`/admin/system/performance{/process}`、`/api/feedback`、`/admin/feedback{/{id}}`）。

## 11. 第三轮：B5 首批三项 + infra 调优接线（2026-12-23，已提交）

> 四个子 agent 按包并行（infra / observability / feedback / 前端 model-defaults），集成者做 assembly 挂载、策略投影接线、迁移落位与测试同步。**提交（按时间序）**：`36e0106b5`（守卫）、`f131f1d76`（infra）、`934d8696f`（observability）、`824507f41`（feedback）、`e22c381e0`（前端 model-defaults）、`ca7307d56`（assembly 接线）、`d6b58509b`（cmd/server 测试同步）、本条文档提交。

| 批次 | 内容 | 写域 | 关键事实 |
| --- | --- | --- | --- |
| G5-PS-CONSUMER-INDEX | 策略 key 的跨包消费关系冻结 | `backend/scripts/arch/{g5_policysettings.go,rule.go,g5_subpackage_props_test.go,policysettings-consumers.txt}`、`backend/modules/drama/api/contract.go` | 从 AST 计算 `(key, 消费域)` 边并与台账双向校验（新增消费须显式改台账，死账即红）；基线 17 条；同时把 `FeatureDramaEnabled` 正名为 `KeyDramaEnabled`（键值不变），删除 `policysettings-key-legacy.txt` 的 `custom drama.enabled` 豁免 |
| infra 调优 | 对象存储驱动上限配置化 | `backend/cmd/server/infra/**` | 新增 `StorageTuning{TransferTimeout, MaxErrorBodyBytes, MaxBufferedUploadBytes}` + `StorageConfig.Tuning`；零值逐位保持原行为；删除死常量 `qiniuDefaultPresignTTL`；未导出构造辅助，`NewXxxStore` 签名不变 |
| observability | 只读系统性能快照能力包 | `backend/capability/observability/**` | 四轴（进程 runtime / DB 池 / Redis INFO / 装配摘要）；端口 `DatabaseProbe`、`RedisProbe`；`GET /admin/system/performance` 与 `.../process`；端口缺席或上游失败 → 503（不返回零值冒充健康）；无 ticker / 无持久化 / 无缓存清理 |
| feedback | 用户反馈能力包 + 迁移 00080 | `backend/capability/feedback/**`、`backend/migrations/{00080_feedback.sql,feedback_migration_test.go,ownership.txt}` | 表 `user_feedback`（附件只存 assets ResourceID + JSON 列，三索引）；用户提交/我的列表、管理列表/状态处理；实现 assets 引用检查，附件未清理前素材删除只进 `Referenced` |
| 前端 model-defaults | 模型默认值管理员页 | `web/src/capabilities/logicalmodel/**`、`web/src/features/admin/**`、`web/src/app/adapters/**`、`web/src/app/routes/**` | 接通既有 `GET/PUT /admin/model-defaults`；逐槽位 CAS 保存与冲突提示；registry 新条目 `/admin/model-defaults`（唯一、无 gap）；i18n 3490 keys；端口面 25 轴 / 136 方法 |
| assembly 接线 | 两张新面挂载 + 策略投影 | `backend/assembly/{feedback.go,observability.go,resource_refs.go,slice1.go}`、`backend/cmd/server/{main.go,infra/resp.go}` | feedback 路由 `/api/feedback`、`/admin/feedback{/}`；性能面 `/admin/system/performance{/process}`；`resourceReferences.attachFeedback`；`resolveStorageTuning` 把 `assets.policy` 投影成 `assembly.StorageTuning` 交给 shell builder（每次建驱动重新解析，改策略无需重启）；`RESPClient.Info` 提供 Redis INFO 文本 |

**已知边界（不阻塞）**：
- feedback 迁移 00080 与 store 的 PG 路径只跑了 SQLite 实库（本机无 `BASHART_TEST_PG_DSN`），需在有 DSN 环境补 PG live。
- observability 的 Redis 轴只在 `BASHART_REDIS_DRIVER=redis` 时有 INFO；`memory` 驱动下汇总端点 503、`/process` 仍可用（刻意 fail-closed）。
- `active_task_limit` 计数与提交非同一事务（TOCTOU）、identity `peerIP` 仅取 `RemoteAddr`（反代共享预算）仍为已登记残余风险。

## 12. 第四轮：不迁项清理 / 双页接通 / 守卫补强（2026-12-23 晚，已提交）

> 三个子 agent 并行（前端清理 / 后端守卫 / 旧站只读研究），前端严格串行（两个前端批次先后施工，避免 registry/i18n 冲突）。**提交**：`faaf00321`（不迁项清理）、`d28db7413`（守卫补强）、`18c4dcace`（性能页 + 反馈收件箱）。

| 批次 | 内容 | 关键事实 |
| --- | --- | --- |
| 不迁项清理 | 删 4 条占位 + 文案 + 固定清单 | `plugins` / `pose-library` / `prompt-templates` / `system-update` 注册表条目、端口轴方法、`unavailable-ports` 回退与 12 个 i18n key 删除；LibTV / inspirations 本就无条目（inspirations 保留功能开关）；gap 12→8，i18n 3490→3478 |
| 守卫补强 A | `G5-PS-KEY-SOURCE` assembly 裸键覆盖 | `psAssemblyStorageLiteralFindings` → `psAssemblyBareKeyFindings`：assembly 任意位置的**已知策略键裸字面量**即红，`storage.*` 保留原台账车道；台账未增行；新增夹具「写错即红 / 加台账回绿」；实测当前仓库 0 违规 |
| 守卫补强 B | `G5-DECL-STALE` 声明陈旧检查 | 新增 `scripts/arch/declaration_stale.go`：6 条后端 Go 陈旧检查 + 2 条前端（`gen-i18n --check`、`guard.test.ts`）；默认 sweep 印 `SKIPPED (--decl runs it)`，`--decl` 真跑；已接入 `check.ps1` / `check.sh` 默认入口；**缺 CI 触发点**（仓库无 workflow，需集成者/运维补 job） |
| 性能页 | 系统性能只读面板 | 删掉占位字段（cpuLimit/memoryLimit/cacheEnabled/queueLimit，后端并不存在）与 disabled `clearCache`；四段展示（进程 / 装配 / DB 池 / Redis）；汇总 503 时回退 `/process` 子集并显式提示后端 wire code，不把失败渲染成零值 |
| 反馈收件箱 | 用户反馈管理员页 | 真实分页 + 状态/类型过滤 + 处置抽屉（改状态 + 管理员备注 + 附件资源 id 只读列表）；`listFeedbacks` 从 audit 轴迁到 feedback 轴并升级为分页签名；gap 8→6，disabled 动作 5→4，i18n 3478→3550 |

**验证证据**：`cd backend && go build ./... && go test ./scripts/arch/... -count=1 && go run ./scripts/arch --quiet` → 全绿 / `arch: OK`；`gofmt` 空。`cd web && bun run verify` → 退出 0（i18n:check + typecheck + `bun test --isolate` 1832 pass + build + guard 1128 文件 + size）；`bun test scripts/guard.test.ts` → 44 pass。注意：**裸 `bun test`（无 `--isolate`）会有既有跨文件状态污染（user-detail 积分用例 52 失败），验收口径以 `bun run verify` 的 `--isolate` 为准**。

**旧站对照结论**（只读研究，证据全部来自老仓源码）：
- 旧站 dev `http://127.0.0.1:3000/admin/` 页面 200 但 `/api/admin/users` 401，**无凭据未登录**，页面级渲染无法证实；如需页面证据，需提供可用管理员账号或改由老仓源码取证。
- 老站 6 组 38 条管理员菜单中，**已接通 28 条**、已裁定不迁 6 条、占位待接 2 类（agent/skills 归外部协作者、ark-private-assets 单独立项）。
- 新增待裁定项 6 条（workbench-tools 写面、feedback 处置能力、缓存清理、provider 策略管理面、`logoFrameEnabled`、三处体验债），已登记在 gen2 文档 §7.1。

**仍未接（下一批次）**：
- CI 触发点：把 `go run ./scripts/arch --decl`（与可选 `--isolated`）挂进流水线；仓库当前无 `.github/`，集成者需按部署平台补 job。
- 6 条待裁定项（见 gen2 §7.1），裁定后按包派工。
- feedback 迁移 00080 与 store 的 PG live 验证（需 `BASHART_TEST_PG_DSN` 环境）。

## 13. 第五轮：provider 策略面 / feedback 处置扩展 / 响应拦截编辑器 / CI（2026-12-23 深夜，已提交）

> 用户裁定：**workbench / drama / ecommerce 三块暂缓**（产品形态待重设计），本轮不派工；CI 采用 **GitHub Actions**。三个子 agent 并行（provider 后端 / feedback 后端 / 前端响应拦截），集成者做挂载、集成测试与流水线。

| 批次 | 内容 | 关键事实 |
| --- | --- | --- |
| provider 策略面 | `provider.policy` 管理员读写 | 新建 `capability/provider/surface/http`：`GET/PUT /provider/admin/policy`、`POST .../reset`；响应形状与 task/identity/assets 一致（`{policy, revision}` / `{policy, expected_revision}`）；403 先于方法判定，400 `provider.invalid_policy`、409 `provider.revision_conflict`、503 未注入；assembly 挂载两行、`providerModule` 零适配器直注 |
| feedback 处置扩展 | 关键字 / 答复 / 删除 | 迁移 `00081_feedback.sql` 加 `reply`（NOT NULL DEFAULT ''）与 `replied_at`（可空，无索引：前导通配 LIKE 用不上 B-tree）；`q` 走 title/content 双 LIKE（`ESCAPE '\'`）；`PATCH` 支持 `reply`（nil 不改 / `""` 清空并清戳）；`DELETE /admin/feedback/{id}` → 204；用户侧新增投影清空 `admin_note`，**不泄露内部备注**（`TestMyFeedbacks_NeverLeaksTheAdminNote`） |
| 响应拦截编辑器 | JSON 文本框 → 规则表 + 预览 | 纯函数 `previewInterception` 与后端 `ApplyInterception` 同序（开关 → 规则数 → 空样本 → trim + 大小写不敏感首条命中）；保存仍走既有策略端点与 `expected_revision`，冲突提示不假成功；路由/id/键未变 |
| CI | GitHub Actions 守卫流水线 | `.github/workflows/guards.yml`：checkout → setup-go(backend/go.mod) → setup-bun → `bun install --frozen-lockfile` → `go build ./...` → `arch --quiet` → `arch --decl` → `bun run verify`；`--decl` 含前端两条检查，故先装 web 依赖 |

**验证证据**：`cd backend && go build ./... && go run ./scripts/arch --quiet` → `arch: OK`；`go test ./capability/provider/... ./capability/feedback/... ./migrations/... -count=1` 全绿；新增 `assembly/provider_policy_http_test.go` 走真实组合根覆盖 403/200/409/404 与 reset 后 revision 递增；`cd web && bun run verify` → 退出 0（i18n 3583 keys × 2、`bun test --isolate` 1846 pass、guard 1132 文件、bundle 守卫通过），`bun test scripts/guard.test.ts` → 44 pass。

**仍未接**：
- feedback 前端尚未消费 `reply` / `q` / `DELETE`（下一前端批次）；`admin_note` 与 `reply` 的展示分层要在 UI 上明确（内部 vs 用户可见）。
- 待裁定：性能缓存清理写面、`appearance.logoFrameEnabled`、登录日志详情抽屉、服务商目录向导。
- workbench / drama / ecommerce 随用户裁定挂起，重设计后另立批次。
- feedback 迁移 00080/00081 的 PG live 仍需 `BASHART_TEST_PG_DSN` 环境补验。

> **剩余待办的唯一入口**：`docs/build/2026-12-24-admin-remaining-todo.md`（R1–R4 待裁定项、T1–T4 可直接派工、§3 挂起清单、§5 派工约束与验收口径、§7 关键事实锚点）。本文只保留已完成批次的事实记录，新的裁定结论请回填该文 §4 后再派工。
