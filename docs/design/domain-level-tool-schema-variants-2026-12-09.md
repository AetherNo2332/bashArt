# 域级 Tool 全集与域下选级：架构裁决落档（2026-12-09）

> **现状校正（2026-12-11）**：本文的裁决（域级 Tool 全集 + 域下选级）仍然有效，但取证坐标已漂移。
> 文中 `backend/internal/app/cloud_agent_tools.go`、`app/agent_tool_catalog.go`、`app/agent_tool_registry.go` 等文件已随 `internal/app` 删除；对应实现现留在 `cmd/server/bootstrap/`（例如 `CloudAgentSupportedToolNames` 在 `cmd/server/bootstrap/cloud_agent_stream.go`、`agent_tool_catalog.go`）。
> 「云端 Agent 在 `internal/app/cloud_agent_*.go`」的定位已失效：Agent 运行时是第三根 `backend/internal/agent/**`。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> 性质：**裁决落档（ADR 性质）**。只记录用户裁决、演进轨迹与只读影响面取证；**不改任何生产代码**，不派发施工。
> 裁决日期：2026-12-09。裁决人：用户（原话要点见下）。
> 取证口径：`codegraph sync` 已执行（索引 5,414 文件 / 91,907 节点 / 322,586 边）；只读 grep / Read 取证，未写源码。
> **取代关系：本文取代 `agent-cloudagent-capability-split-audit-2026-12-07.md` §12.2 的 F1 口径（"平台全集选集 + 编译期配方"）。** 旧 F1 作为历史演进保留，不再作为后续施工合同。
> 关联文档：[能力拆分审计（12-07）](./agent-cloudagent-capability-split-audit-2026-12-07.md) §9 D1/D2、§12.1–12.2、§12.6；[专题 E](./topic-e-agent-third-root-and-cloudagent-plan-2026-12-08.md) §1 F1；[专题 D](./topic-d-business-domain-extraction-and-wiring-2026-12-08.md) §1。

---

## 1. 裁决原文要点与新口径

### 1.1 用户原话（2026-12-09）

> "域级 schema 变体设计上要被允许，平台全集后续不存在，只存在域级别的全集然后域下方的具体事务可以选级——也就是不同的域取代了原本的平台全集。"

### 1.2 新裁决的精确表述

| 维度 | 新口径 |
| --- | --- |
| 全集归属 | **不存在平台级 tool 全集**。每个业务域（如 canvas / drama / platform / ecommerce*）各自持有一份**域级 tool 全集**（含该域的 tool 定义、schema 变体与稳定顺序）。域取代了原本平台全集的位置。 |
| 域级差异 | **允许域包自带 schema 变体**：同一工具名在不同域可有不同的参数 schema / 描述 / 可见性；差异在域包内声明，不再收敛到平台单一目录。 |
| 选级（子集选择） | 域下**具体事务 / 会话 / 技能配方**从**所属域的全集**中选择子集（"选级"），不跨域取工具。选级的粒度、命名与落点由域包定义。 |
| 编译期配方 | 配方从"平台全集选集"改为"**域全集选级**"：配方需带**域归属**（域命名空间 / 域 ID），在同一域全集内按稳定顺序归一；编译输出只引用所属域的全集。 |
| 与 D1 的关系 | 本裁决**重新激活 12-07 §9 D1/D2 被 F1 收敛掉的"域包自带差异"方向**（取消平台级 tool、域包自带顺序 / schema 变体），并以"域级全集 + 域下选级"给出更精确的结构。 |

### 1.3 范围与非范围

- **在范围内**：tool 全集的所有权、schema 变体的归属、配方选级的参照系、缓存键的隔离维度、schema 导出与比对的组织方式、agent 第三目录中工具目录的定位。
- **不在范围内（本次不裁决）**：F2 Go/Pi 边界（维持 12-07 §12.3 不变）；F3/F4 app 清零路径；F5 目录三分的目录命名；具体拆域施工排期；`plan_update` / `finish_run` 等通用工具是否无条件注入的 tuning。
- **本文不改代码**：以下"影响面"是现状取证，"落地建议"是方向性建议。生产改造需另立独立施工批次并经用户授权。

---

## 2. 演进轨迹：12-07 F1 → 12-09 裁决

> 保留历史，不抹掉旧裁决；只标注取代关系。

| 阶段 | 口径 | 状态 |
| --- | --- | --- |
| 12-07 §9 D1/D2（用户当面裁决） | 取消平台级 tool；域包自带全新 tool、顺序、schema 变体；机制/策略分离（能力包提供注册/编译/归一，域包提供 executor + 声明） | 曾被 F1 收敛；**12-09 重新激活并精确化** |
| 12-07 §12.2 F1（23:35 定稿） | 域级差异 = **平台全集选集（编译期配方）**；保留平台级唯一全集与目录顺序；禁止域包自带 schema 变体；缓存键按 system+tools 字节哈希；schema 维持平台级 v31 全集导出 | **已被 12-09 裁决取代**，仅作历史 |
| **12-09 裁决（本文）** | **平台全集不存在；只有域级全集，域下事务从所属域全集选级；允许域级 schema 变体；不同域取代平台全集** | **当前有效口径** |

**为何改**：旧 F1 把"域级差异"压缩为单一平台全集内的选集，域包只能引用平台目录，无法真正携带自己的 schema 变体；新裁决认为不同业务域本身就是不同的全集真相源，"平台全集"这一层是多余的收敛，且与 §9 D1 的原始方向相悖。因此翻转：从"一个平台全集 + N 份配方"改为"N 个域全集 + 每域内选级"。

**取代的精确边界**：12-09 取代的是 **F1 中与 tool 全集所有权、域级差异机制、schema 变体、配方参照系相关的部分**。F1 标题中的"工具编排不分裂"作为**稳定性目标**仍然成立，但其实现手段从"共享平台全集"改为"每域自有全集 + 域内选级"；不得再用旧 F1 禁止域包 schema 变体的措辞指导施工。

---

## 3. 影响面分析（只读取证，现状 → 域级方向）

> 以下"现状"列均附只读证据；"域级方向"是裁决推论，不是已实现事实。标"待核对"处需施工前二次取证。

| # | 平台全集当前落点（现状证据） | 改成域级后的方向（建议，非已实现） |
| --- | --- | --- |
| 1 | **稳定顺序表 / 全集函数**：`backend/internal/app/cloud_agent_tools.go:116-137`（历史路径；现为 `cmd/server/bootstrap/cloud_agent_stream.go`）`CloudAgentSupportedToolNames()`，注释明写"平台支持的工具全集：覆盖每个受支持业务的目录并集"；代表性请求来自 `backend/internal/app/agent_tool_catalog.go:16-29`（历史路径；现为 `cmd/server/bootstrap/agent_tool_catalog.go`）（canvas + drama）。 | 该函数失去"平台全集"语义。方向：按域提供 `SupportedToolNames(domain)` 或从域注册表派生；不再有全局并集顺序表。canvas/drama 之外是否都要建域全集（platform/ecommerce/shortplay）**待核对**（现状 `cloudAgentSchemaArtifactRequests()` 仅覆盖 canvas/drama）。 |
| 2 | **配方归一**：`backend/internal/app/cloud_agent_skill_preset.go:145-164` `cloudAgentOrderDeclaredTools()` 把声明清单按平台全集顺序排序，注释强调"不分裂缓存桶"；调用点 `cloud_agent_main_session_preset.go:135,227`、`cloud_agent_preset_tools.go:64`、`cloud_agent_skill_preset.go:315`。 | 归一参照系从平台全集改为**所属域全集**；配方需带域归属，跨域声明应 fail closed。现有"冻结清单顺序恒等于编译输出顺序"不变量要按域重新证明。 |
| 3 | **运行时注册与冻结**：`backend/internal/app/agent_tool_registry.go:17-28` `agentToolRegistration{order, businesses, platform, schema, readOnlySchema, execute}`；`agent_tool_catalog.go:40-60` `builtinAgentToolRegistry()` 从 `backendToolArtifact().Tools` 建**全局**注册表；`readOnlySchema` 变体接口已存在（`:47-51,165,182-183`）。 | 注册表按域拆分或按域命名空间索引；`readOnlySchema` 从"平台只读变体"升级为"域内 schema 变体"的现成雏形。通用注册/校验逻辑（能力包）与域声明（策略）分离，沿用 §9 D3。 |
| 4 | **缓存键**：`backend/internal/app/cloud_agent_tools.go:78-89` `cloudAgentPromptCacheKeyForRequest()` 对 `{system, tools}` 做 sha256 字节哈希，**不含配方名**；另 `cloudAgentPromptCacheIdentity()`（同文件 `:66-76`）含 policy hash / capabilitySetHash 等。 | 字节哈希算法本身可保留，但必须**按域隔离键空间**（域 ID 进前缀或哈希输入），否则不同域若产生相同 system+tools 字节会串桶；配方名仍不建议进键。 |
| 5 | **离线 schema 制品**：`backend/cmd/export-agent-tool-schema/main.go` → `service.CloudAgentToolSchemaArtifact()`（`backend/internal/service/aliases_agent_tool_catalog.go:10`）→ `app.CloudAgentToolSchemaArtifact()`（`agent_tool_catalog.go:10`）→ `backendToolArtifact()`（`:31-38`）→ `toolkit.CompileAgentToolSchemaArtifact`（`backend/internal/tools/catalog.go`）；产物 `agent/harness/TOOL_SCHEMA.json`（156,522 字节，`schemaVersion: cloud-agent-tools/v31`，本次实测读取）。 | 单一平台制品改为**每域一份制品**（路径 / 版本按域组织，如 `TOOL_SCHEMA.<domain>.json`，具体命名待定）；`cloud-agent-tools/v31` 版本号语义改为域内版本。导出命令需支持 `--domain`。 |
| 6 | **比对守卫的真实落点**：`backend/internal/app/cloud_agent_tool_schema_artifact_test.go:12,26-53` 单测比对制品与运行时超集（`WRITE_TOOL_SCHEMA=1` 重新生成）；本次 grep `.github/workflows/quality.yml` **无** `TOOL_SCHEMA` / `export-agent-tool-schema` 步骤——即 `AGENTS.md` "CI 会比对"表述与代码不一致（此不一致早已记在审计 §7 表格第 2 行）。 | 比对按域组织：每域一个测试 / 每域一份制品；若未来真要进 CI，需先校正文档表述。不要把"CI 比对"当作现状真相使用。 |
| 7 | **tool 目录归属（F5 第三目录）**：审计 §12.4 把"工具目录 / schema"列为 `backend/internal/agent/`（第三总目录）的职责；专题 E §2 方向 A 计划把 `tool` (14) 的通用分发骨架迁入 `internal/agent/`。当前实体仍在 `app` 与 `internal/tools`（`tools/catalog.go`）。 | 域级全集不改变 F5 三分目录：`internal/agent/` 继续持**通用注册 / 编译 / 归一能力**（机制），**域全集与 schema 变体声明归各业务域包**（策略）。需防止把域全集误塞进 `internal/agent/` 而触发 O3 `agent -> business_domain` 红灯（专题 E §1 F5 O3 铁律）。 |

**取证边界**：以上仅覆盖 user 点名的落点与可直接 grep 到的关联点。工具 schema 注入到 provider 原生 `tools` 字段、逐 run 冻结进 `state.Canonical.Tools` / `PiSnapshot.Tools` 的链路见审计 §5.1（原文档证据，本次未逐行复核，标**待核对**）；`agent/src/runner.ts` 侧注册行为同此。

---

## 4. 落地建议（方向性，不改代码，需独立施工批次）

1. **数据结构方向**：引入"域全集"抽象——每域一张声明表（tool name → schema 变体集合 / 稳定顺序 / executor port）。通用注册、schema 编译、顺序归一、上下文装配留在 `internal/agent/` 能力侧；域包只提供声明 + executor（沿用 §9 D3 机制/策略分离）。沿用现有 `readOnlySchema` 变体字段作为多域 schema 变体的最小起点。
2. **配方按域组织**：配方 ID 加域命名空间（如 `<domain>/<recipe>`），编译期只从所属域全集解析；跨域引用 fail closed。`cloudAgentOrderDeclaredTools` 的归一参照系改为域内顺序表，并保留"同集合同顺序"不变量证明。
3. **缓存键按域隔离**：在 `cloud-agent:` 前缀后追加域 ID（或作为哈希输入），保留 system+tools 字节哈希主体；避免域间串桶，同时不把配方名纳入键。
4. **schema 导出与比对按域组织**：`export-agent-tool-schema` 支持 `--domain`，产物每域一份；`cloud_agent_tool_schema_artifact_test.go` 对应的比对测试按域拆分。版本号按域独立演进。若宣称"CI 比对"，先补齐真实 CI 步骤或修正表述。
5. **与 O3 三分目录的关系**：F5 不变——`internal/agent/` 持通用工具目录 / schema 编译机制（第三总目录），业务域包持各自全集与变体声明；`internal/agent/` 继续零 `business_domain` import 豁免。域全集不得放进 `internal/agent/`，否则违反 O3 方向守卫。
6. **施工顺序建议（仅建议）**：先定域全集抽象与域清单 → 再改配方与缓存键 → 再拆制品与比对 → 最后迁移目录。每步需单独验收；不在本批次执行。

---

## 5. 风险与边界

| 风险 | 说明 / 边界 |
| --- | --- |
| tool schema 漂移 | 域级变体增多后，同一 tool 名在多域的 schema 可能不一致；需每域制品 + 每域比对测试，防止"改了域 A 忘域 B"。现有 `cloud_agent_tool_schema_artifact_test.go` 的超集校验思路可按域复用。 |
| 跨域选级冲突 | 必须禁止会话从非所属域全集取工具；域归属应进入配方 ID、缓存键与冻结校验三处，任一处缺失都可能产生越权或串桶。 |
| 与 F2（Go/Pi 边界）的关系 | 本裁决**不动 F2**：Pi 仍持 harness / `compact()` 机制，Go 仍持业务事实、授权计费与 tool executor。域级全集与 schema 变体是 Go 侧所有权问题，不改变 Worker 运行边界。 |
| 与旧 F1 的口径混用 | 文档中残留的"平台全集 / 唯一目录顺序 / 禁止域包 schema 变体"措辞不得再用于施工；三份关联文档已标注取代关系，其他文档由主 agent 并行处理。 |
| 现状覆盖面不足 | `cloudAgentSchemaArtifactRequests()` 当前仅 canvas + drama；platform / ecommerce / shortplay 是否都建域全集**待核对**，不可臆断。 |
| 施工授权 | **本文是裁决落档，不是施工授权**。生产代码改造（`cloud_agent_skill_preset.go`、`tools/*`、`agent/harness/TOOL_SCHEMA.json`、`export-agent-tool-schema` 等）是后续独立施工批次，需单独排期与验收。 |

---

## 6. 一句话结论

**平台全集作废，改为"每业务域一份 tool 全集、域下事务按域选级、允许域级 schema 变体"；通用机制留 `internal/agent/`，域全集与变体声明归域包，F2/F3/F4/F5 不变；本文只落档裁决，施工另立批次。**
