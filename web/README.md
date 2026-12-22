# bashcanvas · web（前端单仓）

画布工作台前端。**本轮只做前端内核**：后端由外部协作者独立编写，本仓库不建 Go 骨架、不假设后端已实现。

设计口径在 `../docs/gen2/`（只读，由集成者维护），施工摘要见 `../AGENTS.md`。

## 运行

```bash
bun install
bun run dev        # http://localhost:5273
bun run verify     # i18n:check → typecheck → test → build → guard → size
```

| 脚本 | 作用 |
| --- | --- |
| `dev` / `build` / `preview` | Vite（build 前先 `tsc --noEmit`） |
| `typecheck` | TS strict，无 emit |
| `test` | `bun test --isolate`，窄单测（model / api / fake / i18n / 守卫自测）；每文件独立全局与模块注册表，`mock.module` / happy-dom / i18n 单例不跨文件泄漏 |
| `guard` / `lint` | 架构守卫，零 baseline；**规则清单的唯一真源是 `scripts/guard.mjs` 的 `HARD_RULES` / `ADVISORY_RULES`**（本 README 不复制规则 id 清单；`node scripts/guard.mjs --list-rules` 可打印注册表） |
| `i18n:gen` / `i18n:check` | 文案注册表 codegen / 一致性校验 |
| `size` | **结构**体检（`scripts/bundle-guard.mjs`）：B1 业务模块归属 / B2 vendor 纯净 / B3 入口轻壳。**只查结构不查体积数字**，数值仅体检不判红（脚本自述见 `scripts/bundle-guard.mjs:3`）。`size-baseline.json` 记录 gzip 数值，但**当前没有任何脚本消费它**；本工作树也没有 `scripts/size-baseline.mjs` |

后端开关：默认 `DEV` 使用内存 fake；`VITE_CANVAS_BACKEND=http` 走真实 HTTP，`VITE_API_BASE` 改前缀。

## 目录与纪律

```text
src/
├── app/            装配层（路由、providers、页面、dev fake）——唯一认识全世界
├── features/canvas/ 业务域：ui / hooks / model / api / messages / index.ts
├── services/       唯一 wire 合同与 IO：api/http.ts、api/canvas.ts、storage/*
├── shared/ui/      无业务语义的 UI 原子
├── i18n/           唯一语言内核 + 生成注册表
└── main.tsx        启动 gate
scripts/            guard.mjs、bundle-guard.mjs、gen-i18n.mjs、design-tokens.mjs、first-screen-policy.mjs、visibility-guard.mjs、i18n-drift.mjs、fixtures/、守卫自测
```

- **唯一适配面**：`features/canvas/{ui,hooks,model,messages}` 不认识 wire；`services/api/canvas.ts` 是 wire 合同，`features/canvas/api/http-transport.ts` 是 wire↔model 映射。后端字段名 / 端点 / `reason` 枚举变化只改这两处。
- **真源**：规范化节点表 + 画布级 `revision`。字段 key 一律扁平（`content` / `x` / `ratio`），`fields` / `settings` / `runtime` 只是按 Domain 的摆放位置。
- **写形状唯一**：一次意图一条 `Command`（`surface/opId/baseRevision/creates/deletes/fieldWrites/slots`），重试复用同一 `opId`。
- **权威分离**：回执 `changes` 只是 ACK；订阅事件才是安装权威。冲突分 `superseded`（LWW 已覆盖）与 `blocked`（结构不变量），各自三动作 + 二次确认 + flight ref。
- **视觉边是投影**：只进 localforage（按账号 scope），失败不影响主链路，不入库。
- **i18n**：单一内核，zh-CN 为源语言（非 fallback），缺 key 显示 key 字符串；切语言不 reload。

新增目录 / 跨层 import 前先看 `scripts/guard.mjs` 与 `AGENTS.md` §7。

## 已验证 / 未验证

已验证（可复跑）：`bun run verify` 六项全绿——i18n 注册表比对（186 keys × 2 locales）、类型检查、96 个窄单测、生产构建、守卫（规则清单见 `scripts/guard.mjs` 的 `HARD_RULES`；真实源码 0 违规 + 违规夹具逐条报红）、结构体检（`scripts/bundle-guard.mjs` B1/B2/B3；体积数值只进报告不判红）。开发链路：建 text 节点 → 编辑 → 提交 → fake 生成事件 → 订阅安装 → 清草稿；同 `opId` 重放返回原回执且不发事件；`baseVersion` 落后返回 `superseded` 且写入仍生效；写已删节点 `entity_deleted`；写运行域字段 `invalid_command`。P1 设计系统与外壳：`light` / `dark` / `system` 三档切换只改 `<html class="dark">` + `color-scheme`，不 reload、不重建子树（有挂载计数用例）；首屏 paint 前由 `index.html` 内联脚本定档防闪烁；两套 token 齐备、硬编码色值、主题状态单一实现各有独立守卫（规则 id 见 `scripts/guard.mjs` 的 `HARD_RULES`）。

P2–P5 画布交互批次（真实渲染取证，脚本 `web/.tmp-shots/capture.mjs` 用本机 Edge 无头 + CDP 驱动真实指针/键盘事件，产物在 `web/.tmp-shots/*.png` 与 `report.json`）：三处创建入口（右键菜单 / 双击空白 / dock 添加菜单 + 左面板）各建出真实节点并自动选中（340×240 文本、720×405 图片壳）；双击节点开浮动面板（352×534，读到"节点设置/内容/位置与尺寸"），`Esc` 关闭；拖标题栏位移 160/110 px 且落一条命令；滚轮 73% ↔ 137%（0.05–2 夹取、以指针为锚），`Mod+2` 适配回 100%；点选后 `Delete` 删节点（3 → 2）；主题 `dark → light` 不 reload、缩放与节点数保持、`localStorage` 记 `light`；小地图与缩放控件随主题重绘。

未验证 / 未做：

- **fake 不是后端实现**。它只证明接线形状与内核不变量；真实后端合同（字段名、端点、`reason` 枚举、SSE 帧是否带 `revision`）尚未对齐，`http-transport` 与 `services/api/canvas.ts` 里的是本内核假设。
- 触控双指 pinch / 触控板横向平移、缩放精度滑杆（旧项目 range 5–200）、小地图双指、连线拖拽均未实现；右键菜单未做视口内 clamp（贴边会溢出）。
- 图片节点是壳：不渲染 `<img>`、不接资产层与提交链路，生成按钮 disabled。
- 无 E2E 测试链路（项目纪律禁止以自动化链路当证据）；本批截图与交互结论来自无头浏览器的手工脚本，**手感（吸附跟手度、甩动、触控）未做人工验收**。
- fake 内存态刷新即丢，未落 localforage。
- 编辑期能力水位提示（按引用 kind 标注不支持）属 S6，未做。