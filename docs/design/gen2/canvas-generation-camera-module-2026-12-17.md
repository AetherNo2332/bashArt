# 生成用相机（Camera Control）模块边界设计（2026-12-17）

> 状态：设计记录（未施工；依赖 generation 接入与后端 node 声明字段扩展）。
> 关联：`docs/build/recon/2026-12-15-node-chrome/B-node-chrome.md`（相机工具面板 D-B02/D-B03）、`docs/design/gen2/canvas-interaction-frame-and-scene-window-2026-12-16.md` §10（与视口相机分开）、`AGENTS.md` §7.12（前端域解耦）。

## 1. 老项目事实（只读核对）

| 事项 | 老实现 | 证据 |
| --- | --- | --- |
| 选择器入口 | 节点 composer 底栏按钮 `CanvasCameraControlPopover` → 模态 `CanvasNodeCameraPanel`；另有批量生成设置弹窗内的 compact 入口 | `open-ai-canvas/web/src/components/canvas/canvas-camera-control-popover.tsx:17-52`、`canvas-node-prompt-panel.tsx:594`、`batch-generation-settings-dialog.tsx:72` |
| 持久化位置 | 节点 `metadata.cameraControl`（**不是** prompt 文本的一部分）：`{ enabled, camera, lens, focalLength, aperture }` | `web/src/types/canvas.ts:680-681`、`canvas-node-camera-dialog.tsx:295` |
| 选项目录 | 相机 9 款 + 镜头 10 款 + 焦距 11 档 + 光圈 10 档，均为静态目录，每项带英文 `profilePrompt` | `web/src/lib/canvas/camera-prompt-library.ts:42-237,282-283` |
| 片段生成 | `buildCameraPrompt(input)` 套 `CAMERA_PROMPT_TEMPLATE`（6 段英文，声明“camera direction, NOT objects to add”），未知枚举抛错 | `camera-prompt-library.ts:312-375` |
| 注入位置 | **追加在用户 prompt 之后（末尾）**，用 `\n` 连接；仅 `mode === 'image'` 且 `cameraControl.enabled === true` 时生效 | `web/src/lib/canvas/canvas-generation-input-prompt.ts:6-12`（`result += \`\n${buildCameraPrompt(...)}\``） |
| 是否改写存储的 prompt | **否**。只改“本次生成输入的有效 prompt”，节点 prompt 字段原样保留；因此关掉/换一套相机配置不会叠加重复片段 | `canvas-generation-input-prompt.ts:6-12` |

结论：老项目是**末尾追加**（不是最前），而且追加发生在生成输入装配阶段，不是把文本写回节点 prompt。

## 2. 新架构定位（按 2026-12-17 裁决）

- **外部独立模块**：相机目录、提示词模板/构建、选择器 UI、文案与校验归独立的相机模块（generation/camera 侧），不放进 `features/canvas` 内核、不碰视口通道/store/帧调度。
- **只经 node 字段进入画布**：对画布而言相机选项就是 node setting 字段，与 generation 的 `model` / `ratio` / `size` 同性质：
  - 声明在后端 `modules/canvas/node/node.go` 的唯一字段表里（`domain = setting`）；
  - `writers` 暂定 `[user, program]`，**不含 `agent`**（暂不进 agent 操作面；以后要放开只改声明一行，不在写核加分支）；
  - 选择结果经 `onCommitField` / `commands` 写节点字段，走 `Write.Apply` 正常落库与冲突语义，进撤销/历史，跨设备还原。
- **不进 agent 操作面**：初始 `readers` / `writers` 均不含 `agent`；后续若要给 agent 读/写，只改声明表。
- **不进入视口/交互通道**：与 `viewport-controller`、本机偏好模块（`model/viewport-preference.ts`）无关。

## 3. 字段形状（已定：方案 A · 拆成声明字段）

旧形状 `{ enabled, camera, lens, focalLength, aperture }` 在新声明体系下拆成独立声明字段，由写核按声明静态校验枚举：

- `camera`（enum：9 个机身 id，`control: select` 或由自定义浮层消费）
- `lens`（enum：10 个镜头 id）
- `focalLength`（enum 或 number：11 档）
- `aperture`（enum 或 number：10 档）
- `cameraEnabled`（bool，默认 false；字段 key 待定）

约束：

- 默认值、候选、读写面全部在后端 `modules/canvas/node/node.go` 声明表；前端 `node-declarations.json` 生成物自动带出，**不在前端再写一份目录/枚举**；相机模块只保留展示元信息（英文 `profilePrompt` 模板、图片资源、分组/标签文案）。
- 写核遇到声明外的枚举值直接拒绝，不再依赖前端 `buildCameraPrompt` 抛错兜底。
- 声明派生的普通设置表单会显示这组字段；老式紧凑浮层/模态由相机模块 UI 实现，经装配层 slot 注入节点面板底栏 `data-footer-camera` 位置，复用字段值与 `onCommitField`。
- 字段名与候选 id 的镜像校验沿用声明生成链（改 Go 声明 → 重生成 `node-declarations.json` → 守卫 declaration-mirror 校验）。

## 4. 提示词注入（与老项目对齐）

通用方案见 `node-prompt-fragment-contributor-pattern-2026-12-17.md`（外部附加模块 → node 有效 prompt 的标准贡献模式）。相机模块是第一例。

- 相机选项持久在节点字段里；**不把片段常驻写进 `prompt` 字段**。
- 生成输入装配（generation 侧提交前）读取节点字段：`enabled && camera && lens && focalLength && aperture` 均有效时，计算
  `effectivePrompt = node.prompt + "\n" + cameraModule.buildCameraPrompt(fields)`（**末尾追加**）；老项目仅图片模式生效，视频是否启用待产品确认。
- 若产品坚持“选中即把片段 append 进 node prompt 文本”，必须按相机字段重新生成并**替换旧片段**（不能重复追加），否则切换/关闭会叠加；且 prompt 字段会被改写进文档历史，语义上把“生成参数”降级成了“文本内容”，不推荐。
- 目录/模板属相机模块自有的静态契约：未知 id 必须显式报错（沿用老 `buildCameraPrompt` 抛错口径），不静默退回首项。

## 5. 前后端挂载面

- 后端：字段声明在 `modules/canvas/node/node.go`；提示词构建若在服务端提交/生成侧消费，则相机模板/目录归 generation 侧或独立包，不复制到 canvas；若在前端提交前拼 prompt，则前端相机模块提供纯函数 `buildCameraPrompt`，由装配层注入生成提交端口。
- 前端：
  - 相机模块自持 catalog、prompt builder、校验、文案、选择器 UI；
  - 画布 `ui/node-panel-footer.tsx` 的 `data-footer-camera` 作为挂载点，通过装配层注入的 **slot 端口 / ReactNode** 挂相机选择器（跨域不直接 import 兄弟 feature 的 `ui/`，遵守 G16 与 §7.12；canvas 只传 `nodeId`、字段值读取与 `onCommitField` 回调）；
  - 相机字段未在声明中出现前保持当前 disabled 占位，不画假控件（D-B02/D-B03）。

## 6. 明确不做

- 不把相机配置放进画布 store 的本地投影/UI 切片（它是节点文档字段，不是本地投影）。
- 不与视口相机本机偏好共用模块或存储键。
- 不在本阶段把相机字段开放给 `agent` 读写面。
- 不在没有声明字段与目录合同前先画选择器 UI / 搬 `public/camera-controls` 资源。