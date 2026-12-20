# Higgsfield CLI 用法指南

> 复核日期：2026-12-20 · 证据来源：本机实跑 `higgsfield --help` 系列命令与只读查询（非公开文档转述）。
> 本机安装版本 `1.2.2 (53301ead…)`，build `2026-10-16T23:42:35Z`。命令与输出随版本可能变化，以 `higgsfield <cmd> --help` 为准。

## 0. 当前环境状态（本机已就绪）

| 项 | 值 |
|---|---|
| CLI | `@higgsfield/cli` v1.2.2，命令名 `higgsfield` / `higgs` / `hf` |
| 授权 | OAuth 2.0 PKCE 完成，token 落 `~/.config/higgsfield/credentials.json` |
| 账户 | `yyf1482540427@gmail.com` — free plan，**10 credits** |
| Workspace | `Private`（已 set，`ab44160f-ac7b-47c6-842b-a47db1863662`） |
| 模型目录 | 160 条：image 53 / video 52 / 3d 39 / audio 12 / data 3 / text 1 |
| Skills | 9 个，装在 `~/.workbuddy/skills/` 及 `~/.claude` / `~/.codex` / `~/.agents` / `~/.trae` 等 |
| 端到端 | `higgsfield generate cost z_image --prompt test` = 0.15 credits（只读报价，未扣费） |

---

## 1. 安装与认证

### 1.1 安装（本机的绕坑路径）

标准命令是 `npm i -g @higgsfield/cli`，但其 postinstall 脚本**硬编码直连 `github.com` releases** 下载 `hf.exe`，本机直连必然 `ECONNRESET`。绕法：

1. `npm pack @higgsfield/cli` 从镜像拿包，读 `install.js` 与 `checksums.json` 确认下载目标与官方 SHA-256。
2. 用 GitHub API 拿 release asset 的签名直链（`release-assets.githubusercontent.com`），切 8 段并行 `curl -r` 下载合并，**SHA-256 与官方校验值比对一致**再使用。
3. `npm i -g @higgsfield/cli --ignore-scripts` 只装 JS 壳，手动把校验过的 `hf.exe` + `install.json` 放进 `F:/npm/node_modules/@higgsfield/cli/vendor/`。

> 全程不执行任何未校验的二进制。npm 全局 prefix 在本机为 `F:\npm`。

### 1.2 认证

```bash
higgsfield auth login     # 起本地回调 127.0.0.1:8765 + 浏览器 PKCE 授权
higgsfield auth token     # 打印当前 token（验证是否落地）
higgsfield auth status    # （如版本支持）查看登录状态
higgsfield auth logout    # 删除本地 token
```

浏览器已登录 ≠ CLI 已授权：`auth login` 会打开授权页，需在页面点确认让回调打到 `localhost:8765`，token 才会落到 `~/.config/higgsfield/credentials.json`。

### 1.3 Workspace 与账户

```bash
higgsfield workspace list            # alias: ws list
higgsfield workspace set <id>        # 选定计费 workspace
higgsfield workspace status          # 当前 workspace + 套餐 + credits
higgsfield workspace unset           # 清回 private 上下文

higgsfield account status            # alias: acc status — 邮箱/套餐/余额
higgsfield account transactions --size 50   # 最近扣费流水
```

多 workspace 时，生成请求按当前选中的 workspace 计费。`project` 子命令另有 `--workspace <id>` 单次覆盖参数。

---

## 2. 命令树全貌

| 命令组 | 用途 | 关键子命令 |
|---|---|---|
| `auth` | 登录/登出/token | login / logout / token |
| `workspace` (`ws`) | 计费 workspace | list / set / status / unset |
| `account` (`acc`) | 余额与流水 | status / transactions |
| `model` | 模型目录与参数 | list / get |
| `generate` (`gen`) | 核心生成 | create / cost / get / list / wait / workflow |
| `workflow` | 多步工作流目录 | list / get |
| `preset` | 生成预设 | list / resolve |
| `upload` | 上传媒体/文档 | create / list |
| `project` | 项目/文件夹/资产 | list / get / create / update / assets / folders / archive / unarchive / delete / publication |
| `soul-id` | Soul 角色训练 | create / get / list / wait |
| `voices` | TTS / 变声音色目录 | list / get |
| `marketing-studio` (`ms`) | 营销素材域 | avatars / products / hooks / brand-kits / ad-formats / ad-references / dtc-ads / settings / webproducts |
| `marketplace-cards` (`cards`) | 电商主图/A+ 模块 | create |
| `product-photoshoot` | 品牌产品图 | create |
| `website` | 全栈网站构建与部署 | create / list / deploy / status / repo-access / db / secrets / rename / publish / categories / contest |
| `version` | 构建信息 | — |
| `help` | 命令帮助 | — |

全局 flag：`--json`（输出原始 JSON，脚本化用）、`--no-color`、`-v/--version`。所有命令都支持 `higgsfield <cmd> --help`。

---

## 3. 核心生成工作流

标准链路：**查模型 → 看参数 → 报价 → 生成 → （可选）轮询 → 取结果**。

```bash
# 1) 找模型 / 工作流
higgsfield model list --image                  # 只看 image；也支持 --video/--audio/--text
higgsfield model get nano_banana_2             # 看某模型参数、默认值、约束

# 2) 报价（只读，不扣费）
higgsfield generate cost nano_banana_2 --prompt "cinematic product photo"

# 3) 生成（会扣费）
higgsfield generate create nano_banana_2 --prompt "cinematic product photo" --wait

# 4) 不阻塞时：拿 job_id 后单独轮询
higgsfield generate create seedance_2_0 --prompt "slow push-in" --image ./first.png
higgsfield generate wait <job_id> --timeout 20m --interval 5s
higgsfield generate get  <job_id> --json        # 结果 URL 在返回体里
higgsfield generate list --video --size 50      # 历史任务
```

### 3.1 `generate create` 要点

```text
higgsfield generate create <job_type> [--param value]... [flags]
```

- **参数一律 `--name value`**，具体接受哪些参数用 `higgsfield model get <job_type>` 查，不要猜。
- **媒体参数**：`--image-references` / `--video-references` / `--audio-references` / `--start-image` / `--end-image`；短别名 `--image` / `--video` / `--audio`。
  - 值可以是 **upload id / job id（UUID）**，也可以是**本地文件路径——路径会自动上传**。
  - 重复传参表示多个引用，如 `--image ./a.png --image ./b.png`。
- `--wait` 阻塞直到任务完成并打印结果 URL；配套 `--wait-timeout`（默认示例 20m）、`--wait-interval`（示例 5s）。这两个 flag 不在静态 help 的 Flags 段列出，属于按 job_type 动态注册，直接用即可。

**真实参数样例**（`model get nano_banana_2`，注意它解析到 `nano_banana_pro`）：

| PARAM | TYPE | DEFAULT | REQUIRED | CLI |
|---|---|---|---|---|
| aspect_ratio | `1:1,3:2,2:3,4:3,3:4,4:5,5:4,9:16,16:9,21:9` | `1:1` | | |
| image_references | array | — | | 重复的 `--image-references` / `--image` |
| prompt | string | — | yes | |
| resolution | `1k,2k,4k` | `2k` | | |

约束：prompt 非空或至少一个 image reference；最多 14 张 image reference。

### 3.2 报价 `generate cost`

参数与 `create` 一致（本地路径同样自动上传），可给模型也可给 workflow：

```bash
higgsfield generate cost nano_banana_2 --prompt "studio product photo"
higgsfield generate cost workflow reframe --duration 7.1 --resolution 1080p
```

### 3.3 Workflow（多步工作流）

```bash
higgsfield workflow list                       # 目录（本机 22 个，image 9 / video 13）
higgsfield workflow get reframe --json         # 看参数与成本参数

higgsfield generate workflow reframe --video ./source.mp4 --aspect-ratio 9:16 --resolution 720p --wait
higgsfield generate workflow draw_to_video --video ./source.mp4 --sketch ./frame.png --prompt "make the jacket red" --wait
```

本机 workflow 目录（节选）：`cinematic_studio_*` 系列、`image_decompose`、`marketing_studio_*`、`soul_cinema_studio`、`draw_to_video`、`kling3_0_motion_control`、`reframe`、`dubbing`、`voice_change` 等。

### 3.4 Preset（预设）

预设是可直接 resolve 成生成输入的风格模板，避免手写一长串参数：

```bash
higgsfield preset list video-explainer                       # 本机 19 个风格
higgsfield preset list marketing-studio-v2 --type hypermotion
higgsfield preset list soul-v2 --query exposure
higgsfield preset resolve video-explainer <preset_id>        # 展开为 generation input
```

`video-explainer` 本机 preset 示例：Editorial Motion Graphics / Stickman Cartoon / Watercolor Chronicle / Paper Diorama / Pixel Art / Low Poly / Claymotion 等。

---

## 4. 资产与上下文

### 4.1 `upload` — 上传并拿稳定 ID

```bash
higgsfield upload create ./input.png
higgsfield upload create ./brief.pdf          # 文档也能传
higgsfield upload list --image
higgsfield upload list --video --size 50
```

把本地文件上传拿到的 upload id 传进 `--image` 等参数，可避免每次生成重复上传；`generate create` 传本地路径时内部也是走这条自动上传。

### 4.2 `project` — 项目/文件夹/资产

```bash
higgsfield project list
higgsfield project get <id>
higgsfield project create ...
higgsfield project assets <id>               # 项目资产
higgsfield project folders <id>              # 文件夹
higgsfield project update / archive / unarchive / delete <id>
higgsfield project publication ...           # 社区发布（用当前 Cinema 状态）
```

`project` 带 `--workspace <id>` 单次覆盖参数。删除需显式确认。

### 4.3 `soul-id` — 角色一致性

```bash
higgsfield soul-id create --name Alice --soul-2 \
  --image ./a1.png --image ./a2.jpg --image ./a3.png --image ./a4.jpg --image ./a5.png
higgsfield soul-id create --name Alice --soul-cinematic --image <upload_id> --image ./a2.jpg
higgsfield soul-id list
higgsfield soul-id get <soul_id>
higgsfield soul-id wait <soul_id>             # 轮询训练完成
```

用多张角度图训练自定义角色引用，后续生成可复用，保持角色一致性。

### 4.4 `voices` — 音色目录

```bash
higgsfield voices list
higgsfield voices get <voice_id>
```

音色 id 用作 TTS / 变声的 `--voice-id`，其 Voice Type（`preset` 内置 / `element` 克隆）用作 `--voice-type`。

---

## 5. 高级/垂直命令组

| 命令组 | 说明 | 示例 |
|---|---|---|
| `marketing-studio` (`ms`) | 营销素材域：头像、产品、hook、品牌套件、广告格式、DTC 广告、web 产品 | `hf marketing-studio products create --title "Sneaker" --image <upload_id>`；`hf ms webproducts fetch --url https://example.com --wait` |
| `marketplace-cards` | 后端做 prompt 增强（参考图/模板私有），返回 `nano_banana_2` 参数再生成主图/副图/A+ 模块 | `hf marketplace-cards create --scope product-images --prompt "sparkling lemonade can" --image can.png` |
| `product-photoshoot` | 提交高层意图 + mode，后端拼结构化 prompt 生成品牌图 | `higgsfield product-photoshoot create --mode lifestyle_scene --prompt "bottle for IG" --image bottle.jpg --count 3` |
| `website` | 建站 + git repo 访问 + 部署 + 只读数据库 + secrets 管理 | `hf website create`；`hf website deploy <id>`；`hf website status`；`hf website db ...`；`hf website secrets ...` |

这些命令组的共同点：**把多步/领域知识封装在后端**（prompt 模板、参考图、品牌规则不暴露给调用方），CLI 只提交高层意图——这正是"技能 ≠ 一长串裸参数"的供能形态，见 §7。

---

## 6. 成本与账户纪律

- free 计划当前只有 **10 credits**，生成前一律先 `generate cost` 报价。
- `cost` 只读不扣费；`create` / `generate workflow` / 各 `*-id create` 会扣费。
- `account transactions` 查扣费流水，定位异常扣费。
- 异步任务用 `generate wait <id>` 轮询，避免反复手动 `get`；视频类任务设 `--timeout 20m` 量级。

---

## 7. Skills（ companion skills）

`higgsfield-ai/skills` 仓库的技能已装到本机，当前 WorkBuddy 会话可见 9 个：

| Skill | 用途 |
|---|---|
| `higgsfield-generate` | 通用图片/视频生成（模型选择、参数、报价、异步轮询） |
| `higgsfield-video-explainer` | 解说类视频（多步：脚本→分镜→生成→成片） |
| `higgsfield-faceless-video` | 无脸视频流水线 |
| `higgsfield-youtube-thumbnail` | 高点击率缩略图/竖版封面 |
| `higgsfield-brandkit` | 品牌视觉系统创建与延展 |
| `higgsfield-product-photoshoot` | 品牌产品图 |
| `higgsfield-marketplace-cards` | 电商主图/A+ 模块合规图卡 |
| `higgsfield-soul-id` | 角色一致性训练 |
| `higgsfield-websites` | 全栈网站构建与部署 |

安装方式：`npx skills add higgsfield-ai/skills`。本机因 `skills add` 走 `git clone github.com` 直连失败，改用 `curl codeload.github.com/higgsfield-ai/skills/tar.gz/refs/heads/main` 下载 tarball，再 `npx skills add <本地路径> -g -y --copy` 从本地安装；`skills` 工具不识别 workbuddy agent 类型，另外手动复制一份 SKILL.md 到 `~/.workbuddy/skills/`。

对话里直接说"用 Higgsfield 生成一张 XX 图"即可触发对应技能，技能内部会调上面的 CLI 命令。

---

## 8. 常见坑速查

| 现象 | 原因 | 处理 |
|---|---|---|
| `npm i -g @higgsfield/cli` 卡在下载 `hf.exe` | postinstall 硬编码 `github.com` 直连，本机 ECONNRESET | 走 §1.1 的 API 签名直链 + 分段下载 + 校验 + `--ignore-scripts` 手动补装 |
| `npx skills add higgsfield-ai/skills` 失败 | 同样走 `git clone github.com` | 走 §7 的 codeload tarball + 本地路径安装 |
| 浏览器已登录但 CLI 未授权 | OAuth PKCE 需在授权页点确认，回调 `localhost:8765` | 重跑 `auth login`，打开输出的授权页完成确认，`auth token` 验证 |
| 生成报参数错误 | 参数名/枚举值猜错 | `higgsfield model get <job_type>` 或 `workflow get <name>` 查准确参数 |
| 命令输出不好解析 | 默认人类可读格式 | 加全局 `--json` 拿原始 JSON |

---

## 9. 参考

- CLI 本地帮助：`higgsfield --help` 及各子命令 `--help`（本文档命令树的直接来源）
- Higgsfield 官方 MCP/CLI 集成文档侦查：`docs/design/gen2/higgsfield-mcp-agent-capability-recon-2026-12-20.md`（Part A 供能机制 / Part B 各消费域设计稿 / Part C 暴露面决策）
- Skills 仓库：`higgsfield-ai/skills`（`npx skills add higgsfield-ai/skills`）
