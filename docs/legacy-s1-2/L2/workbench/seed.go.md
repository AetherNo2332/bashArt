# `seed.go`

> 域：workbench · 角色：内置工具/预设目录种子（embed JSON→确定性 ID→只插缺失） · 迁移判断：保留并重写 · 代码量：约 163 行

## 1. 角色（承担什么）

在启动时把 `seed/catalog.json` 的内置工具与提示词预设写入数据库：`EnsureBuiltinCatalog` 在一个事务内用 `CreateWorkbenchToolIfMissing` / `CreateWorkbenchPresetIfMissing` 只补缺失记录，不覆盖管理员编辑；`builtinCatalog` 从 seed 条目生成工具/预设模型（确定性 UUIDv5、3 个提示词变体、输入槽位与 guide）（`backend/internal/workbench/seed.go:16-140`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 内嵌资源：`//go:embed seed/catalog.json`（`:19-20`）；`builtinToolSeed` 字段 `key/kind/categoryId/name/focus/inputOne/inputTwo`（`:22-30`）。
- ✅ `EnsureBuiltinCatalog`：`builtinCatalog()` 解析/校验失败→错误；否则 `repo.Transaction` 中逐个 `CreateWorkbenchToolIfMissing`、`CreateWorkbenchPresetIfMissing`，失败即返回并回滚（`:34-52`）。«只补缺失» 由测试 `TestEnsureBuiltinCatalogIsRepeatableAndPreservesAdminState` 钉住（管理员改过的 name/enabled/version 不变、重复 seed 数量不变）。
- ✅ `builtinCatalog`：entries 为空→`"empty catalog"`；每个 entry 要求 `Key` 非空且不重复、`Focus` 与 `InputOne` trim 后非空（`:66-70`）；`SortOrder=1000+index*10`、`Enabled=true`、`Description=Focus+"。具体画幅、时长与参考素材支持以所选模型能力为准，生成细节需人工验收。"`（`:75-79`）。
- ✅ 确定性 ID：`builtinCatalogID(key)=uuid.NewSHA1(uuid.NameSpaceURL, "yingce/workbench/"+key)`；工具 key=`tool/<entry.Key>`，预设 key=`preset/<entry.Key>/<variant.key>`（`:83,91-93,99-101`）。显示文本与排序不是记录身份，key 稳定即可重跑。
- ✅ 工具 capability：`supportedModes=[kind]`、`searchKeywords=[name,categoryId,focus]`、`surfaces=["workbench"]`、`recommended = index<12 || key=="product-hero-motion"`、`recommendationOrder=index+1`、`inputContract`（`:119-123`）。
- ✅ 槽位：按 `InputOne/InputTwo` 生成；文本输入名（`builtinTextInput` 名单：`剧本/分镜文字、镜头描述、剧本片段、分镜脚本、角色/音色说明`）不建上传槽；第一个图片/视频输入→`key="reference-main", minCount=1, required=true`；第二个→`key="reference-support", minCount=0`；`maxCount=4`；名称含 `"视频"`→mediaType=video，否则 image；`ResourceKind="asset"`（`:103-118,142-149`）。
- ✅ guide：`inputHint = InputOne [+ "；可补充"+InputTwo] + "。" + Focus`；`lines` 三条固定准备/生成/验收文案（`:127-138`）。
- ✅ 预设：每个工具 3 个变体；视频：`standard/emotion/continuity`（order 0/1/2）；图片：`standard/composition/detail`（order 0/1/2）；名称/摘要/提示词按固定模板（`:151-174`）。测试 `TestEnsureBuiltinCatalogPublishesImageAndVideoPresets` 断言 image/video 均有工具且每个公开工具 3 个 enabled preset。
- 🛠️ seed 数据（`seed/catalog.json`，不在 .go L2 范围但被本文件 embed）大量工具 `categoryId:"ecommerce"`（`:3-93` 等），与 `catalog.go:142` 的 `ecommerce` 分类一致；绿地必须清除 ecommerce 分类并重定 seed（❓映射规则见 L1 §8）。`recommended` 的 `product-hero-motion` 是硬编码历史 key（`:121`），与“产品/电商”语境绑定。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/prepare.go:33` 启动时 `workbench.New(repo,nil,nil).EnsureBuiltinCatalog()`；`seed_test.go`。
- 下游：`seed/catalog.json`（embed）、`repository.Repository.Transaction/CreateWorkbenchToolIfMissing/CreateWorkbenchPresetIfMissing`、`model.WorkbenchTool/Preset`、`normalizeTool/normalizePreset`（service.go）、`uuid.NewSHA1`。
- 跨域边：`cmd/server 启动 → workbench seed → workbench_tools/workbench_presets 表`；无跨业务域数据依赖。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：只插缺失、不覆写管理员编辑/版本/启用态；一个事务内 seed；确定性 UUIDv5 让重复启动幂等；seed 缺 key/重复 key 直接失败；所有显示配置内置同源。
- 病灶：① seed 数据含大量 `ecommerce` 分类与英文 key（如 `product-*`），退役域残留；② `recommended` 规则硬编码 `index<12` 与特定 key，阈值/例外藏在 Go 代码；③ 通过 `repository.Repository` 直接事务写，且 `EnsureBuiltinCatalog` 是 `Service` 方法（`New(repo,nil,nil,...)` 空依赖也能调）——启动 seed 与领域服务耦合；④ `builtinCatalog` 在每次 seed 用 `time.Now()` 生成 `CreatedAt/UpdatedAt`（`:65,84,92`），无固定时钟测试困难且对已有记录虽不更新但新插入时间随启动漂移；⑤ 预设文案模板硬编码在 Go 而非 seed JSON，运营改文案需改代码。

## 5. 绿地重写落点（What if rewriting）

- 落点：`modules/workbench/catalog`（seed 生成/校验纯逻辑）+ `modules/workbench/store`（`SeedIfMissing` 事务 SQL）+ 启动装配（`assembly/workbench.go` 或 `cmd/server` 启动调用）；seed 资产放 `migrations/` 之外的数据文件但需与分类 schema 同源校验。
- 保留：仅补缺失、不覆写、幂等、确定性 ID（但需先定 key 迁移策略）、3 个预设、槽位规则、事务原子性。
- 必须改变：重定分类与 seed（去 `ecommerce`，处理 `product-hero-motion` 等 key/推荐阈值）；时钟注入；seed 逻辑与目录 CRUD 拆开（不靠 `Service` 空依赖实例）；模板文案/yaml 化（可选）；用 `store` 端口不直接 `repository`。
- 最小测试：首次 seed 生成 image/video 工具+每工具 3 preset；二次 seed 数量不变且管理员修改保留；缺 key/重复 key/空 Focus 拒绝；UUID 稳定性；分类全部在新白名单内（无 ecommerce）；推荐序规则表驱动；seed 失败整事务回滚。

## 6. 证据

- `backend/internal/workbench/seed.go:19-52` — embed 与 EnsureBuiltinCatalog。
- `backend/internal/workbench/seed.go:54-101` — 校验、排序、确定性 ID。
- `backend/internal/workbench/seed.go:103-174` — 槽位/guide/预设变体。
- `backend/internal/workbench/seed_test.go` — 2 个测试（发布与幂等保留管理态）。
- `backend/cmd/server/bootstrap/prepare.go:33` — 启动调用。
- `backend/internal/workbench/seed/catalog.json:3-93` — `categoryId:"ecommerce"` 的 seed 行（历史残留）。
