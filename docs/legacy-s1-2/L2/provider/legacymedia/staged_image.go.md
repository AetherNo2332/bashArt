# `staged_image.go`

> 域：provider · 角色：旧图片远程结果“下载→暂存→读取→删除”桥（task 媒体暂存/资产入库边界） · 迁移判断：改判修订（职责上移，不留在 provider） · 代码量：约 57 行

## 1. 角色（承担什么）

`StagedImageReader` 把旧图片结果的远程 URL 物化为字节：定义 `StagedImageMedia` 窄接口（`MediaTempPath(name)`、`DownloadTaskMediaRaw(ctx,raw,url,mode)`），通过 `*assets.MediaIngestor.ReadImage` 让 task 侧把远程媒体下载成 `dataDir/media-staging/result-*` 临时文件，再打开读入、校验 `image/*`，读完删除自己打开的那个文件。它是 provider 触达 task 暂存/资产边界的唯一文件。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`Read` 先判 `Ingestor==nil || Media==nil` → `generation.ErrExecutionUnavailable`；`defer` 在 `stagedPath != ""` 时 `os.Remove(stagedPath)`（只删自己下载后设过路径的文件）（`staged_image.go:28-37`）。
- ✅ 沿用：下载委托：`json.Marshal(config)` → `r.Media.DownloadTaskMediaRaw(ctx, raw, value, "image")` 得 `(name,mime)`；若错误是 `context.DeadlineExceeded` 原样透传，否则包 `assets.MediaDownloadLogError(err)`（脱敏归因，不把原始 URL/凭据写日志）；随后 `stagedPath = Media.MediaTempPath(name)`，`os.Open(stagedPath)`，打开失败同样包 `MediaDownloadLogError`，返回 `(file,mime)`（`:38-56`）。
- ✅ 沿用：外层 `assets.MediaIngestor.ReadImage` 的校验（`assets/provider_media_ingest.go:44-78`）：URL 长度 ≤ `16384`；`outbound.ValidateOutboundURLForAPI(rawURL)`（私网/保留网段/重定向安全）；与 `Plan` 要求服务端暂存；`defer file.Close()`；最多读 `limit+1` 字节；MIME 空/octet-stream 时探测；最终必须 `len(data)>0 && ≤limit`、非 `text/*`、MIME 为 `image/*`，否则“上游图片结果不是有效的图片”。**SSRF 与大小/类型安全实际在 assets 层**，本文件只是搭桥。
- ✅ 事实（task 侧暂存上下文，用于理解多实例问题）：`DownloadTaskMediaRaw` → `stageRemoteMedia`（`task/application/media_storage.go:121-145`）按 `Limit=min(policy.GeneratedFileMB, 512MB)`、代理、下载超时/停滞阈值调用 `ingestor.Stage`；`newMediaTemp` 用**进程内** `sync.Mutex`（`mediaStagingMu`）扫描并预留 `dataDir/media-staging` 下的稀疏文件，总预算 `512MB`，TTL `24h`、被未完成任务检查点引用时保留 `7d`（`:28-95`）；`MediaTempPath` 只接受 `result-` 前缀且无路径分隔的名字，拼 `dataDir/media-staging`（`media_recovery.go:405-410`）。
- ❓ 待确认（多实例/并发）：暂存文件在**本机 `dataDir`**、预留与清理锁是进程内的——多实例部署时 A 实例下载的 `result-*` 文件 B 实例读不到；两实例可各自超卖 512MB；同一任务被并发/重试读取时，两个读者可能打开同一路径，第一个读完 `os.Remove`，Windows 上另一个仍在打开的文件可能导致删除失败（错误被 `_ =` 吞、文件残留），再次读取则文件已不存在需重新下载。绿地需用共享对象存储/DB 租约或唯一性所有权。
- ❓ 待确认：`Read` 传给 `Ingestor.ReadImage` 的 `file` 由 `ReadImage` 的 `defer file.Close()` 关闭（`provider_media_ingest.go:65`），本文件不自关；若未来换实现需保留该契约。

## 3. 连接（谁用它 / 它用什么）

- 上游：`bootstrap/generation_legacy_media.go:36-40` 的 `readStagedImage` 构造 `StagedImageReader{Ingestor: r.transport.Ingestor, Media: r.media}`；`bootstrap/generation_runtime.go:32-34` 把它作为 `download` 闭包传入 `legacy.FinishLegacyImageResult`；`image_result.go:44-59` 对每个远程 URL 调用。
- 下游：`assets.MediaIngestor.ReadImage`（及 `assets.MediaDownloadLogError`）、`task/application` 的 `MediaRuntime.MediaTempPath/DownloadTaskMediaRaw`（task 媒体暂存/检查点所有者）、`os` 文件系统、`generation.Config/ErrExecutionUnavailable`。
- 跨域边：`provider/legacymedia → assets + task/application`（借 `StagedImageMedia` 接口反向依赖 task 应用层）；`assembly/bootstrap → provider/legacymedia + assets + task` 组装。绿地该边应变成 `generation/task → assets` 的媒体物化端口，provider 不参与。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例（核心）：**provider 里出现 `os.Remove`/`os.Open` 与 task 暂存路径、`*assets.MediaIngestor` 具体类型**——协议适配层知道了任务媒体的磁盘布局、临时文件生命周期与资产入库实现，违反“provider 不持有存储/任务状态”的边界（bible §1.3：适配器只产出请求/解析结果）。`MediaTempPath`/`DownloadTaskMediaRaw` 是 task 的内部能力，被 provider 通过接口反向调用，依赖方向倒挂。
- 反例：`defer os.Remove` 把“清理”压在读取函数上，语义是“读一次即焚”：重试、并发、多实例、读一半失败都会破坏幂等；进程内锁 + 本地盘的预算/TTL 也不能多实例成立。应是“检查点记录 + 引用计数/TTL 清理/共享存储”，而不是读者删文件。
- 反例：`MediaDownloadLogError` 包装会掩盖非 Deadline 的原始错误类型（如 HTTP 状态码是否为可重试的 5xx/429），调用方只能看字符串；下载超时与“不确定”的区分需核对。
- 可复用内核：下载前 URL 长度 + `ValidateOutboundURLForAPI` 安全校验、服务端暂存要求、大小上限、非 `text/*` 且 `image/*` 的内容校验、失败不静默、崩溃前先落检查点（由 `FinishLegacyImageResult` 的恢复优先顺序体现）——这些安全/幂等语义应保留在 `assets`/`task` 的物化端口里。
- 最小测试点：私网/短链/超长 URL 拒绝；超过 `limit` 拒绝；文本/伪图片拒绝；同一结果重复读取不丢文件；并发两个读者；删除失败的处理；多实例共享存储路径。

## 5. 绿地重写落点（What if rewriting）

- 落点：**删除 `StagedImageReader`**。媒体下载/暂存/读取/清理归 `capability/assets`（`ResourceManager`/媒体入库端口）与 `capability/task`（检查点、租约、清理任务）；`capability/generation` 的结果端口负责“先记录引用、后物化”；`provider` 只返回结果引用（URL / 内嵌 bytes 引用），不下载、不碰文件系统。装配层（`assembly`）负责把 `assets`/`task` 端口注入 generation/task，而非注入 provider。
- 必须保留：URL 安全校验（长度、私网、DNS 重绑定、重定向策略）、服务端暂存、字节上限、`image/*`/非文本校验、检查点先于物化、最小化脱敏错误。
- 必须改变：本地 `dataDir` 临时文件 + 进程内 `sync.Mutex` → 共享对象存储/DB 所有权的范围；读者删除 → TTL/引用清理；错误包装保留可判定的分类（超时/限流/格式/MIME）。
- 最小测试点：上述安全/大小/类型负例；崩溃后从检查点恢复不重复下载；多实例同一任务的物化竞态；删除失败不阻断结果。

## 6. 证据

- `backend/internal/provider/legacymedia/staged_image.go:14-57` — 接口、构造、下载/打开/删除流程与错误包装。
- `backend/internal/assets/provider_media_ingest.go:42-78` — `ReadImage` 的 URL 校验、限额、MIME 与大小校验、关闭文件。
- `backend/internal/task/application/media_runtime.go:121-143` — `MediaTempPath`/`DownloadTaskMediaRaw` 暴露给 provider 的入口。
- `backend/internal/task/application/media_storage.go:28-95,121-145` — 512MB 预算、进程内锁、24h/7d TTL、下载限额与代理。
- `backend/internal/task/application/media_recovery.go:405-410` — 暂存路径校验与拼接。
- `backend/cmd/server/bootstrap/generation_legacy_media.go:30-40`、`generation_runtime.go:32-34` — 装配与传入 `download`。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md §1.3` 与 `docs/distilled/02-task-generation-models.md §二.5` — 适配器边界/媒体恢复不重复扣费与检查点语义。
