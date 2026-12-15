# `protocol/binary_payload_mime.go`

> 域：protocol · 角色：同步二进制响应 MIME 嗅探（MP3 特别处理） · 迁移判断：收敛合并 · 代码量：约 34 行

## 1. 角色（承担什么）

识别“同步二进制响应”的媒体类型：先用 `http.DetectContentType` 按字节嗅探，再对 `resultKind=="audio"` 且像 MPEG 音频的体补 `audio/mpeg`。服务于 `manifest_adapter.go` 的 `binaryPayloadCreateResult`（OpenAI 兼容语音接口默认直接返回 MP3 流）。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`detectBinaryPayloadMime(resultKind, body)`：`http.DetectContentType(body)` 取分号前、转小写；若已以 `audio/` 开头直接返回；否则 `resultKind=="audio"` 且 `looksLikeMPEGAudio(body)` → `audio/mpeg`；否则返回嗅探值（`binary_payload_mime.go:12-21`）。
- ✅ 沿用：`looksLikeMPEGAudio`：前 3 字节 `ID3` 即真；否则需 ≥4 字节且 `body[0]==0xFF`、`body[1]&0xE0==0xE0`（帧同步），再校验 layer!=0、bitrate!=0x0F、sampleRate!=0x03（`binary_payload_mime.go:25-34`）。
- ✅ 沿用：结果被 `binaryPayloadCreateResult` 包装为 `MediaReference{DataURL:"data:<mime>;base64,...", MIMEType}`，`resultKind` 只允许 image/video/audio（`manifest_adapter.go:276-294`）。
- 测试断言：`official_catalog_test.go` 的 `TestOfficialOpenAIAudioBinaryPayloadFrameSyncIsMP3`、`TestOfficialOpenAIAudioBinaryPayloadKeepsUnknownBytesGeneric` 验证“MP3 帧同步→audio/mpeg、任意字节仍走 sniff 结果”。

## 3. 连接（谁用它 / 它用什么）

- 上游：`manifest_adapter.go:280`（唯一调用点）；`manifest_adapter.go:144-146` 在 `Response.BinaryPayload` 为真时走二进制分支。
- 下游：`net/http`（`DetectContentType`）、`strings`。
- 跨域边：音频 provider（OpenAI 兼容 `/audio/speech` 等）经 manifest `binaryPayload` 使用；属地：provider/audio 的响应解码，不属于 protocol 核心。

## 4. 反思（旧实现的反面教训/可复用内核）

- 可复用内核：MP3 无 ID3 时的帧同步判定是真实的线上兼容点（标准库 sniff 不认 MP3），逻辑小且纯，应保留并有表驱动测试。
- 位置问题：把“音频格式嗅探”放进通用 protocol 顶层，等于让协议翻译包认识音频容器；应随 `provider/audio` 的响应解码实现。
- 设计问题：`detectBinaryPayloadMime` 无失败分支（任意字节都返回一个 MIME，最差 octet-stream），随后 `binaryPayloadCreateResult` 只检查非空 body；上游返回 HTML 错误页但 HTTP 2xx 时会被当成 octet-stream 媒体存下。旧实现依赖宿主后续媒体校验拒绝非媒体类型（见 `manifest_adapter.go:484` 注释与旧 `task` 媒体入库逻辑）；绿地应在协议层显式拒绝非 media 嗅探结果。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/audio`（同步二进制音频解码）；若通用二进制支持则放 `capability/provider/transport` 的响应处理。不进 `capability/protocol`。
- 保留：先 sniff、audio 且 MP3 帧同步补 `audio/mpeg`、其余走 sniff 的顺序；MPEG 帧校验条件；`data:` 包装。
- 改变：返回 `(mime, ok)`；非 `audio/*`/`video/*`/`image/*` 显式报错；按 axis 校验（audio 适配器不接受 image）；不依赖 `resultKind` 字符串魔法值。
- 最小测试点：ID3 头；0xFF 帧同步 + 合法 layer/bitrate/sampleRate；同步字节但参数非法 → 不认 MP3；空体；HTML 体 → 拒绝（新规则）。

## 6. 证据

- `backend/internal/protocol/binary_payload_mime.go:12-34` — 嗅探与 MPEG 判定。
- `backend/internal/protocol/manifest_adapter.go:144-146, 276-294` — 调用与包装。
- `backend/internal/protocol/official_catalog_test.go` — `TestOfficialOpenAIAudioBinaryPayloadFrameSyncIsMP3` / `...KeepsUnknownBytesGeneric`。
- `backend/internal/protocol/doubao_streaming_test.go` — 流式音频对照（另一条路径）。
